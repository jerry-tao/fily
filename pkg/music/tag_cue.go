package music

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"
)

// Work on original lines rather than serializing cueSheet, which intentionally
// doesn't retain REM, INDEX 00, gaps, whitespace, or the original encoding.
func patchCue(raw []byte, number int, changes tagChanges) ([]byte, error) {
	var codec encoding.Encoding = encoding.Nop
	switch {
	case bytes.HasPrefix(raw, []byte{0xff, 0xfe}):
		codec = unicode.UTF16(unicode.LittleEndian, unicode.UseBOM)
	case bytes.HasPrefix(raw, []byte{0xfe, 0xff}):
		codec = unicode.UTF16(unicode.BigEndian, unicode.UseBOM)
	case !utf8.Valid(raw):
		codec = simplifiedchinese.GB18030
	}
	decoded, err := codec.NewDecoder().Bytes(raw)
	if err != nil {
		return nil, err
	}
	if round, e := codec.NewEncoder().Bytes(decoded); e != nil || !bytes.Equal(round, raw) || !utf8.Valid(decoded) {
		return nil, errors.New("无法保留 CUE 原始编码")
	}
	text := string(decoded)
	bom := ""
	if strings.HasPrefix(text, "\uFEFF") {
		bom = "\uFEFF"
		text = text[len(bom):]
	}
	lines := strings.Split(text, "\n")
	eol := ""
	if strings.HasSuffix(lines[0], "\r") {
		eol = "\r"
	}
	for _, key := range tagFields {
		v, ok := changes[key]
		if !ok {
			continue
		}
		cmd := "TITLE"
		if key == "artist" || key == "albumArtist" {
			cmd = "PERFORMER"
		}
		if v != nil && (strings.ContainsAny(*v, "\"\r\n") || strings.TrimSpace(*v) != *v) {
			return nil, errors.New("CUE 字段不能包含双引号、换行或首尾空格")
		}
		at, insert, current := -1, 0, 0
		indent := ""
		if number != 0 {
			insert = -1
		}
		for i, line := range lines {
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			switch strings.ToUpper(fields[0]) {
			case "TRACK":
				current, _ = strconv.Atoi(fields[1])
				if current == number {
					insert = i + 1
					indent = line[:len(line)-len(strings.TrimLeft(line, " \t"))] + "  "
				}
			case cmd:
				if current == number {
					if at >= 0 {
						return nil, errMultiple
					}
					at = i
				}
			}
		}
		if insert < 0 {
			return nil, errTags
		}
		if v == nil {
			if at >= 0 {
				lines = slices.Delete(lines, at, at+1)
			}
		} else if at < 0 {
			lines = slices.Insert(lines, insert, fmt.Sprintf("%s%s \"%s\"%s", indent, cmd, *v, eol))
		} else {
			line := lines[at]
			start := len(line) - len(strings.TrimLeft(line, " \t")) + len(cmd)
			if start > len(line) {
				return nil, errTags
			}
			start = len(line) - len(strings.TrimLeft(line[start:], " \t"))
			end := len(strings.TrimRight(line, " \t\r"))
			if start >= end {
				return nil, errTags
			}
			rawValue := line[start:end]
			if quotes := strings.Count(rawValue, "\""); quotes != 0 && (quotes != 2 || !strings.HasPrefix(rawValue, "\"") || !strings.HasSuffix(rawValue, "\"")) {
				return nil, errTags
			}
			lines[at] = line[:start] + "\"" + *v + "\"" + line[end:]
		}
	}
	return codec.NewEncoder().Bytes([]byte(bom + strings.Join(lines, "\n")))
}
