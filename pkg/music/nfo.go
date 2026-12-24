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
	TrackNumber *string `xml:"tracknumber,omitempty"`
	Title       *string `xml:"title"`
	Artist      *string `xml:"artist"`
	Album       *string `xml:"album"`
	AlbumArtist *string `xml:"albumartist"`
}

type musicNFO struct {
	XMLName     xml.Name   `xml:"album"`
	Title       *string    `xml:"title"`
	AlbumArtist *string    `xml:"albumartist"`
	Year        *string    `xml:"year"`
	Genre       *string    `xml:"genre"`
	Cover       *string    `xml:"cover"`
	Tracks      []nfoTrack `xml:"tracks>track,omitempty"`
}

func nfoAlbumValue(trackOverride, albumOverride *string, base string) string {
	if trackOverride != nil {
		return *trackOverride
	}
	if albumOverride != nil {
		return *albumOverride
	}
	return base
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
	return t.TrackNumber == nil && t.Title == nil && t.Artist == nil && t.Album == nil && t.AlbumArtist == nil
}

func (n musicNFO) clone() musicNFO {
	out := musicNFO{
		XMLName:     xml.Name{Local: "album"},
		Title:       cloneStrPtr(n.Title),
		AlbumArtist: cloneStrPtr(n.AlbumArtist),
		Year:        cloneStrPtr(n.Year),
		Genre:       cloneStrPtr(n.Genre),
		Cover:       cloneStrPtr(n.Cover),
	}
	if len(n.Tracks) > 0 {
		out.Tracks = make([]nfoTrack, len(n.Tracks))
		for i, t := range n.Tracks {
			out.Tracks[i] = nfoTrack{
				File:        t.File,
				Number:      t.Number,
				TrackNumber: cloneStrPtr(t.TrackNumber),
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

func patchMusicNFO(existing musicNFO, file string, album bool, cue bool, trackNumber int, baseValues map[string]string, changes tagChanges) musicNFO {
	next := existing.clone()
	if album {
		if v, ok := changes["album"]; ok {
			applyNFOChange(&next.Title, v, baseValues["album"])
			for i := range next.Tracks {
				next.Tracks[i].Album = nil
			}
		}
		if v, ok := changes["albumArtist"]; ok {
			applyNFOChange(&next.AlbumArtist, v, baseValues["albumArtist"])
			for i := range next.Tracks {
				next.Tracks[i].AlbumArtist = nil
			}
		}
		if v, ok := changes["year"]; ok {
			applyNFOChange(&next.Year, v, baseValues["year"])
		}
		if v, ok := changes["genre"]; ok {
			applyNFOChange(&next.Genre, v, baseValues["genre"])
		}
		if hasKey(changes, "title") || hasKey(changes, "artist") || hasKey(changes, "trackNumber") {
			num := 0
			if cue {
				num = trackNumber
			}
			if !cue || num > 0 {
				next.upsertTrack(file, num, func(tr *nfoTrack) {
					if v, ok := changes["title"]; ok {
						applyNFOChange(&tr.Title, v, baseValues["title"])
					}
					if v, ok := changes["artist"]; ok {
						applyNFOChange(&tr.Artist, v, baseValues["artist"])
					}
					if v, ok := changes["trackNumber"]; ok {
						applyNFOChange(&tr.TrackNumber, v, baseValues["trackNumber"])
					}
				})
			}
		}
		next.Tracks = slices.DeleteFunc(next.Tracks, func(t nfoTrack) bool { return t.empty() })
		return next
	}
	if !cue {
		next.upsertTrack(file, 0, func(tr *nfoTrack) {
			for _, k := range []string{"title", "artist", "album", "albumArtist", "trackNumber"} {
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
					applyNFOChange(&tr.Album, v, nfoValue(next.Title, baseValues[k]))
				case "albumArtist":
					applyNFOChange(&tr.AlbumArtist, v, nfoValue(next.AlbumArtist, baseValues[k]))
				case "trackNumber":
					applyNFOChange(&tr.TrackNumber, v, baseValues[k])
				}
			}
		})
		return next
	}
	if hasKey(changes, "album") || hasKey(changes, "albumArtist") {
		next.upsertTrack(file, 0, func(tr *nfoTrack) {
			for _, k := range []string{"album", "albumArtist"} {
				v, ok := changes[k]
				if !ok {
					continue
				}
				if k == "album" {
					applyNFOChange(&tr.Album, v, nfoValue(next.Title, baseValues[k]))
				} else {
					applyNFOChange(&tr.AlbumArtist, v, nfoValue(next.AlbumArtist, baseValues[k]))
				}
			}
		})
	}
	if trackNumber > 0 && (hasKey(changes, "title") || hasKey(changes, "artist") || hasKey(changes, "trackNumber")) {
		next.upsertTrack(file, trackNumber, func(tr *nfoTrack) {
			for _, k := range []string{"title", "artist", "trackNumber"} {
				v, ok := changes[k]
				if !ok {
					continue
				}
				switch k {
				case "title":
					applyNFOChange(&tr.Title, v, baseValues[k])
				case "artist":
					applyNFOChange(&tr.Artist, v, baseValues[k])
				case "trackNumber":
					applyNFOChange(&tr.TrackNumber, v, baseValues[k])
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
