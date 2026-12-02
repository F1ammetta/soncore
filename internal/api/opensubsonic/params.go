package opensubsonic

import (
	"net/http"
	"strconv"
	"strings"
)

// params is a thin typed reader over the query string plus form values
// (OpenSubsonic `formPost` extension).
type params struct{ r *http.Request }

func newParams(r *http.Request) params { return params{r: r} }

func (p params) raw(key string) string {
	if v := p.r.URL.Query().Get(key); v != "" {
		return v
	}
	if p.r.Method == http.MethodPost {
		if err := p.r.ParseForm(); err == nil {
			return p.r.PostForm.Get(key)
		}
	}
	return ""
}

func (p params) str(key, def string) string {
	if v := p.raw(key); v != "" {
		return v
	}
	return def
}

func (p params) int(key string, def int) int {
	v := p.raw(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func (p params) int64(key string, def int64) int64 {
	v := p.raw(key)
	if v == "" {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return def
	}
	return n
}

func (p params) bool(key string, def bool) bool {
	v := p.raw(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}

// list reads repeated values (e.g. `id=a&id=b`) and comma-separated values.
func (p params) list(key string) []string {
	vals := p.r.URL.Query()[key]
	if len(vals) == 0 && p.r.Method == http.MethodPost {
		if err := p.r.ParseForm(); err == nil {
			vals = p.r.PostForm[key]
		}
	}
	var out []string
	for _, v := range vals {
		for _, part := range strings.Split(v, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				out = append(out, part)
			}
		}
	}
	return out
}
