package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/merlinz01/gnotus/internal/config"
)

// validationErrors are request validation errors, returned with status 422
// in the format of FastAPI and Pydantic, which the Python version of Gnotus used:
// {"detail": [{"type": ..., "loc": [...], "msg": ..., "input": ...}]}.
type validationErrors []map[string]any

func (v validationErrors) Error() string {
	var msgs []string
	for _, e := range v {
		msgs = append(msgs, fmt.Sprint(e["msg"]))
	}
	return strings.Join(msgs, "; ")
}

// params reads and validates request parameters, collecting the errors.
type params struct {
	errs validationErrors
}

func (p *params) add(typ string, loc []any, msg string, input any, ctx map[string]any) {
	e := map[string]any{"type": typ, "loc": loc, "msg": msg, "input": input}
	if ctx != nil {
		e["ctx"] = ctx
	}
	p.errs = append(p.errs, e)
}

// err gets the validation errors, or nil if there were none.
func (p *params) err() error {
	if len(p.errs) == 0 {
		return nil
	}
	return p.errs
}

// value is a JSON value or a form or query parameter, which is a string.
type value struct {
	raw    json.RawMessage
	str    string
	isForm bool
}

func (v value) input() any {
	if v.isForm {
		return v.str
	}
	var x any
	_ = json.Unmarshal(v.raw, &x) // Already checked to be valid JSON
	return x
}

func (v value) isNull() bool {
	return !v.isForm && string(v.raw) == "null"
}

func (p *params) parseString(loc []any, v value) (string, bool) {
	if v.isForm {
		return v.str, true
	}
	var s string
	if err := json.Unmarshal(v.raw, &s); err != nil {
		p.add("string_type", loc, "Input should be a valid string", v.input(), nil)
		return "", false
	}
	return s, true
}

func (p *params) checkLength(loc []any, s string, minLen, maxLen int) bool {
	n := utf8.RuneCountInString(s)
	if minLen > 0 && n < minLen {
		p.add("string_too_short", loc, fmt.Sprintf("String should have at least %d %s",
			minLen, plural(minLen, "character")), s, map[string]any{"min_length": minLen})
		return false
	}
	if maxLen > 0 && n > maxLen {
		p.add("string_too_long", loc, fmt.Sprintf("String should have at most %d %s",
			maxLen, plural(maxLen, "character")), s, map[string]any{"max_length": maxLen})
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

func (p *params) parseInt(loc []any, v value) (int64, bool) {
	var s string
	if v.isForm {
		s = v.str
	} else {
		var x any
		dec := json.NewDecoder(bytes.NewReader(v.raw))
		dec.UseNumber()
		if dec.Decode(&x) != nil {
			x = nil
		}
		switch n := x.(type) {
		case json.Number:
			if i, err := n.Int64(); err == nil {
				return i, true
			}
			if f, err := n.Float64(); err == nil && f == math.Trunc(f) && math.Abs(f) < 1<<53 {
				return int64(f), true
			}
			p.add("int_from_float", loc,
				"Input should be a valid integer, got a number with a fractional part", v.input(), nil)
			return 0, false
		case string:
			s = n
		default:
			p.add("int_type", loc, "Input should be a valid integer", v.input(), nil)
			return 0, false
		}
	}
	i, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		p.add("int_parsing", loc,
			"Input should be a valid integer, unable to parse string as an integer", v.input(), nil)
		return 0, false
	}
	return i, true
}

func (p *params) parseBool(loc []any, v value) (bool, bool) {
	var s string
	if v.isForm {
		s = v.str
	} else {
		var x any
		if json.Unmarshal(v.raw, &x) != nil {
			x = nil
		}
		switch b := x.(type) {
		case bool:
			return b, true
		case float64:
			if b == 0 || b == 1 {
				return b == 1, true
			}
			p.add("bool_parsing", loc, "Input should be a valid boolean, unable to interpret input", v.input(), nil)
			return false, false
		case string:
			s = b
		default:
			p.add("bool_type", loc, "Input should be a valid boolean", v.input(), nil)
			return false, false
		}
	}
	b, err := config.ParseBool(s)
	if err != nil {
		p.add("bool_parsing", loc, "Input should be a valid boolean, unable to interpret input", v.input(), nil)
		return false, false
	}
	return b, true
}

// fields are the fields of a JSON object or form in the request body,
// or the query parameters.
type fields struct {
	p      *params
	where  string // "body" or "query"
	values map[string]value
	// Set when the body couldn't be read, so the fields aren't checked
	invalid bool
}

func (f *fields) loc(name string) []any { return []any{f.where, name} }

func (f *fields) get(name string, required bool) (value, bool) {
	if f.invalid {
		return value{}, false
	}
	v, ok := f.values[name]
	if !ok {
		if required {
			f.p.add("missing", f.loc(name), "Field required", f.missingInput(), nil)
		}
		return value{}, false
	}
	return v, true
}

func (f *fields) missingInput() any {
	if f.where == "query" {
		return nil
	}
	input := map[string]any{}
	for k, v := range f.values {
		input[k] = v.input()
	}
	return input
}

// String gets a required string field.
func (f *fields) String(name string, minLen, maxLen int) string {
	v, ok := f.get(name, true)
	if !ok {
		return ""
	}
	s, ok := f.p.parseString(f.loc(name), v)
	if ok {
		f.p.checkLength(f.loc(name), s, minLen, maxLen)
	}
	return s
}

// OptString gets an optional string field, which may be null.
func (f *fields) OptString(name string, minLen, maxLen int) *string {
	v, ok := f.get(name, false)
	if !ok || v.isNull() {
		return nil
	}
	s, ok := f.p.parseString(f.loc(name), v)
	if !ok || !f.p.checkLength(f.loc(name), s, minLen, maxLen) {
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
	i, _ := f.p.parseInt(f.loc(name), v)
	return i
}

// OptInt gets an optional integer field, which may be null.
func (f *fields) OptInt(name string) *int64 {
	v, ok := f.get(name, false)
	if !ok || v.isNull() || (v.isForm && v.str == "") {
		return nil
	}
	i, ok := f.p.parseInt(f.loc(name), v)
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
	b, _ := f.p.parseBool(f.loc(name), v)
	return b
}

// OptBool gets an optional boolean field, which may be null.
func (f *fields) OptBool(name string) *bool {
	v, ok := f.get(name, false)
	if !ok || v.isNull() {
		return nil
	}
	b, ok := f.p.parseBool(f.loc(name), v)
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
	s, ok := f.p.parseString(f.loc(name), v)
	if ok {
		if slices.Contains(choices, s) {
			return s, true
		}
	}
	quoted := make([]string, len(choices))
	for i, c := range choices {
		quoted[i] = "'" + c + "'"
	}
	f.p.add("literal_error", f.loc(name), "Input should be "+joinChoices(quoted), v.input(),
		map[string]any{"expected": joinChoices(quoted)})
	return "", false
}

// joinChoices joins choices like "a, b or c".
func joinChoices(choices []string) string {
	if len(choices) == 1 {
		return choices[0]
	}
	return strings.Join(choices[:len(choices)-1], ", ") + " or " + choices[len(choices)-1]
}

// readJSON reads a JSON object from the request body.
func readJSON(r *http.Request, p *params) *fields {
	f := &fields{p: p, where: "body", values: map[string]value{}, invalid: true}
	data, err := io.ReadAll(io.LimitReader(r.Body, 32<<20))
	if err != nil {
		p.add("json_invalid", []any{"body", 0}, "JSON decode error", map[string]any{}, nil)
		return f
	}
	if len(bytes.TrimSpace(data)) == 0 {
		p.add("missing", []any{"body"}, "Field required", nil, nil)
		return f
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		var x any
		if json.Unmarshal(data, &x) == nil {
			p.add("model_attributes_type", []any{"body"},
				"Input should be a valid dictionary or object to extract fields from", x, nil)
		} else {
			p.add("json_invalid", []any{"body", 0}, "JSON decode error", map[string]any{},
				map[string]any{"error": err.Error()})
		}
		return f
	}
	for k, v := range raw {
		f.values[k] = value{raw: v}
	}
	f.invalid = false
	return f
}

// queryFields gets the query parameters.
func queryFields(r *http.Request, p *params) *fields {
	f := &fields{p: p, where: "query", values: map[string]value{}}
	for k, vs := range r.URL.Query() {
		if len(vs) > 0 {
			f.values[k] = value{str: vs[len(vs)-1], isForm: true}
		}
	}
	return f
}

// pathInt gets an integer path parameter.
func pathInt(r *http.Request, name string) (int64, error) {
	s := r.PathValue(name)
	i, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, validationErrors{{
			"type": "int_parsing", "loc": []any{"path", name},
			"msg": "Input should be a valid integer, unable to parse string as an integer", "input": s,
		}}
	}
	return i, nil
}
