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

// requestValue reads a parameter from the query string or, when the client
// uses the formPost extension, from the urlencoded body.
func requestValue(r *http.Request, key string) string {
	if r.Form == nil {
		_ = r.ParseForm()
	}
	if r.Form == nil {
		return r.URL.Query().Get(key)
	}
	return r.Form.Get(key)
}

func (p params) raw(key string) string {
	return requestValue(p.r, key)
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
