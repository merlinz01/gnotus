package server

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// matcher matches a request path, returning its parameters.
type matcher func(path string) (map[string]string, bool)

type route struct {
	methods []string
	match   matcher
	handler http.HandlerFunc
}

// router routes requests like Starlette, which the Python version of Gnotus
// used: the first route matching the path and method handles a request;
// a path matched only by routes for other methods gets 405 Method Not Allowed;
// and an unmatched path that would match with a trailing slash added or
// removed is redirected.
type router struct {
	routes   []route
	notFound http.HandlerFunc
}

var segmentParam = regexp.MustCompile(`^\{(\w+)(?::(int))?\}$`)

// pattern matches paths like "/api/docs/{id}" or "/_edit/{id:int}".
// Parameters match a single path segment; with :int, only digits.
func pattern(p string) matcher {
	segments := strings.Split(p, "/")
	return func(path string) (map[string]string, bool) {
		parts := strings.Split(path, "/")
		if len(parts) != len(segments) {
			return nil, false
		}
		var params map[string]string
		for i, seg := range segments {
			m := segmentParam.FindStringSubmatch(seg)
			if m == nil {
				if parts[i] != seg {
					return nil, false
				}
				continue
			}
			if parts[i] == "" || (m[2] == "int" && strings.Trim(parts[i], "0123456789") != "") {
				return nil, false
			}
			if params == nil {
				params = map[string]string{}
			}
			params[m[1]] = parts[i]
		}
		return params, true
	}
}

func (rt *router) handle(methods []string, m matcher, h http.HandlerFunc) {
	rt.routes = append(rt.routes, route{methods, m, h})
}

func (rt *router) find(path, method string) (handler http.HandlerFunc, params map[string]string, allowed []string, partial bool) {
	for _, r := range rt.routes {
		p, ok := r.match(path)
		if !ok {
			continue
		}
		if slices.Contains(r.methods, method) {
			return r.handler, p, nil, false
		}
		if !partial {
			partial, allowed = true, r.methods
		}
	}
	return nil, nil, allowed, partial
}

func (rt *router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	handler, params, allowed, partial := rt.find(path, r.Method)
	if handler != nil {
		for k, v := range params {
			r.SetPathValue(k, v)
		}
		handler(w, r)
		return
	}
	if partial {
		w.Header().Set("Allow", strings.Join(allowed, ", "))
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	if path != "/" {
		other := path + "/"
		if before, ok := strings.CutSuffix(path, "/"); ok {
			other = before
		}
		if h, _, _, p := rt.find(other, r.Method); h != nil || p {
			u := *r.URL
			u.Path, u.RawPath = other, ""
			redirect(w, u.RequestURI(), http.StatusTemporaryRedirect)
			return
		}
	}
	rt.notFound(w, r)
}
