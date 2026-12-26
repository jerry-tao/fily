package video

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/jerry-tao/fily/pkg/executable"
	"github.com/jerry-tao/fily/pkg/log"
	"github.com/shirou/gopsutil/v4/process"
)

const (
	TranscodeNone         = "none"
	TranscodeScale        = "scale"
	TranscodeForce        = "force"
	TranscodeIncompatible = "incompatible"
)

type Stream struct {
	spec            StreamSpec
	context         *Context
	format          string
	probe           *ProbeInfo
	bitrate         int
	width           int
	height          int
	transcodeReason string

	m      sync.Mutex
	chunks map[int]*tsChunk
	goal   int
	cmd    *exec.Cmd
}

func newStream(spec StreamSpec, context *Context, info *ProbeInfo) *Stream {
	w, h, br := spec.Width, spec.Height, spec.Bitrate
	if info != nil {
		if w == 0 {
			w = info.Width
		}
		if h == 0 {
			h = info.Height
		}
		if br == 0 {
			br = effectiveBitrate(info)
		}
	}
	return &Stream{
		spec:    spec,
		probe:   info,
		context: context,
		format:  context.contextConfig.Format,
		width:   w,
		height:  h,
		bitrate: br,
		chunks:  map[int]*tsChunk{},
	}
}

func (s *Stream) Spec() StreamSpec {
	return s.spec
}

func (s *Stream) Width() int {
	return s.width
}

func (s *Stream) Height() int {
	return s.height
}

func (s *Stream) Bitrate() int {
	return s.bitrate
}

func (s *Stream) TranscodeReason() string {
	return s.transcodeReason
}

func (s *Stream) Content() (io.ReadCloser, error) {
	switch s.format {
	case FormatMP4, FormatFLV:
		return s.content()
	case FormatHLS:
		return s.contentHLS()
	}

	return nil, ErrInvalidFormat
}

func (s *Stream) Chunk(start, end int) (io.ReadCloser, error) {
	s.context.access()

	switch s.format {
	case FormatMP4:
	case FormatHLS:
		return s.serveChunk(start)
	}

	return nil, ErrInvalidFormat
}

func (s *Stream) ChunkLength() int {
	return len(s.generateChunks())
}

// Seek to the timestamp, expected used for HTTP range request
// TODO NOT IMPLEMENTED YET
//func (s *Stream) Seek(timestamp int64) (io.ReadCloser, error) {
//	return nil, nil
//}

// content return the FormatMP4 or FormatFLV content
func (s *Stream) content() (io.ReadCloser, error) {
	format := s.context.contextConfig.Format
	if !s.needTranscode() && s.probe.Format == format {
		file, err := os.Open(s.context.path)

		return file, err
	}

	args := s.buildFFMpegArgs(0, s.needTranscode(), format, true)
	contentCMD := executable.HideWindow(exec.Command(s.context.contextConfig.FFMpegPath, args...))
	log.Debugf("content command: %v", contentCMD.String())
	reader, writer := io.Pipe()
	contentCMD.Stdout = writer
	if err := contentCMD.Start(); err != nil {
		reader.Close()
		writer.Close()
		return nil, err
	}
	// An incomplete transcode must not look like a clean EOF to the clip cache.
	go func() { writer.CloseWithError(contentCMD.Wait()) }()
	return reader, nil
}

func (s *Stream) supportVideoCodec(codec string) bool {
	for _, c := range s.context.contextConfig.SupportVideoCodec {
		if c == codec {
			return true
		}
	}

	return false
}

func (s *Stream) supportAudioCodec(codec string) bool {
	for _, c := range s.context.contextConfig.SupportAudioCodec {
		if c == codec {
			return true
		}
	}

	return false
}

func (s *Stream) contentHLS() (io.ReadCloser, error) {
	buf := &bytes.Buffer{}
	buf.WriteString("#EXTM3U\n")
	buf.WriteString("#EXT-X-VERSION:4\n")
	buf.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n")
	buf.WriteString("#EXT-X-PLAYLIST-TYPE:VOD\n")
	// chunk max duration, this is a config value.
	buf.WriteString(fmt.Sprintf("#EXT-X-TARGETDURATION:%d\n", s.context.contextConfig.ChunkDuration))

	for i, c := range s.generateChunks() {
		buf.WriteString(fmt.Sprintf("#EXTINF:%.3f,\n", c.duration))
		buf.WriteString(s.context.contextConfig.TSGenerator(i, s, s.context))
	}

	buf.WriteString("#EXT-X-ENDLIST\n")

	return io.NopCloser(buf), nil
}

func (s *Stream) generateChunks() []tsChunk {
	duration := s.probe.Duration
	chunks := make([]tsChunk, 0)
	id := 0

	for duration > 0 {
		size := float64(s.context.contextConfig.ChunkDuration)
		if duration < size {
			size = duration
		}

		chunks = append(chunks, tsChunk{id: id, duration: size})
		id++
		duration -= size
	}

	return chunks
}

func (s *Stream) serveChunk(index int) (io.ReadCloser, error) {
	s.checkGoal(index)
	s.m.Lock()
	c, ok := s.chunks[index]
	s.m.Unlock()
	if ok {
		return c.open()
	}
	// almost there, 3 should be configurable
	for i := index - 3; i < index; i++ {
		s.m.Lock()
		_, ok = s.chunks[i]
		s.m.Unlock()
		if ok {
			return s.waitForChunk(index)
		}
	}

	return s.restartAtChunk(index)
}

func (s *Stream) waitForChunk(index int) (io.ReadCloser, error) {
	s.m.Lock()
	chunk := s.chunks[index]
	if chunk == nil {
		chunk = &tsChunk{id: index, done: make(chan bool)}
		s.chunks[index] = chunk
	}
	s.m.Unlock()
	return chunk.open()
}

func (s *Stream) segmentDir() string {
	name := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s.spec.Name)
	if name == "" {
		name = "default"
	}
	return filepath.Join(s.context.contextConfig.TmpPath, name)
}

func (s *Stream) restartAtChunk(index int) (io.ReadCloser, error) {
	s.stopProcess()
	s.m.Lock()
	s.goal = index + s.context.contextConfig.MaxBuffer
	s.m.Unlock()
	if err := os.MkdirAll(s.segmentDir(), 0o700); err != nil {
		return nil, err
	}

	args := s.buildFFMpegArgs(index, s.needTranscode(), s.context.contextConfig.Format, false)
	restartCMD := executable.HideWindow(exec.Command(s.context.contextConfig.FFMpegPath, args...))
	log.Infof("transform command: %v", restartCMD.String())
	// Capture standard error
	stderr, err := restartCMD.StderrPipe()
	if err != nil {
		log.Println(err)
		return nil, err
	}
	stdout, err := restartCMD.StdoutPipe()
	if err != nil {
		log.Println(err)
		return nil, err
	}

	s.m.Lock()
	c := &tsChunk{id: index, done: make(chan bool)}
	s.chunks[index] = c
	s.m.Unlock()

	if err = restartCMD.Start(); err != nil {
		c.finish("", err)
		log.Println(err)
		return nil, err
	}

	s.m.Lock()
	s.cmd = restartCMD
	s.m.Unlock()

	go s.monitorChunk(stdout, stderr, restartCMD)
	go s.monitorProcess(restartCMD)

	return s.waitForChunk(index)
}

func (s *Stream) needTranscode() bool {
	if s.spec.Force {
		return true
	}
	if !s.supportVideoCodec(s.probe.VideoCodec) || !s.supportAudioCodec(s.probe.AudioCodec) {
		return true
	}
	if s.spec.Width > 0 && s.spec.Width != s.probe.Width {
		return true
	}
	if s.spec.Height > 0 && s.spec.Height != s.probe.Height {
		return true
	}
	if s.spec.Bitrate > 0 {
		srcBitrate := effectiveBitrate(s.probe)
		if srcBitrate == 0 || s.spec.Bitrate < srcBitrate {
			return true
		}
	}
	if s.spec.Scale > 0 && s.spec.Scale < 1 {
		return true
	}

	return false
}

var ErrNoChunkID = errors.New("no chunk id found")

func (s *Stream) resolveChunkID(line []byte) (int, string, error) {
	id := bytes.Index(line, []byte("segment:"))
	if id < 0 {
		return -1, "", ErrNoChunkID
	}
	start := id + len("segment:'")
	end := bytes.Index(line[start:], []byte("'"))
	if end < 0 {
		return -1, "", ErrNoChunkID
	}
	segment := string(line[start : start+end])
	parts := strings.Split(filepath.Base(segment), ".")
	if len(parts) != 2 {
		return -1, "", ErrNoChunkID
	}
	index := parts[0]
	if i, err := strconv.Atoi(index); err == nil {
		return i, segment, nil
	}

	return -1, "", ErrNoChunkID
}

func (s *Stream) monitorChunk(_ io.ReadCloser, stderr io.ReadCloser, cmd *exec.Cmd) {
	out := bufio.NewReader(stderr)
	defer func() {
		// Unblock any request waiting for a chunk if ffmpeg exited early.
		s.m.Lock()
		if s.cmd == cmd {
			for _, chunk := range s.chunks {
				chunk.finish("", ErrChunkAborted)
			}
		}
		s.m.Unlock()
	}()

	for {
		line, err := out.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			log.Infof("ffmpeg-error: %v", err)

			break
		}

		log.Debug("ffmpeg-output: ", string(line))
		if !bytes.Contains(line, []byte(".ts")) || !bytes.Contains(line, []byte("ended")) {
			continue
		}
		// ffmpeg-error: [segment @ 0x15b004080] segment:'0.ts' count:0 ended
		// ffmpeg-error: [segment @ 0x146e05e50] segment:'/tmp/0.ts' count:0 ended
		id, segment, err := s.resolveChunkID(line)
		if err != nil {
			log.Errorf("failed to resolve chunk id: %v", err)
			// todo should we break?
			continue
		}

		s.m.Lock()
		chunk, ok := s.chunks[id]

		if ok {
			log.Infof("chunk %d is ready with file:%s", id, segment)
			chunk.finish(segment, nil)
		} else {
			chunk = &tsChunk{id: id, done: make(chan bool)}
			s.chunks[id] = chunk
			chunk.finish(segment, nil)
		}
		if id >= s.goal && cmd.Process != nil {
			err = suspendProcess(cmd.Process.Pid)
			// pause the process
			if err != nil {
				log.Error(err)
			}
		}

		for id := range s.chunks {
			if id < s.goal-s.context.contextConfig.MaxBuffer {
				co := s.chunks[id]
				co.destroy()
				delete(s.chunks, id)
			}
		}
		s.m.Unlock()
	}
}

// monitor unexpected exit
func (s *Stream) monitorProcess(cmd *exec.Cmd) {
	err := cmd.Wait()
	if err != nil {
		log.Error(err)
	}
}

func (s *Stream) stopProcess() {
	s.m.Lock()
	chunks := s.chunks
	s.chunks = map[int]*tsChunk{}
	cmd := s.cmd
	s.cmd = nil
	s.m.Unlock()

	for _, c := range chunks {
		c.destroy()
	}
	if cmd != nil && cmd.Process != nil {
		// TODO it may already exit, but we kill it anyway
		_ = cmd.Process.Kill()
	}
}

func (s *Stream) Close() error {
	// we don't remove the tmp file, let context to do it.
	s.stopProcess()
	return nil
}

func (s *Stream) checkGoal(index int) {
	goal := index + s.context.contextConfig.MinBuffer
	s.m.Lock()
	if goal > s.goal {
		s.goal = index + s.context.contextConfig.MaxBuffer
	}
	cmd := s.cmd
	s.m.Unlock()
	if cmd != nil && cmd.Process != nil {
		// TODO if there is an error, we should restart the process
		err := resumeProcess(cmd.Process.Pid)
		if err != nil {
			log.Error("failed to resume ffmpeg process", err)
		}
	}
}

func suspendProcess(pid int) error {
	process, err := process.NewProcess(int32(pid))
	if err != nil {
		return err
	}

	return process.Suspend()
}

func resumeProcess(pid int) error {
	process, err := process.NewProcess(int32(pid))
	if err != nil {
		return err
	}

	return process.Resume()
}

type TSGenerator func(index int, stream *Stream, context *Context) string

func DefaultTSGenerator(index int, stream *Stream, context *Context) string {
	return fmt.Sprintf("/video/ts?id=%s&index=%d&spec=%s\n", context.ID(), index, stream.spec.Name)
}

func formatTime(seconds int) string {
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60

	return fmt.Sprintf("%02d:%02d:%02d.000", h, m, s)
}
