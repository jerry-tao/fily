package music

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf16"
)

// Only replace the requested tag records. In particular, never round-trip the
// entire tag dictionary through FFprobe, which flattens unknown and repeated keys.
type tagChanges map[string]*string

var tagFields = []string{"title", "artist", "album", "albumArtist"}
var tagKeys = map[string]string{"title": "title", "artist": "artist", "album": "album", "albumArtist": "album_artist"}
var errTags = errors.New("标签结构不受支持或已损坏，无法安全写入")
var errMultiple = errors.New("该字段含有多个值或特殊标记，请用原标签编辑器修改")

const maxTagSize = 32 << 20

// A bounded metadata replacement and the range identifying the encoded audio.
// The rest of the file, including artwork and other streams, is copied verbatim.
type tagBlock struct {
	offset, size           int64
	data, appendData       []byte
	audioOffset, audioSize int64
}

func (b tagBlock) write(dst io.Writer, src *os.File, size int64) error {
	_, err := io.Copy(dst, io.MultiReader(
		io.NewSectionReader(src, 0, b.offset), bytes.NewReader(b.data),
		io.NewSectionReader(src, b.offset+b.size, size-b.offset-b.size), bytes.NewReader(b.appendData)))
	return err
}

func readAt(f *os.File, off, n int64) ([]byte, error) {
	if n < 0 || n > maxTagSize || off < 0 {
		return nil, errTags
	}
	b := make([]byte, n)
	_, err := f.ReadAt(b, off)
	return b, err
}

func audioBlock(f *os.File, size int64, ext string, changes tagChanges) (tagBlock, error) {
	var b tagBlock
	var err error
	switch strings.ToLower(ext) {
	case ".mp3":
		b, err = id3Block(f, size, changes)
	case ".flac":
		b, err = flacBlock(f, size, changes)
	case ".ape", ".wv":
		b, err = apeBlock(f, size, changes)
	case ".m4a", ".alac":
		b, err = mp4Block(f, size, changes)
	default:
		return b, errors.New("该音频格式暂不支持安全写入")
	}
	if err != nil {
		return b, err
	}
	if b.audioSize <= 0 || b.audioOffset+b.audioSize > size || len(b.data) > maxTagSize {
		return b, errTags
	}
	return b, nil
}

func syncSafe(n int) []byte {
	return []byte{byte(n>>21) & 127, byte(n>>14) & 127, byte(n>>7) & 127, byte(n) & 127}
}
func readSync(b []byte) int {
	if (b[0]|b[1]|b[2]|b[3])&128 != 0 {
		return -1
	}
	return int(b[0])<<21 | int(b[1])<<14 | int(b[2])<<7 | int(b[3])
}

func id3Block(f *os.File, size int64, changes tagChanges) (tagBlock, error) {
	var b tagBlock
	h, err := readAt(f, 0, 10)
	if err != nil {
		return b, err
	}
	v := byte(4)
	var frames []byte
	if string(h[:3]) == "ID3" {
		v = h[3]
		if (v != 3 && v != 4) || h[4] != 0 || h[5] != 0 {
			return b, errTags
		}
		n := readSync(h[6:])
		frames, err = readAt(f, 10, int64(n))
		if err != nil {
			return b, err
		}
		b.size = int64(n + 10)
	} else if h[0] != 0xff || h[1]&0xe0 != 0xe0 {
		return b, errTags
	}
	b.audioOffset, b.audioSize = b.size, size-b.size
	if end, e := readAt(f, size-128, 3); e == nil && string(end) == "TAG" {
		b.audioSize -= 128
	}
	names := map[string]string{"title": "TIT2", "artist": "TPE1", "album": "TALB", "albumArtist": "TPE2"}
	var out []byte
	seen := map[string]bool{}
	for len(frames) > 0 && frames[0] != 0 {
		if len(frames) < 10 {
			return b, errTags
		}
		n := int(binary.BigEndian.Uint32(frames[4:8]))
		if v == 4 {
			n = readSync(frames[4:8])
		}
		if n < 1 || n > len(frames)-10 {
			return b, errTags
		}
		frame := frames[:n+10]
		frames = frames[n+10:]
		id := string(frame[:4])
		skip := false
		for k := range changes {
			if names[k] != id {
				continue
			}
			if seen[id] || frame[8] != 0 || frame[9] != 0 || !singleText(frame[10:]) {
				return b, errMultiple
			}
			seen[id], skip = true, true
		}
		if !skip {
			out = append(out, frame...)
		}
	}
	if len(bytes.Trim(frames, "\x00")) != 0 {
		return b, errTags
	}
	for _, k := range tagFields {
		val := changes[k]
		if val == nil {
			continue
		}
		out = append(out, names[k]...)
		if v == 4 {
			out = append(out, syncSafe(1+len(*val))...)
			out = append(out, 0, 0, 3)
			out = append(out, *val...)
		} else {
			text := utf16.Encode([]rune(*val))
			out = binary.BigEndian.AppendUint32(out, uint32(3+len(text)*2))
			out = append(out, 0, 0, 1, 0xff, 0xfe)
			for _, r := range text {
				out = binary.LittleEndian.AppendUint16(out, r)
			}
		}
	}
	if len(out) < int(b.size)-10 {
		out = append(out, make([]byte, int(b.size)-10-len(out))...)
	}
	b.data = append([]byte{'I', 'D', '3', v, 0, 0}, syncSafe(len(out))...)
	b.data = append(b.data, out...)
	return b, nil
}

func singleText(p []byte) bool {
	switch p[0] {
	case 0, 3:
		return !bytes.Contains(bytes.TrimRight(p[1:], "\x00"), []byte{0})
	case 1, 2:
		if len(p)%2 != 1 {
			return false
		}
		for i := 1; i < len(p)-2; i += 2 {
			if p[i] == 0 && p[i+1] == 0 {
				return false
			}
		}
		return true
	}
	return false
}

func flacBlock(f *os.File, size int64, changes tagChanges) (tagBlock, error) {
	var b tagBlock
	h, err := readAt(f, 0, 4)
	if err != nil || string(h) != "fLaC" {
		return b, errTags
	}
	off := int64(4)
	for {
		h, err = readAt(f, off, 4)
		if err != nil {
			return b, err
		}
		n := int64(binary.BigEndian.Uint32(h) & 0xffffff)
		if off == 4 && (h[0]&127 != 0 || n != 34) {
			return b, errTags
		}
		if h[0]&127 == 4 {
			if b.size != 0 {
				return b, errTags
			}
			raw, e := readAt(f, off+4, n)
			if e != nil {
				return b, e
			}
			next, e := vorbisComments(raw, changes)
			if e != nil {
				return b, e
			}
			if len(next) > 0xffffff {
				return b, errTags
			}
			b.offset, b.size = off, 4+n
			b.data = binary.BigEndian.AppendUint32(nil, uint32(h[0])<<24|uint32(len(next)))
			b.data = append(b.data, next...)
		}
		off += 4 + n
		if h[0]&128 != 0 {
			break
		}
		if off > size {
			return b, errTags
		}
	}
	if b.size == 0 {
		// Add a new comment block immediately after STREAMINFO. Only its
		// last-block flag may need changing. Keep all following blocks intact.
		next, e := vorbisComments([]byte{4, 0, 0, 0, 'F', 'i', 'l', 'y', 0, 0, 0, 0}, changes)
		if e != nil || len(next) > 0xffffff {
			return b, errTags
		}
		stream, e := readAt(f, 4, 38)
		if e != nil {
			return b, e
		}
		last := stream[0] & 128
		stream[0] &= 127
		b.offset, b.size = 4, 38
		b.data = binary.BigEndian.AppendUint32(stream, uint32(last|4)<<24|uint32(len(next)))
		b.data = append(b.data, next...)
	}
	b.audioOffset, b.audioSize = off, size-off
	return b, nil
}

func vorbisComments(raw []byte, changes tagChanges) ([]byte, error) {
	if len(raw) < 8 {
		return nil, errTags
	}
	end := 4 + int(binary.LittleEndian.Uint32(raw))
	if end < 4 || end > len(raw)-4 {
		return nil, errTags
	}
	count := binary.LittleEndian.Uint32(raw[end:])
	out := bytes.Clone(raw[:end+4])
	raw = raw[end+4:]
	var kept uint32
	seen := map[string]bool{}
	for range count {
		if len(raw) < 4 {
			return nil, errTags
		}
		n := int(binary.LittleEndian.Uint32(raw))
		if n <= 0 || n > len(raw)-4 {
			return nil, errTags
		}
		key, val, ok := bytes.Cut(raw[4:4+n], []byte("="))
		if !ok {
			return nil, errTags
		}
		k := fieldForKey(string(key))
		if _, replace := changes[k]; replace {
			if seen[k] || bytes.IndexByte(val, 0) >= 0 {
				return nil, errMultiple
			}
			seen[k] = true
		} else {
			out = append(out, raw[:4+n]...)
			kept++
		}
		raw = raw[4+n:]
	}
	if len(raw) != 0 {
		return nil, errTags
	}
	for _, k := range tagFields {
		if val := changes[k]; val != nil {
			entry := strings.ToUpper(k) + "=" + *val
			out = binary.LittleEndian.AppendUint32(out, uint32(len(entry)))
			out = append(out, entry...)
			kept++
		}
	}
	binary.LittleEndian.PutUint32(out[end:], kept)
	return out, nil
}

func fieldForKey(key string) string {
	switch strings.ToLower(key) {
	case "title", "artist", "album":
		return strings.ToLower(key)
	case "albumartist", "album_artist", "album artist":
		return "albumArtist"
	}
	return ""
}

func apeBlock(f *os.File, size int64, changes tagChanges) (tagBlock, error) {
	var b tagBlock
	magic, e := readAt(f, 0, 4)
	if e != nil || (string(magic) != "MAC " && string(magic) != "wvpk") {
		return b, errTags
	}
	if end, e := readAt(f, size-128, 3); e == nil && string(end) == "TAG" {
		return b, errTags
	}
	b.offset = size
	var out []byte
	var kept uint32
	seen := map[string]bool{}
	footer, err := readAt(f, size-32, 32)
	if err != nil {
		return b, err
	}
	le := binary.LittleEndian
	header := true
	if string(footer[:8]) == "APETAGEX" {
		n := int64(le.Uint32(footer[12:]))
		if n < 32 || le.Uint32(footer[8:]) != 2000 || le.Uint32(footer[20:])&0x7fffffff != 0 {
			return b, errTags
		}
		header = footer[23]&128 != 0
		raw, e := readAt(f, size-n, n-32)
		if e != nil {
			return b, e
		}
		if header {
			n += 32
			h, e := readAt(f, size-n, 32)
			if e != nil || !bytes.Equal(h[:20], footer[:20]) || le.Uint32(h[20:]) != 0xa0000000 {
				return b, errTags
			}
		}
		b.offset, b.size = size-n, n
		for range le.Uint32(footer[16:]) {
			if len(raw) < 9 {
				return b, errTags
			}
			length := int(le.Uint32(raw))
			i := bytes.IndexByte(raw[8:], 0)
			if i < 1 || length < 0 || length > len(raw)-9-i {
				return b, errTags
			}
			end := 9 + i + length
			k := fieldForKey(string(raw[8 : 8+i]))
			if _, replace := changes[k]; replace {
				if seen[k] || le.Uint32(raw[4:]) != 0 || bytes.IndexByte(raw[9+i:end], 0) >= 0 {
					return b, errMultiple
				}
				seen[k] = true
			} else {
				out = append(out, raw[:end]...)
				kept++
			}
			raw = raw[end:]
		}
		if len(raw) != 0 {
			return b, errTags
		}
	}
	for _, k := range tagFields {
		if v := changes[k]; v != nil {
			out = le.AppendUint32(out, uint32(len(*v)))
			out = le.AppendUint32(out, 0)
			out = append(out, strings.ToUpper(k)...)
			out = append(out, 0)
			out = append(out, *v...)
			kept++
		}
	}
	footer = le.AppendUint32([]byte("APETAGEX"), 2000)
	footer = le.AppendUint32(footer, uint32(len(out)+32))
	footer = le.AppendUint32(footer, kept)
	footer = append(footer, make([]byte, 12)...)
	if header {
		footer[23] = 0xa0
		b.data = append(b.data, footer...)
		footer[23] = 0x80
	}
	b.data = append(b.data, out...)
	b.data = append(b.data, footer...)
	b.audioSize = b.offset
	return b, nil
}
