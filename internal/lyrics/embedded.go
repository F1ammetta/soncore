package lyrics

import (
	"errors"
	"os"
	"strings"

	"github.com/dhowden/tag"
)

// ErrNotFound is returned when no source could supply lyrics.
var ErrNotFound = errors.New("lyrics: not found")

// EmbeddedLyrics reads the lyrics tag from an audio file. Many taggers store
// plain text there; a synced LRC body is detected by its timestamps.
func EmbeddedLyrics(audioPath string) (lines []Line, plain string, synced bool, err error) {
	f, err := os.Open(audioPath)
	if err != nil {
		return nil, "", false, err
	}
	defer f.Close()

	m, err := tag.ReadFrom(f)
	if err != nil {
		return nil, "", false, err
	}
	raw := m.Lyrics()
	if raw == "" {
		return nil, "", false, ErrNotFound
	}

	if parsed := ParseLRC(raw); len(parsed) > 0 {
		return parsed, plainFrom(parsed), true, nil
	}
	return nil, raw, false, nil
}

// plainFrom joins timed lines into unstyled text.
func plainFrom(lines []Line) string {
	var b []byte
	for _, l := range lines {
		if l.Text == "" {
			continue
		}
		b = append(b, l.Text...)
		b = append(b, '\n')
	}
	if len(b) > 0 {
		b = b[:len(b)-1]
	}
	return string(b)
}

// plainLines turns unsynced text into lines without timestamps. OpenSubsonic
// clients still render `synced=false` lyrics line by line, so a plain document
// must not be returned with an empty line list.
func plainLines(text string) []Line {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []Line
	for _, raw := range strings.Split(text, "\n") {
		out = append(out, Line{Text: strings.TrimRight(raw, "\r")})
	}
	// Drop trailing blank lines; keep internal ones for stanza breaks.
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1].Text) == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// normalize guarantees that every result carries at least one of Lines/Plain,
// and that plain lyrics have a line list.
func normalize(r *Result) *Result {
	if r == nil {
		return nil
	}
	if len(r.Lines) == 0 && strings.TrimSpace(r.Plain) != "" {
		r.Lines = plainLines(r.Plain)
	}
	if strings.TrimSpace(r.Plain) == "" && len(r.Lines) > 0 {
		r.Plain = plainFrom(r.Lines)
	}
	return r
}
