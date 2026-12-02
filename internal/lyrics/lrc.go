// Package lyrics parses LRC files. Milestone 2 layers the LRCLIB/NetEase/QQ
// waterfall on top of this; sidecar files are handled here from day one.
package lyrics

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Line is one timed lyrics line.
type Line struct {
	StartMS int64  `json:"start"`
	Text    string `json:"value"`
}

// ParseLRC converts LRC text into sorted lines. A line may carry several
// timestamps (`[00:12.00][01:20.00]same text`), all of which are emitted.
func ParseLRC(data string) []Line {
	var out []Line
	for _, raw := range strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		stamps, text := splitTimestamps(raw)
		if len(stamps) == 0 {
			continue
		}
		for _, ms := range stamps {
			out = append(out, Line{StartMS: ms, Text: text})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].StartMS < out[j].StartMS })
	return out
}

// splitTimestamps returns the leading [mm:ss(.xx)] stamps and the remaining text.
func splitTimestamps(line string) ([]int64, string) {
	var stamps []int64
	rest := line
	for strings.HasPrefix(rest, "[") {
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			break
		}
		inner := rest[1:end]
		rest = rest[end+1:]
		if ms, ok := parseStamp(inner); ok {
			stamps = append(stamps, ms)
		}
		// Non-time tags like [ar:Artist] are dropped.
	}
	return stamps, strings.TrimSpace(rest)
}

func parseStamp(s string) (int64, bool) {
	colon := strings.IndexByte(s, ':')
	if colon < 0 {
		return 0, false
	}
	minutes, err := strconv.Atoi(strings.TrimSpace(s[:colon]))
	if err != nil {
		return 0, false
	}
	rest := strings.TrimSpace(s[colon+1:])
	secondsPart := rest
	frac := ""
	if dot := strings.IndexAny(rest, ".:"); dot >= 0 {
		secondsPart = rest[:dot]
		frac = rest[dot+1:]
	}
	seconds, err := strconv.Atoi(secondsPart)
	if err != nil {
		return 0, false
	}
	ms := int64(0)
	if frac != "" {
		// .5 => 500ms, .50 => 500ms, .500 => 500ms
		for len(frac) < 3 {
			frac += "0"
		}
		frac = frac[:3]
		n, err := strconv.Atoi(frac)
		if err != nil {
			return 0, false
		}
		ms = int64(n)
	}
	return int64(minutes)*60_000 + int64(seconds)*1000 + ms, true
}

// SidecarPath returns the .lrc path for an audio file, checking both the
// "song.flac -> song.lrc" and "song.flac -> song.flac.lrc" conventions.
func SidecarPath(audioPath string) string {
	base := strings.TrimSuffix(audioPath, filepath.Ext(audioPath))
	for _, candidate := range []string{base + ".lrc", audioPath + ".lrc"} {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate
		}
	}
	return ""
}

// LoadSidecar reads and parses a sidecar file. synced reports whether any
// timestamps were present.
func LoadSidecar(audioPath string) (lines []Line, plain string, synced bool, err error) {
	path := SidecarPath(audioPath)
	if path == "" {
		return nil, "", false, os.ErrNotExist
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", false, err
	}
	lines = ParseLRC(string(data))
	if len(lines) == 0 {
		return nil, strings.TrimSpace(string(data)), false, nil
	}

	var b strings.Builder
	for _, l := range lines {
		if l.Text != "" {
			b.WriteString(l.Text)
			b.WriteByte('\n')
		}
	}
	return lines, strings.TrimSpace(b.String()), true, nil
}
