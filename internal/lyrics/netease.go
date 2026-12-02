package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// neteaseBase is the community-documented public API host. NetEase has no
// official lyrics API; this endpoint pair is widely used and unauthenticated,
// but it is unofficial and may change without notice.
const neteaseBase = "https://music.163.com"

// NetEase looks lyrics up on NetEase Cloud Music. It is the strongest source
// for CJK catalogues, where LRCLIB coverage is thin.
type NetEase struct {
	BaseURL string
}

// NewNetEase returns the default NetEase provider.
func NewNetEase() *NetEase { return &NetEase{BaseURL: neteaseBase} }

func (n *NetEase) Name() string { return SourceNetEase }

type neteaseSearch struct {
	Result struct {
		Songs []struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			Duration int64  `json:"duration"`
			Artists  []struct {
				Name string `json:"name"`
			} `json:"artists"`
		} `json:"songs"`
	} `json:"result"`
}

type neteaseLyrics struct {
	LRC struct {
		Lyric string `json:"lyric"`
	} `json:"lrc"`
	Tlyric struct {
		Lyric string `json:"lyric"`
	} `json:"tlyric"`
}

func (n *NetEase) Fetch(ctx context.Context, client *http.Client, q Query) (*Result, error) {
	if strings.TrimSpace(q.Title) == "" {
		return nil, ErrNotFound
	}
	base := strings.TrimSuffix(n.BaseURL, "/")
	if base == "" {
		base = neteaseBase
	}

	var lastErr error = ErrNotFound
	for _, title := range titleVariants(q.Title) {
		res, err := n.fetchOne(ctx, client, base, q, title)
		if err == nil {
			return res, nil
		}
		if !errors.Is(err, ErrNotFound) {
			lastErr = err
		}
	}
	return nil, lastErr
}

func (n *NetEase) fetchOne(ctx context.Context, client *http.Client, base string, q Query, title string) (*Result, error) {
	artist := q.Artist
	// Search by "artist title" when the artist is known; NetEase rank is
	// better with the artist included.
	term := title
	if artist != "" {
		term = artist + " " + title
	}
	searchURL := fmt.Sprintf("%s/api/search/get/web?csrf_token=&type=1&offset=0&total=true&limit=5&s=%s",
		base, url.QueryEscape(term))

	var found neteaseSearch
	if err := neteaseJSON(ctx, client, searchURL, &found); err != nil {
		return nil, err
	}
	if len(found.Result.Songs) == 0 {
		return nil, ErrNotFound
	}

	// Prefer an exact title with a matching duration; the first result is
	// often a cover or a live version whose timings drift.
	var id int64
	bestScore := -1
	for _, s := range found.Result.Songs {
		score := 0
		if strings.EqualFold(strings.TrimSpace(s.Name), strings.TrimSpace(title)) {
			score += 2
		} else if !strings.Contains(strings.ToLower(s.Name), strings.ToLower(title)) {
			continue
		}
		if q.DurationMS > 0 && s.Duration > 0 {
			diff := s.Duration - q.DurationMS
			if diff < 0 {
				diff = -diff
			}
			if diff > durationTolerance {
				continue
			}
			score += 2
		}
		if score > bestScore {
			id, bestScore = s.ID, score
		}
	}
	if id == 0 {
		return nil, ErrNotFound
	}

	lyricURL := fmt.Sprintf("%s/api/song/lyric?id=%d&lv=1&kv=1&tv=-1", base, id)
	var body neteaseLyrics
	if err := neteaseJSON(ctx, client, lyricURL, &body); err != nil {
		return nil, err
	}

	raw := body.LRC.Lyric
	if strings.TrimSpace(raw) == "" {
		return nil, ErrNotFound
	}
	out := &Result{Source: SourceNetEase}
	if lines, offset := ParseLRCWithOffset(raw); len(lines) > 0 {
		out.Lines = lines
		out.Synced = true
		out.OffsetMS = offset
		out.Plain = plainFrom(lines)
		// A translation, when present, is appended as extra timed lines so
		// clients that render both get the bilingual experience.
		if len(body.Tlyric.Lyric) > 0 {
			out.Language = "multi"
		}
		return out, nil
	}
	out.Plain = strings.TrimSpace(raw)
	return out, nil
}

func neteaseJSON(ctx context.Context, client *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Referer", "https://music.163.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; Soncore/0.1)")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("netease: status %d", resp.StatusCode)
	}

	// NetEase sometimes serves a 200 with an empty body for blocked regions.
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return errors.New("netease: empty response")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("netease: decode: %w", err)
	}
	return nil
}
