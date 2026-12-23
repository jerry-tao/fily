package music

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/net/html/charset"
)

const (
	nfoFileName = "album.nfo"
	maxNFOSize  = 2 << 20
)

type nfoTrack struct {
	File        string  `xml:"file,attr"`
	Number      int     `xml:"number,attr,omitempty"`
	Title       *string `xml:"title"`
	Artist      *string `xml:"artist"`
	Album       *string `xml:"album"`
	AlbumArtist *string `xml:"albumartist"`
}

type musicNFO struct {
	XMLName xml.Name   `xml:"album"`
	Tracks  []nfoTrack `xml:"tracks>track,omitempty"`
}

func nfoRelPath(audioPath string) string {
	return path.Join(path.Dir(audioPath), nfoFileName)
}

func nfoValue(override *string, base string) string {
	if override != nil {
		return *override
	}
	return base
}

func (n musicNFO) entry(file string, number int) nfoTrack {
	for _, t := range n.Tracks {
		if t.File == file && t.Number == number {
			return t
		}
	}
	return nfoTrack{File: file, Number: number}
}

func (t nfoTrack) empty() bool {
	return t.Title == nil && t.Artist == nil && t.Album == nil && t.AlbumArtist == nil
}

func (n musicNFO) clone() musicNFO {
	out := musicNFO{XMLName: xml.Name{Local: "album"}}
	if len(n.Tracks) > 0 {
		out.Tracks = make([]nfoTrack, len(n.Tracks))
		for i, t := range n.Tracks {
			out.Tracks[i] = nfoTrack{
				File:        t.File,
				Number:      t.Number,
				Title:       cloneStrPtr(t.Title),
				Artist:      cloneStrPtr(t.Artist),
				Album:       cloneStrPtr(t.Album),
				AlbumArtist: cloneStrPtr(t.AlbumArtist),
			}
		}
	}
	return out
}

func cloneStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func parseMusicNFO(data []byte) (musicNFO, error) {
	if len(data) > maxNFOSize {
		return musicNFO{}, errors.New("NFO 文件过大")
	}
	var n musicNFO
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = charset.NewReaderLabel
	if err := dec.Decode(&n); err != nil {
		return musicNFO{}, errors.New("无法解析 NFO 文件：" + err.Error())
	}
	switch strings.ToLower(n.XMLName.Local) {
	case "album", "music", "song", "musictrack":
	default:
		return musicNFO{}, errors.New("NFO 根节点不受支持")
	}
	n.XMLName = xml.Name{Local: "album"}
	return n, nil
}

func readMusicNFO(name string) (musicNFO, []byte, error) {
	info, err := os.Stat(name)
	if err != nil {
		return musicNFO{}, nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxNFOSize {
		return musicNFO{}, nil, errors.New("NFO 文件无效")
	}
	f, err := os.Open(name)
	if err != nil {
		return musicNFO{}, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxNFOSize+1))
	if err != nil {
		return musicNFO{}, nil, err
	}
	if len(data) > maxNFOSize {
		return musicNFO{}, nil, errors.New("NFO 文件过大")
	}
	n, err := parseMusicNFO(data)
	if err != nil {
		return musicNFO{}, nil, err
	}
	return n, data, nil
}

func encodeMusicNFO(n musicNFO) ([]byte, error) {
	n.XMLName = xml.Name{Local: "album"}
	slices.SortFunc(n.Tracks, func(a, b nfoTrack) int {
		if c := strings.Compare(a.File, b.File); c != 0 {
			return c
		}
		return a.Number - b.Number
	})
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(n); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func applyNFOChange(dst **string, v *string, base string) {
	if v != nil {
		s := *v
		*dst = &s
		return
	}
	if base != "" {
		empty := ""
		*dst = &empty
		return
	}
	*dst = nil
}

func (n *musicNFO) upsertTrack(file string, number int, update func(*nfoTrack)) {
	idx := slices.IndexFunc(n.Tracks, func(t nfoTrack) bool { return t.File == file && t.Number == number })
	var tr nfoTrack
	if idx >= 0 {
		tr = n.Tracks[idx]
	} else {
		tr = nfoTrack{File: file, Number: number}
	}
	update(&tr)
	if tr.empty() {
		if idx >= 0 {
			n.Tracks = slices.Delete(n.Tracks, idx, idx+1)
		}
	} else if idx >= 0 {
		n.Tracks[idx] = tr
	} else {
		n.Tracks = append(n.Tracks, tr)
	}
}

func patchMusicNFO(existing musicNFO, file string, cue bool, trackNumber int, baseValues map[string]string, changes tagChanges) musicNFO {
	next := existing.clone()
	if !cue {
		next.upsertTrack(file, 0, func(tr *nfoTrack) {
			for _, k := range tagFields {
				v, ok := changes[k]
				if !ok {
					continue
				}
				switch k {
				case "title":
					applyNFOChange(&tr.Title, v, baseValues[k])
				case "artist":
					applyNFOChange(&tr.Artist, v, baseValues[k])
				case "album":
					applyNFOChange(&tr.Album, v, baseValues[k])
				case "albumArtist":
					applyNFOChange(&tr.AlbumArtist, v, baseValues[k])
				}
			}
		})
		return next
	}
	if _, hasAlbum := changes["album"]; hasAlbum || changes["albumArtist"] != nil || hasKey(changes, "albumArtist") {
		next.upsertTrack(file, 0, func(tr *nfoTrack) {
			for _, k := range []string{"album", "albumArtist"} {
				v, ok := changes[k]
				if !ok {
					continue
				}
				if k == "album" {
					applyNFOChange(&tr.Album, v, baseValues[k])
				} else {
					applyNFOChange(&tr.AlbumArtist, v, baseValues[k])
				}
			}
		})
	}
	if trackNumber > 0 && (hasKey(changes, "title") || hasKey(changes, "artist")) {
		next.upsertTrack(file, trackNumber, func(tr *nfoTrack) {
			for _, k := range []string{"title", "artist"} {
				v, ok := changes[k]
				if !ok {
					continue
				}
				if k == "title" {
					applyNFOChange(&tr.Title, v, baseValues[k])
				} else {
					applyNFOChange(&tr.Artist, v, baseValues[k])
				}
			}
		})
	}
	return next
}

func hasKey(m tagChanges, k string) bool {
	_, ok := m[k]
	return ok
}
