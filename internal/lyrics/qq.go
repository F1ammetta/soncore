package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// QQ Music is the last provider in the waterfall. Like NetEase's, its lyric
// endpoints are unofficial: HTML-escaped LRC behind a JSONP-shaped response.
type QQ struct {
	BaseURL string
}

// NewQQ returns the default QQ Music provider.
func NewQQ() *QQ { return &QQ{BaseURL: "https://c.y.qq.com"} }

func (q *QQ) Name() string { return SourceQQ }

type qqSearch struct {
	Data struct {
		Song struct {
			List []struct {
				SongMID  string `json:"songmid"`
				SongName string `json:"songname"`
				Interval int    `json:"interval"`
				Singers  []struct {
					Name string `json:"name"`
				} `json:"singer"`
			} `json:"list"`
		} `json:"song"`
	} `json:"data"`
}

type qqLyrics struct {
	RetCode int    `json:"retcode"`
	Lyric   string `json:"lyric"`
	Trans   string `json:"trans"`
}

func (q *QQ) Fetch(ctx context.Context, client *http.Client, qy Query) (*Result, error) {
	if strings.TrimSpace(qy.Title) == "" {
		return nil, ErrNotFound
	}
	base := strings.TrimSuffix(q.BaseURL, "/")
	if base == "" {
		base = "https://c.y.qq.com"
	}

	var lastErr error = ErrNotFound
	for _, title := range titleVariants(qy.Title) {
		res, err := q.fetchOne(ctx, client, base, qy, title)
		if err == nil {
			return res, nil
		}
		if !errors.Is(err, ErrNotFound) {
			lastErr = err
		}
	}
	return nil, lastErr
}

func (q *QQ) fetchOne(ctx context.Context, client *http.Client, base string, qy Query, title string) (*Result, error) {
	artist := qy.Artist
	term := title
	if artist != "" {
		term = artist + " " + title
	}
	searchURL := fmt.Sprintf("%s/soso/fcgi-bin/client_search_cp?format=json&n=5&p=1&w=%s",
		base, url.QueryEscape(term))

	var found qqSearch
	if err := qqJSON(ctx, client, searchURL, &found); err != nil {
		return nil, err
	}
	list := found.Data.Song.List
	if len(list) == 0 {
		return nil, ErrNotFound
	}

	mid := ""
	bestScore := -1
	for _, s := range list {
		score := 0
		if strings.EqualFold(strings.TrimSpace(s.SongName), strings.TrimSpace(title)) {
			score += 2
		} else if !strings.Contains(strings.ToLower(s.SongName), strings.ToLower(title)) {
			continue
		}
		if qy.DurationMS > 0 && s.Interval > 0 {
			diff := int64(s.Interval)*1000 - qy.DurationMS
			if diff < 0 {
				diff = -diff
			}
			if diff > durationTolerance {
				continue
			}
			score += 2
		}
		if score > bestScore {
			mid, bestScore = s.SongMID, score
		}
	}
	if mid == "" {
		return nil, ErrNotFound
	}

	lyricURL := fmt.Sprintf("%s/lyric/fcgi-bin/fcg_query_lyric_new.fcg?songmid=%s&format=json&nobase64=1",
		base, url.QueryEscape(mid))

	var body qqLyrics
	if err := qqJSON(ctx, client, lyricURL, &body); err != nil {
		return nil, err
	}
	if body.RetCode != 0 {
		return nil, ErrNotFound
	}

	raw := html.UnescapeString(body.Lyric)
	if strings.TrimSpace(raw) == "" {
		return nil, ErrNotFound
	}

	out := &Result{Source: SourceQQ}
	if lines, offset := ParseLRCWithOffset(raw); len(lines) > 0 {
		out.Lines = lines
		out.Synced = true
		out.OffsetMS = offset
		out.Plain = plainFrom(lines)
		if strings.TrimSpace(body.Trans) != "" {
			out.Language = "multi"
		}
		return out, nil
	}
	out.Plain = strings.TrimSpace(raw)
	return out, nil
}

func qqJSON(ctx context.Context, client *http.Client, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Referer", "https://y.qq.com/")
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
		return fmt.Errorf("qq: status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	payload := stripJSONP(string(data))
	if len(payload) == 0 {
		return ErrNotFound
	}
	if err := json.Unmarshal(payload, out); err != nil {
		return fmt.Errorf("qq: decode: %w", err)
	}
	return nil
}

// stripJSONP unwraps `callback({...})` / `MusicJsonCallback({...});`.
func stripJSONP(s string) []byte {
	s = strings.TrimSpace(s)
	start := strings.IndexByte(s, '{')
	end := strings.LastIndexByte(s, '}')
	if start < 0 || end < start {
		return nil
	}
	return []byte(s[start : end+1])
}
