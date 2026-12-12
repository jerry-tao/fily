package music

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

type cueTrack struct {
	Number        int
	Title, Artist string
	Start         float64
}

// One file-local timeline. Track numbers and album metadata span the whole CUE.
type cueSheet struct {
	File, Album, Artist string
	Tracks              []cueTrack
	MultiFile           bool
}

// A split rip already has a library ID and editable tags for each complete file.
func (s cueSheet) wholeFile() bool {
	return s.MultiFile && len(s.Tracks) == 1 && s.Tracks[0].Start == 0
}

func parseCue(data string) ([]cueSheet, error) {
	var sheets []cueSheet
	var album, artist string
	var track *cueTrack
	seen := make(map[string]bool)
	for i, line := range strings.Split(strings.TrimPrefix(data, "\uFEFF"), "\n") {
		line = strings.TrimSpace(line)
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		value := strings.Trim(strings.TrimSpace(line[len(words[0]):]), "\"")
		switch strings.ToUpper(words[0]) {
		case "FILE":
			if len(words) < 3 {
				return nil, fmt.Errorf("CUE 第 %d 行的 FILE 缺少文件名或类型", i+1)
			}
			raw := strings.TrimSpace(line[len(words[0]):])
			name := strings.TrimSpace(raw[:len(raw)-len(words[len(words)-1])])
			if len(name) >= 2 && name[0] == '"' && name[len(name)-1] == '"' {
				name = name[1 : len(name)-1]
			}
			if !filepath.IsLocal(name) || name == "." || strings.ContainsAny(name, "/\\:\"\x00") {
				return nil, fmt.Errorf("CUE 第 %d 行只能引用同目录的音频文件", i+1)
			}
			if seen[name] {
				return nil, fmt.Errorf("CUE 第 %d 行重复引用了音频「%s」", i+1, name)
			}
			seen[name] = true
			sheets = append(sheets, cueSheet{File: name})
		case "TRACK":
			if len(words) < 3 {
				return nil, fmt.Errorf("CUE 第 %d 行缺少轨号或类型", i+1)
			}
			n, err := strconv.Atoi(words[1])
			if err != nil || !strings.EqualFold(words[2], "audio") || n < 1 || (track != nil && n <= track.Number) {
				return nil, fmt.Errorf("CUE 第 %d 行的轨号无效、重复或未按升序排列", i+1)
			}
			if track != nil && track.Start < 0 {
				return nil, fmt.Errorf("CUE 第 %d 轨缺少 INDEX 01 起始时间", track.Number)
			}
			track = &cueTrack{Number: n, Start: -1}
		case "TITLE":
			if track == nil {
				album = value
			} else {
				track.Title = value
			}
		case "PERFORMER":
			if track == nil {
				artist = value
			} else {
				track.Artist = value
			}
		case "INDEX":
			if len(words) >= 2 && words[1] != "01" {
				continue
			}
			if len(words) != 3 || track == nil || len(sheets) == 0 {
				return nil, fmt.Errorf("CUE 第 %d 行的 INDEX 01 缺少时间或对应的 FILE、TRACK", i+1)
			}
			if track.Start >= 0 {
				return nil, fmt.Errorf("CUE 第 %d 行重复指定 INDEX 01", i+1)
			}
			var m, s, f int
			if n, err := fmt.Sscanf(words[2], "%d:%d:%d", &m, &s, &f); err != nil || n != 3 || m < 0 || s < 0 || s > 59 || f < 0 || f >= 75 {
				return nil, fmt.Errorf("CUE 第 %d 行的分轨时间「%s」无效", i+1, words[2])
			}
			// EAC may place TRACK and INDEX 00 in the previous FILE. Only
			// INDEX 01 identifies the file containing the start of the song.
			sheet := &sheets[len(sheets)-1]
			track.Start = float64(m)*60 + float64(s) + float64(f)/75
			if n := len(sheet.Tracks); n > 0 && track.Start <= sheet.Tracks[n-1].Start {
				return nil, fmt.Errorf("CUE 第 %d 轨的起始时间没有晚于上一轨", track.Number)
			}
			sheet.Tracks = append(sheet.Tracks, *track)
			track = &sheet.Tracks[len(sheet.Tracks)-1]
		}
	}
	if len(sheets) == 0 {
		return nil, errors.New("CUE 缺少 FILE 音频文件名")
	}
	if track != nil && track.Start < 0 {
		return nil, fmt.Errorf("CUE 第 %d 轨缺少 INDEX 01 起始时间", track.Number)
	}
	for i := range sheets {
		if len(sheets[i].Tracks) == 0 {
			return nil, fmt.Errorf("CUE 的音频「%s」未包含音轨", sheets[i].File)
		}
		sheets[i].Album, sheets[i].Artist = album, artist
		sheets[i].MultiFile = len(sheets) > 1
	}
	return sheets, nil
}
