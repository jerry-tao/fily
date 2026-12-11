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
type cueSheet struct {
	File, Album, Artist string
	Tracks              []cueTrack
}

func parseCue(data string) (cueSheet, error) {
	var sheet cueSheet
	var track *cueTrack
	invalid := errors.New("CUE 引用或分轨时间无效")
	for _, line := range strings.Split(strings.TrimPrefix(data, "\uFEFF"), "\n") {
		line = strings.TrimSpace(line)
		words := strings.Fields(line)
		if len(words) < 2 {
			continue
		}
		value := strings.Trim(strings.TrimSpace(line[len(words[0]):]), "\"")
		switch strings.ToUpper(words[0]) {
		case "FILE":
			if sheet.File != "" {
				return sheet, errors.New("暂只支持单文件 CUE")
			}
			if len(words) < 3 {
				return sheet, invalid
			}
			raw := strings.TrimSpace(line[len(words[0]):])
			sheet.File = strings.Trim(strings.TrimSpace(raw[:len(raw)-len(words[len(words)-1])]), "\"")
			if filepath.Base(sheet.File) != sheet.File || strings.ContainsAny(sheet.File, "/\\") {
				return sheet, invalid
			}
		case "TRACK":
			n, err := strconv.Atoi(words[1])
			if err != nil || len(words) < 3 || !strings.EqualFold(words[2], "audio") || n < 1 || (track != nil && n <= track.Number) {
				return sheet, invalid
			}
			sheet.Tracks = append(sheet.Tracks, cueTrack{Number: n, Start: -1})
			track = &sheet.Tracks[len(sheet.Tracks)-1]
		case "TITLE":
			if track == nil {
				sheet.Album = value
			} else {
				track.Title = value
			}
		case "PERFORMER":
			if track == nil {
				sheet.Artist = value
			} else {
				track.Artist = value
			}
		case "INDEX":
			if words[1] != "01" {
				continue
			}
			if len(words) != 3 || track == nil {
				return sheet, invalid
			}
			var m, s, f int
			if n, err := fmt.Sscanf(words[2], "%d:%d:%d", &m, &s, &f); err != nil || n != 3 || m < 0 || s < 0 || s > 59 || f < 0 || f >= 75 {
				return sheet, invalid
			}
			track.Start = float64(m*60+s) + float64(f)/75
		}
	}
	last := -1.0
	for _, t := range sheet.Tracks {
		if t.Start <= last {
			return sheet, invalid
		}
		last = t.Start
	}
	if sheet.File == "" || len(sheet.Tracks) == 0 {
		return sheet, invalid
	}
	return sheet, nil
}
