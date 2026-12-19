package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"
)

// httpError is an error with an HTTP status, returned to the client as
// JSON like {"detail": "..."}.
type httpError struct {
	status int
	detail any
}

func (e *httpError) Error() string { return fmt.Sprint(e.detail) }

func errorf(status int, format string, args ...any) error {
	return &httpError{status, fmt.Sprintf(format, args...)}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		slog.Error("Encoding JSON response failed", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()-1))
	w.WriteHeader(status)
	w.Write(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

func writeError(w http.ResponseWriter, status int, detail any) {
	writeJSON(w, status, map[string]any{"detail": detail})
}

// apiHandler is an API endpoint, which responds with JSON or an error.
type apiHandler func(w http.ResponseWriter, r *http.Request) error

// api adapts an API endpoint to an http.HandlerFunc, responding to errors.
func api(h apiHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			respondError(w, r, err)
		}
	}
}

func respondError(w http.ResponseWriter, r *http.Request, err error) {
	if he, ok := errors.AsType[*httpError](err); ok {
		writeError(w, he.status, he.detail)
		return
	}
	if ve, ok := errors.AsType[validationErrors](err); ok {
		writeError(w, http.StatusUnprocessableEntity, ve.Error())
		return
	}
	slog.Error("Request failed", "method", r.Method, "path", logURI(r.URL), "error", err)
	http.Error(w, "Internal Server Error", http.StatusInternalServerError)
}

// jsonTime formats times in UTC with microseconds, like "2025-06-14T22:50:45.397159Z",
// without the fraction if it's zero.
type jsonTime time.Time

func (t jsonTime) MarshalJSON() ([]byte, error) {
	return []byte(`"` + formatJSONTime(time.Time(t)) + `"`), nil
}

func formatJSONTime(t time.Time) string {
	t = t.UTC()
	s := t.Format("2006-01-02T15:04:05")
	if us := t.Nanosecond() / 1000; us != 0 {
		s += fmt.Sprintf(".%06d", us)
	}
	return s + "Z"
}

// isoformat formats times like Python's datetime.isoformat():
// "2025-06-14T22:50:45.397159+00:00", without the fraction if it's zero.
func isoformat(t time.Time) string {
	return formatJSONTime(t)[:len(formatJSONTime(t))-1] + "+00:00"
}

func optionalTime(t *time.Time) *jsonTime {
	if t == nil {
		return nil
	}
	jt := jsonTime(*t)
	return &jt
}

// redirect redirects to the URL without a body, like Starlette.
func redirect(w http.ResponseWriter, url string, status int) {
	w.Header().Set("Location", url)
	w.WriteHeader(status)
}
