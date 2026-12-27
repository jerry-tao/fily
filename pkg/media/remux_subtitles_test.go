package media

import (
	"strings"
	"testing"

	"github.com/jerry-tao/fily/pkg/video"
)

func TestParseRemuxSubtitleFile(t *testing.T) {
	cases := []struct {
		name      string
		wantKey   string
		wantKind  string
		wantStart int
		wantOK    bool
	}{
		{"sub_s0.m3u8", "s0", "playlist", 0, true},
		{"sub_s0.vtt", "s0", "vtt", 0, true},
		{"sub_s0_0.vtt", "s0", "segment", 0, true},
		{"sub_s0_120.vtt", "s0", "segment", 120, true},
		{"sub_e0123456789abcdef0123456789abcdef.vtt", "e0123456789abcdef0123456789abcdef", "vtt", 0, true},
		{"sub_s0_9999999.vtt", "", "", 0, false},
		{"seg_00000.m4s", "", "", 0, false},
	}

	for _, tc := range cases {
		key, kind, start, ok := ParseRemuxSubtitleFile(tc.name)
		if ok != tc.wantOK || key != tc.wantKey || kind != tc.wantKind || start != tc.wantStart {
			t.Errorf("ParseRemuxSubtitleFile(%q) = (%q, %q, %d, %v), want (%q, %q, %d, %v)",
				tc.name, key, kind, start, ok, tc.wantKey, tc.wantKind, tc.wantStart, tc.wantOK)
		}
	}
}

func TestBuildSubtitleMediaPlaylistEmbeddedSegmented(t *testing.T) {
	pl := string(buildSubtitleMediaPlaylist("s0", 145.5))
	if !strings.Contains(pl, "#EXT-X-TARGETDURATION:60\n") {
		t.Fatalf("expected 60s target duration, got:\n%s", pl)
	}
	for _, want := range []string{
		"#EXTINF:60.000,\nsub_s0_0.vtt\n",
		"#EXTINF:60.000,\nsub_s0_60.vtt\n",
		"#EXTINF:25.500,\nsub_s0_120.vtt\n",
		"#EXT-X-ENDLIST\n",
	} {
		if !strings.Contains(pl, want) {
			t.Errorf("missing %q in playlist:\n%s", want, pl)
		}
	}
}

func TestBuildSubtitleMediaPlaylistExternalSingleFile(t *testing.T) {
	pl := string(buildSubtitleMediaPlaylist("e0123456789abcdef0123456789abcdef", 145.5))
	if !strings.Contains(pl, "#EXT-X-TARGETDURATION:146\n") {
		t.Fatalf("expected 146s target duration for external sub, got:\n%s", pl)
	}
	if !strings.Contains(pl, "sub_e0123456789abcdef0123456789abcdef.vtt\n") {
		t.Fatalf("expected single vtt entry for external sub, got:\n%s", pl)
	}
}

func TestRemuxMasterAlternateAudio(t *testing.T) {
	info := &video.ProbeInfo{VideoCodec: "hevc", Width: 3840, Height: 2160,
		AudioTracks: []video.AudioTrack{{Codec: "aac", Channels: 2}, {Codec: "truehd", Channels: 8}}}
	tracks := []Track{{ID: "a1", Kind: "audio", Language: "jpn"}, {ID: "s0", Kind: "subtitle", Language: "zho"}}
	data, ok := buildRemuxMasterPlaylist(info, tracks, 1)
	if !ok {
		t.Fatal("expected audio master")
	}
	for _, want := range []string{
		"NAME=\"EAC3\",LANGUAGE=\"ja\",DEFAULT=YES,AUTOSELECT=YES,CHANNELS=\"6\",URI=\"native.m3u8\"",
		"NAME=\"AAC Stereo (Compatible)\",LANGUAGE=\"ja\",DEFAULT=NO,AUTOSELECT=YES,CHANNELS=\"2\",URI=\"aac.m3u8\"",
		"AUDIO=\"audio\",SUBTITLES=\"subs\"",
		"stream.m3u8",
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %q in %s", want, data)
		}
	}
	_, ok = buildRemuxMasterPlaylist(info, nil, 0)
	if ok {
		t.Fatal("stereo AAC should remain muxed")
	}
	data, ok = buildRemuxMasterPlaylist(info, nil, 1)
	if !ok || !strings.Contains(string(data), "AUDIO=\"audio\"") {
		t.Fatal("alternate audio must work even with no subtitles")
	}
}
