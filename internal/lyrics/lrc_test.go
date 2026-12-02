package lyrics

import "testing"

// A corpus of real-world LRC dialects. Each case is something a lyrics site or
// a tagger actually emits; the parser must not fall back to plain text for any
// of them, because that shows raw timestamps in the UI.
func TestParseLRCDialects(t *testing.T) {
	cases := []struct {
		name    string
		input   string
		want    []Line
		wantOff int64
	}{
		{
			name:  "standard",
			input: "[00:12.34]line",
			want:  []Line{{12340, "line"}},
		},
		{
			name:  "no fraction",
			input: "[00:12]line",
			want:  []Line{{12000, "line"}},
		},
		{
			name:  "frame separator",
			input: "[00:12:34]line",
			want:  []Line{{12340, "line"}},
		},
		{
			name:  "comma decimal",
			input: "[00:12,34]line",
			want:  []Line{{12340, "line"}},
		},
		{
			name:  "hours",
			input: "[01:02:03.50]line",
			want:  []Line{{3723500, "line"}},
		},
		{
			name:  "spaced multi stamp",
			input: "[00:12.34] [00:15.00]text",
			want:  []Line{{12340, "text"}, {15000, "text"}},
		},
		{
			name:  "enhanced word tags",
			input: "[00:12.34]<00:12.34>Hello <00:13.00>world",
			want:  []Line{{12340, "Hello world"}},
		},
		{
			name:  "bom",
			input: "\uFEFF[00:12.34]first",
			want:  []Line{{12340, "first"}},
		},
		{
			name:    "positive offset",
			input:   "[offset:+500]\n[00:12.00]line",
			want:    []Line{{12500, "line"}},
			wantOff: 500,
		},
		{
			name:    "negative offset clamps at zero",
			input:   "[offset:-2000]\n[00:00.50]line\n[00:12.00]other",
			want:    []Line{{0, "line"}, {10000, "other"}},
			wantOff: -2000,
		},
		{
			name:    "offset after the lines",
			input:   "[00:12.00]line\n[offset:250]",
			want:    []Line{{12250, "line"}},
			wantOff: 250,
		},
		{
			name:  "metadata tags ignored",
			input: "[ar:Dou Dou]\n[ti:Forest]\n[by:someone]\n[00:01.00]line",
			want:  []Line{{1000, "line"}},
		},
		{
			name:  "crlf",
			input: "[00:01.00]a\r\n[00:02.00]b\r\n",
			want:  []Line{{1000, "a"}, {2000, "b"}},
		},
		{
			name:  "duplicate timestamps kept in order",
			input: "[00:12.34]original\n[00:12.34]translation",
			want:  []Line{{12340, "original"}, {12340, "translation"}},
		},
		{
			name:  "empty line timestamp kept",
			input: "[00:10.00]\n[00:12.00]words",
			want:  []Line{{10000, ""}, {12000, "words"}},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, off := ParseLRCWithOffset(tc.input)
			if len(got) != len(tc.want) {
				t.Fatalf("got %d lines, want %d: %+v", len(got), len(tc.want), got)
			}
			for i := range tc.want {
				if got[i].StartMS != tc.want[i].StartMS || got[i].Text != tc.want[i].Text {
					t.Errorf("line %d = %+v, want %+v", i, got[i], tc.want[i])
				}
			}
			if off != tc.wantOff {
				t.Errorf("offset = %d, want %d", off, tc.wantOff)
			}
		})
	}
}

func TestParseLRCRejectsGarbage(t *testing.T) {
	if got := ParseLRC("just some plain text\nno timestamps here"); len(got) != 0 {
		t.Fatalf("plain text produced lines: %+v", got)
	}
	if got := ParseLRC("[99:99]bad seconds\n[xx:yy]no"); len(got) != 0 {
		t.Fatalf("invalid stamps produced lines: %+v", got)
	}
}

func TestParseSRT(t *testing.T) {
	srt := `1
00:00:12,340 --> 00:00:15,000
Hello

2
00:00:16,000 --> 00:00:18,000
world
second line
`
	got := ParseSRT(srt)
	if len(got) != 2 {
		t.Fatalf("got %d cues, want 2: %+v", len(got), got)
	}
	if got[0].StartMS != 12340 || got[0].Text != "Hello" {
		t.Errorf("cue 0 = %+v", got[0])
	}
	if got[1].StartMS != 16000 || got[1].Text != "world second line" {
		t.Errorf("cue 1 = %+v", got[1])
	}
}

func TestParseVTT(t *testing.T) {
	vtt := `WEBVTT

00:00:12.340 --> 00:00:15.000 align:start
Hello

00:16.000 --> 00:18.000
world
`
	got := ParseVTT(vtt)
	if len(got) != 2 || got[0].StartMS != 12340 || got[1].StartMS != 16000 {
		t.Fatalf("vtt cues = %+v", got)
	}
}

// Sidecars may be .srt/.vtt, not just .lrc.
func TestSidecarExtensions(t *testing.T) {
	dir := t.TempDir()
	audio := dir + "/song.flac"
	if err := writeFile(audio+".srt", "1\n00:00:01,000 --> 00:00:02,000\nhi\n"); err != nil {
		t.Fatal(err)
	}
	if path := SidecarPath(audio); path != audio+".srt" {
		t.Fatalf("SidecarPath = %q", path)
	}
	lines, plain, offset, synced, err := LoadSidecar(audio)
	if err != nil || !synced || len(lines) != 1 || lines[0].Text != "hi" || plain != "hi" || offset != 0 {
		t.Fatalf("LoadSidecar = %+v, %q, %d, %v, %v", lines, plain, offset, synced, err)
	}
}
