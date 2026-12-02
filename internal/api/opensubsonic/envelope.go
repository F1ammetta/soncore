package opensubsonic

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"strings"

	"soncore/internal/config"
)

// Subsonic error codes (subset we actually emit).
const (
	ErrGeneric               = 0
	ErrMissingParameter      = 10
	ErrIncompatibleClient    = 20
	ErrIncompatibleServer    = 30
	ErrWrongCredentials      = 40
	ErrTokenAuthNotSupported = 41
	ErrNotAuthorized         = 50
	ErrNotFound              = 70
)

// NewEnvelope returns an OK envelope pre-filled with server identity.
func NewEnvelope() *Envelope {
	return &Envelope{
		Status:        "ok",
		Version:       config.APIVersion,
		Type:          config.ServerType,
		ServerVersion: config.Version,
		OpenSubsonic:  true,
	}
}

// Fail builds an error envelope.
func Fail(code int, message string) *Envelope {
	env := NewEnvelope()
	env.Status = "failed"
	env.Error = &Error{Code: code, Message: message}
	return env
}

// Write serializes the envelope as JSON or XML depending on `f` (with the
// configured default when absent). Subsonic always uses HTTP 200.
func Write(w http.ResponseWriter, r *http.Request, env *Envelope, defaultFormat string) {
	format := strings.ToLower(r.URL.Query().Get("f"))
	if format == "" {
		format = defaultFormat
	}

	if format == "json" {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]*Envelope{"subsonic-response": env})
		return
	}

	env.Xmlns = "http://subsonic.org/restapi"
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	_ = enc.Encode(env)
}

// WriteError is a convenience for handlers.
func WriteError(w http.ResponseWriter, r *http.Request, code int, message, defaultFormat string) {
	Write(w, r, Fail(code, message), defaultFormat)
}
