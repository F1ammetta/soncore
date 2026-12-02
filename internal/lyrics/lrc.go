// Package lyrics parses LRC files. The waterfall over LRCLIB/NetEase/QQ lives
// in service.go; sidecar files are handled here.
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
	// StartMS is the absolute time; the [offset:…] tag has already been
	// applied. Zero is a valid start (the line begins with the track).
	StartMS int64  `json:"start"`
	Text    string `json:"value"`
}

// ParseLRC converts LRC text into sorted lines. It accepts the dialects real
// files use: [mm:ss], [mm:ss.xx], [mm:ss,xx], [mm:ss:xx] (frame separator),
// [hh:mm:ss.xx], several stamps on one line, whitespace between stamps,
// enhanced word tags, a UTF-8 BOM, and [offset:±ms].
func ParseLRC(data string) []Line {
	lines, _ := ParseLRCWithOffset(data)
	return lines
}

// ParseLRCWithOffset also returns the document offset in milliseconds, so a
// client can expose a nudge control that starts from the file's own value.
func ParseLRCWithOffset(data string) ([]Line, int64) {
	text := normalizeNewlines(stripBOM(data))
	// The offset tag can appear after the lines it affects, so resolve it
	// before emitting anything.
	offset := int64(0)
	for _, raw := range strings.Split(text, "\n") {
		if _, _, off, ok := parseTimedLine(raw); ok && off != nil {
			offset = *off
		}
	}

	var out []Line
	for _, raw := range strings.Split(text, "\n") {
		stamps, line, _, _ := parseTimedLine(raw)
		for _, ms := range stamps {
			out = append(out, Line{StartMS: offset + ms, Text: line})
		}
	}

	sort.SliceStable(out, func(i, j int) bool { return out[i].StartMS < out[j].StartMS })
	for i := range out {
		if out[i].StartMS < 0 {
			out[i].StartMS = 0
		}
	}
	return out, offset
}

// parseTimedLine pulls every leading [tag] off one line. It returns the
// timestamps in milliseconds before the offset, the remaining text with
// enhanced-LRC word tags removed, and the offset when the line carried one.
func parseTimedLine(line string) (stamps []int64, text string, offset *int64, ok bool) {
	line = strings.TrimSpace(line)
	rest := line
	for {
		rest = strings.TrimLeft(rest, " \t")
		if !strings.HasPrefix(rest, "[") {
			break
		}
		end := strings.IndexByte(rest, ']')
		if end < 0 {
			break
		}
		inner := rest[1:end]
		rest = rest[end+1:]

		if ms, valid := parseStamp(inner); valid {
			stamps = append(stamps, ms)
			ok = true
			continue
		}
		if value, isOffset := parseOffsetTag(inner); isOffset {
			offset = &value
			ok = true
		}
		// Any other tag ([ar:], [ti:], [by:], …) is metadata: drop it.
	}

	text = stripWordTags(rest)
	return stamps, text, offset, ok
}

// parseOffsetTag understands `offset:+500`, `offset:-250` and `offset:250`.
func parseOffsetTag(s string) (int64, bool) {
	lower := strings.ToLower(strings.TrimSpace(s))
	if !strings.HasPrefix(lower, "offset:") {
		return 0, false
	}
	raw := strings.TrimSpace(strings.TrimPrefix(lower, "offset:"))
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}

// parseStamp parses the inside of a [..] timestamp.
//
//	mm:ss        mm:ss.xx  mm:ss,xx  mm:ss:xx (frame separator)   hh:mm:ss[.,]xx
func parseStamp(s string) (int64, bool) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	switch len(parts) {
	case 2:
		minutes, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil || minutes < 0 {
			return 0, false
		}
		seconds, frac, ok := splitSeconds(parts[1])
		if !ok || seconds >= 60 {
			return 0, false
		}
		return int64(minutes)*60_000 + int64(seconds)*1000 + frac, true
	case 3:
		// Three colon-separated parts are either hh:mm:ss(.xx) or the legacy
		// mm:ss:ff frame separator. A bare two-digit tail with no hours means
		// frames: [00:12:34] is 12.34 s, while [01:02:03.50] is 1 h 2 m 3.5 s.
		hours, err := strconv.Atoi(strings.TrimSpace(parts[0]))
		if err != nil || hours < 0 {
			return 0, false
		}
		minutes, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || minutes < 0 || minutes >= 60 {
			return 0, false
		}
		tail := strings.TrimSpace(parts[2])
		if hours == 0 && !strings.ContainsAny(tail, ".,:") && len(tail) == 2 {
			frames, err := strconv.Atoi(tail)
			if err != nil || frames >= 100 {
				return 0, false
			}
			// parts[0]:parts[1]:frames = mm:ss.ff
			mm, _ := strconv.Atoi(strings.TrimSpace(parts[0]))
			ss, _ := strconv.Atoi(strings.TrimSpace(parts[1]))
			return int64(mm)*60_000 + int64(ss)*1000 + int64(frames)*10, true
		}
		seconds, frac, ok := splitSeconds(tail)
		if !ok || seconds >= 60 {
			return 0, false
		}
		return int64(hours)*3_600_000 + int64(minutes)*60_000 + int64(seconds)*1000 + frac, true
	default:
		return 0, false
	}
}

// splitSeconds splits the seconds part from its fraction, accepting . , or :
// as the separator (the last is the legacy frame separator: 12:34 = 12.340 s).
func splitSeconds(rest string) (seconds int64, ms int64, ok bool) {
	rest = strings.TrimSpace(rest)
	secPart := rest
	frac := ""
	if i := strings.IndexAny(rest, ".,:"); i >= 0 {
		secPart = rest[:i]
		frac = rest[i+1:]
	}
	n, err := strconv.Atoi(strings.TrimSpace(secPart))
	if err != nil || n < 0 {
		return 0, 0, false
	}
	if frac == "" {
		return int64(n), 0, true
	}
	if len(frac) > 3 {
		frac = frac[:3]
	}
	for len(frac) < 3 {
		frac += "0"
	}
	m, err := strconv.Atoi(frac)
	if err != nil {
		return 0, 0, false
	}
	return int64(n), int64(m), true
}

// stripWordTags removes enhanced-LRC word timings: <00:12.34>word.
func stripWordTags(s string) string {
	for {
		open := strings.IndexByte(s, '<')
		if open < 0 {
			return strings.TrimSpace(s)
		}
		end := strings.IndexByte(s[open:], '>')
		if end < 0 {
			return strings.TrimSpace(s)
		}
		s = s[:open] + s[open+end+1:]
	}
}

func stripBOM(s string) string {
	return strings.TrimPrefix(s, "\uFEFF")
}

func normalizeNewlines(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

// ParseSRT converts SubRip cues into timed lines (each cue contributes its
// start time and its text joined with a space).
func ParseSRT(data string) []Line { return parseCues(data, false) }

// ParseVTT converts WebVTT cues into timed lines.
func ParseVTT(data string) []Line { return parseCues(data, true) }

func parseCues(data string, vtt bool) []Line {
	lines := strings.Split(normalizeNewlines(stripBOM(data)), "\n")
	var out []Line
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if !strings.Contains(line, "-->") {
			continue
		}
		startRaw := strings.TrimSpace(strings.SplitN(line, "-->", 2)[0])
		start, ok := parseCueStamp(startRaw)
		if !ok {
			continue
		}
		var text []string
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "" {
				i = j
				break
			}
			text = append(text, strings.TrimSpace(lines[j]))
			i = j
		}
		out = append(out, Line{StartMS: start, Text: strings.Join(text, " ")})
	}
	return out
}

// parseCueStamp accepts 00:00:12,340 (SRT) and 00:00:12.340 / 00:12.340 (VTT).
func parseCueStamp(s string) (int64, bool) {
	s = strings.TrimSpace(strings.Fields(s)[0])
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	secondsPart := parts[len(parts)-1]
	minutesPart := parts[len(parts)-2]
	var hours int
	if len(parts) == 3 {
		h, err := strconv.Atoi(parts[0])
		if err != nil {
			return 0, false
		}
		hours = h
	}
	minutes, err := strconv.Atoi(minutesPart)
	if err != nil || minutes < 0 || minutes >= 60 {
		return 0, false
	}
	seconds, frac, ok := splitSeconds(secondsPart)
	if !ok || seconds >= 60 {
		return 0, false
	}
	return int64(hours)*3_600_000 + int64(minutes)*60_000 + seconds*1000 + frac, true
}

// SidecarPath returns the timed sidecar for an audio file, checking both the
// "song.flac -> song.lrc" and "song.flac -> song.flac.lrc" conventions and the
// three common extensions.
func SidecarPath(audioPath string) string {
	base := strings.TrimSuffix(audioPath, filepath.Ext(audioPath))
	for _, ext := range []string{".lrc", ".srt", ".vtt"} {
		for _, candidate := range []string{base + ext, audioPath + ext} {
			if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

// LoadSidecar reads and parses a sidecar file. offset is the document's
// [offset:…] value, and synced reports whether any timestamps were present.
func LoadSidecar(audioPath string) (lines []Line, plain string, offset int64, synced bool, err error) {
	path := SidecarPath(audioPath)
	if path == "" {
		return nil, "", 0, false, os.ErrNotExist
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", 0, false, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".srt":
		lines = ParseSRT(string(data))
	case ".vtt":
		lines = ParseVTT(string(data))
	default:
		lines, offset = ParseLRCWithOffset(string(data))
	}
	if len(lines) == 0 {
		return nil, strings.TrimSpace(string(data)), offset, false, nil
	}

	var b strings.Builder
	for _, l := range lines {
		if l.Text != "" {
			b.WriteString(l.Text)
			b.WriteByte('\n')
		}
	}
	return lines, strings.TrimSpace(b.String()), offset, true, nil
}
