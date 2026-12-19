package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// validationErrors are request validation errors, returned with status 422
// as {"detail": "name: message; other: message"}.
type validationErrors []string

func (v validationErrors) Error() string { return strings.Join(v, "; ") }

// params reads and validates request parameters, collecting the errors.
type params struct {
	errs validationErrors
}

// add adds an error about the named field, or about the request if the name is empty.
func (p *params) add(name, msg string) {
	if name != "" {
		msg = name + ": " + msg
	}
	p.errs = append(p.errs, msg)
}

// err gets the validation errors, or nil if there were none.
func (p *params) err() error {
	if len(p.errs) == 0 {
		return nil
	}
	return p.errs
}

// value is a JSON value, or a form or query parameter, which is a string.
type value struct {
	raw    json.RawMessage
	str    string
	isForm bool
}

func (v value) isNull() bool {
	return !v.isForm && string(v.raw) == "null"
}

func (p *params) parseString(name string, v value) (string, bool) {
	if v.isForm {
		return v.str, true
	}
	var s string
	if err := json.Unmarshal(v.raw, &s); err != nil {
		p.add(name, "must be a string")
		return "", false
	}
	return s, true
}

func (p *params) checkLength(name string, s string, minLen, maxLen int) bool {
	n := utf8.RuneCountInString(s)
	if minLen > 0 && n < minLen {
		p.add(name, fmt.Sprintf("must be at least %d %s long", minLen, plural(minLen, "character")))
		return false
	}
	if maxLen > 0 && n > maxLen {
		p.add(name, fmt.Sprintf("must be at most %d %s long", maxLen, plural(maxLen, "character")))
		return false
	}
	return true
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func (p *params) parseInt(name string, v value) (int64, bool) {
	s := v.str
	if !v.isForm {
		// Only a JSON number, not a string, even one like "5"
		var x any
		dec := json.NewDecoder(bytes.NewReader(v.raw))
		dec.UseNumber()
		_ = dec.Decode(&x) // Already checked to be valid JSON
		n, ok := x.(json.Number)
		if !ok {
			p.add(name, "must be an integer")
			return 0, false
		}
		s = n.String()
	}
	i, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		p.add(name, "must be an integer")
		return 0, false
	}
	return i, true
}

func (p *params) parseBool(name string, v value) (bool, bool) {
	if v.isForm {
		b, err := strconv.ParseBool(v.str)
		if err != nil {
			p.add(name, "must be true or false")
			return false, false
		}
		return b, true
	}
	var b bool
	if err := json.Unmarshal(v.raw, &b); err != nil {
		p.add(name, "must be true or false")
		return false, false
	}
	return b, true
}

// fields are the fields of a JSON object or form in the request body,
// or the query parameters.
type fields struct {
	p      *params
	values map[string]value
	// Set when the body couldn't be read, so the fields aren't checked
	invalid bool
}

func (f *fields) get(name string, required bool) (value, bool) {
	if f.invalid {
		return value{}, false
	}
	v, ok := f.values[name]
	if !ok {
		if required {
			f.p.add(name, "is required")
		}
		return value{}, false
	}
	return v, true
}

// String gets a required string field.
func (f *fields) String(name string, minLen, maxLen int) string {
	v, ok := f.get(name, true)
	if !ok {
		return ""
	}
	s, ok := f.p.parseString(name, v)
	if ok {
		f.p.checkLength(name, s, minLen, maxLen)
	}
	return s
}

// OptString gets an optional string field, which may be null.
func (f *fields) OptString(name string, minLen, maxLen int) *string {
	v, ok := f.get(name, false)
	if !ok || v.isNull() {
		return nil
	}
	s, ok := f.p.parseString(name, v)
	if !ok || !f.p.checkLength(name, s, minLen, maxLen) {
		return nil
	}
	return &s
}

// Int gets a required integer field.
func (f *fields) Int(name string) int64 {
	v, ok := f.get(name, true)
	if !ok {
		return 0
	}
	i, _ := f.p.parseInt(name, v)
	return i
}

// OptInt gets an optional integer field, which may be null.
func (f *fields) OptInt(name string) *int64 {
	v, ok := f.get(name, false)
	if !ok || v.isNull() || (v.isForm && v.str == "") {
		return nil
	}
	i, ok := f.p.parseInt(name, v)
	if !ok {
		return nil
	}
	return &i
}

// Bool gets a required boolean field.
func (f *fields) Bool(name string) bool {
	v, ok := f.get(name, true)
	if !ok {
		return false
	}
	b, _ := f.p.parseBool(name, v)
	return b
}

// OptBool gets an optional boolean field, which may be null.
func (f *fields) OptBool(name string) *bool {
	v, ok := f.get(name, false)
	if !ok || v.isNull() {
		return nil
	}
	b, ok := f.p.parseBool(name, v)
	if !ok {
		return nil
	}
	return &b
}

// Literal gets a field that must be one of the choices.
func (f *fields) Literal(name string, required bool, choices ...string) (string, bool) {
	v, ok := f.get(name, required)
	if !ok || v.isNull() {
		return "", false
	}
	s, ok := f.p.parseString(name, v)
	if ok {
		if slices.Contains(choices, s) {
			return s, true
		}
	}
	f.p.add(name, "must be "+joinChoices(choices))
	return "", false
}

// joinChoices joins choices like "a, b or c".
func joinChoices(choices []string) string {
	if len(choices) == 1 {
		return choices[0]
	}
	return strings.Join(choices[:len(choices)-1], ", ") + " or " + choices[len(choices)-1]
}

// readJSON reads a JSON object from the request body, which must be sent
// with the JSON media type. Other sites' forms can't send that, and their
// scripts can only with permission from a CORS preflight request, so requests
// that don't need the CSRF token, like logging in, can't be forged.
func readJSON(r *http.Request, p *params) *fields {
	return readJSONLimit(r, p, maxJSONBody)
}

const (
	// The largest JSON body most requests can have
	maxJSONBody = 64 << 10
	// The largest JSON body of requests with a document's Markdown
	maxDocJSONBody = 32 << 20
)

// readJSONLimit reads a JSON object of at most maxSize bytes from the request body.
func readJSONLimit(r *http.Request, p *params, maxSize int64) *fields {
	f := &fields{p: p, values: map[string]value{}, invalid: true}
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		p.add("", "the request body must be JSON, sent with Content-Type: application/json")
		return f
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, maxSize+1))
	if err != nil {
		return f.bodyError()
	}
	if int64(len(data)) > maxSize {
		p.add("", fmt.Sprintf("the request body must be at most %d KB", maxSize>>10))
		return f
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return f.bodyError()
	}
	for k, v := range raw {
		f.values[k] = value{raw: v}
	}
	f.invalid = false
	return f
}

func (f *fields) bodyError() *fields {
	f.p.add("", "the request body must be a JSON object")
	return f
}

// queryFields gets the query parameters.
func queryFields(r *http.Request, p *params) *fields {
	f := &fields{p: p, values: map[string]value{}}
	for k, vs := range r.URL.Query() {
		if len(vs) > 0 {
			f.values[k] = value{str: vs[len(vs)-1], isForm: true}
		}
	}
	return f
}

// pathInt gets an integer path parameter.
func pathInt(r *http.Request, name string) (int64, error) {
	i, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, validationErrors{name + ": must be an integer"}
	}
	return i, nil
}
