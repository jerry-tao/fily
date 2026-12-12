package music

import (
	"bytes"
	"encoding/binary"
	"os"
)

// Only conventional, non-fragmented M4A with iTunes-style metadata is editable.
// Keep mdat at its original byte offset, including for fast-start files.
func mp4Block(f *os.File, size int64, changes tagChanges) (tagBlock, error) {
	var b tagBlock
	for off := int64(0); off < size; {
		h, err := readAt(f, off, 8)
		if err != nil {
			return b, err
		}
		n := int64(binary.BigEndian.Uint32(h))
		if n < 8 || n > size-off {
			return b, errTags
		}
		switch string(h[4:]) {
		case "moov":
			if b.size != 0 {
				return b, errTags
			}
			raw, e := readAt(f, off+8, n-8)
			if e != nil {
				return b, e
			}
			body, e := patchAtoms(raw, []string{"udta", "meta", "ilst"}, changes)
			if e != nil {
				return b, e
			}
			b.offset, b.size = off, n
			b.data = atom("moov", body)
			if off+n != size && int64(len(b.data)) != n {
				b.appendData = b.data
				b.data = atom("free", make([]byte, n-8))
			}
		case "mdat":
			if b.audioSize != 0 {
				return b, errTags
			}
			b.audioOffset, b.audioSize = off+8, n-8
		case "ftyp", "free", "wide", "skip":
		default:
			return b, errTags
		}
		off += n
	}
	if b.size == 0 {
		return b, errTags
	}
	return b, nil
}
func atom(key string, p []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(p)+8))
	b = append(b, key...)
	return append(b, p...)
}
func patchAtoms(raw []byte, path []string, changes tagChanges) ([]byte, error) {
	names := map[string]string{"title": "\xa9nam", "artist": "\xa9ART", "album": "\xa9alb", "albumArtist": "aART"}
	found := false
	seen := map[string]bool{}
	var out []byte
	for len(raw) > 0 {
		if len(raw) < 8 {
			return nil, errTags
		}
		n := int(binary.BigEndian.Uint32(raw))
		if n < 8 || n > len(raw) {
			return nil, errTags
		}
		item := raw[:n]
		raw = raw[n:]
		key := string(item[4:8])
		if len(path) > 0 && key == path[0] {
			if found {
				return nil, errTags
			}
			found = true
			body := item[8:]
			if key == "meta" {
				if len(body) < 4 || binary.BigEndian.Uint32(body) != 0 {
					return nil, errTags
				}
				body = body[4:]
			}
			newBody, e := patchAtoms(body, path[1:], changes)
			if e != nil {
				return nil, e
			}
			if key == "meta" {
				newBody = append(make([]byte, 4), newBody...)
			}
			item = atom(key, newBody)
		} else if len(path) == 0 {
			for k := range changes {
				if names[k] != key {
					continue
				}
				if seen[k] || n < 24 || int(binary.BigEndian.Uint32(item[8:])) != n-8 || string(item[12:16]) != "data" || binary.BigEndian.Uint32(item[16:]) != 1 || binary.BigEndian.Uint32(item[20:]) != 0 || bytes.IndexByte(item[24:], 0) >= 0 {
					return nil, errMultiple
				}
				seen[k] = true
				item = nil
			}
		} else if key == "hdlr" && path[0] == "ilst" && (n < 20 || string(item[16:20]) != "mdir") {
			return nil, errTags
		}
		out = append(out, item...)
	}
	if len(path) > 0 && !found {
		return nil, errTags
	}
	if len(path) == 0 {
		for _, k := range tagFields {
			if v := changes[k]; v != nil {
				body := append([]byte{0, 0, 0, 1, 0, 0, 0, 0}, *v...)
				out = append(out, atom(names[k], atom("data", body))...)
			}
		}
	}
	return out, nil
}
