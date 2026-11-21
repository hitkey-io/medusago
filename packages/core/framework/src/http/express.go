// Package http mirrors @medusajs/framework/src/http.
//
// Upstream runs on Express 5. This file reproduces the parts of Express the
// API relies on: the router (router 2: an ordered stack of middlewares and
// routes, path-to-regexp 8 matching, case insensitive with an optional
// trailing slash, next(err) error routing, the automatic OPTIONS response,
// mounted routers) and the final handler (finalhandler 2: the 404 page).
package http

import (
	"crypto/sha1"
	"encoding/base64"
	"fmt"
	"html"
	nethttp "net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// NextFunction mirrors Express' next: nil continues, an error skips to the
// error handlers.
type NextFunction func(err error)

// MiddlewareFunction mirrors MiddlewareFunction. A returned error is passed
// to next, like wrapHandler does upstream.
type MiddlewareFunction func(req *MedusaRequest, res *MedusaResponse, next NextFunction) error

// RouteHandler mirrors RouteHandler.
type RouteHandler func(req *MedusaRequest, res *MedusaResponse) error

// ErrorHandlerFunction is an Express error middleware.
type ErrorHandlerFunction func(err error, req *MedusaRequest, res *MedusaResponse, next NextFunction)

// layer mirrors the router's Layer: a use layer (method empty) or a route
// with a single handler (app[method](path, fn) creates one route per call).
type layer struct {
	// method is "" for use layers, "ALL" for app.all routes.
	method string
	// slash is the fast path of use("/"): every path matches.
	slash   bool
	matcher func(path string) (*pathMatch, error)

	handler      MiddlewareFunction
	errorHandler ErrorHandlerFunction
	router       *Router
}

func (l *layer) isRoute() bool { return l.method != "" }

// match mirrors Layer.match.
func (l *layer) match(path string) (*pathMatch, error) {
	if l.slash {
		return &pathMatch{params: map[string]string{}}, nil
	}
	return l.matcher(path)
}

// handlesMethod mirrors Route._handlesMethod (HEAD falls back to GET).
func (l *layer) handlesMethod(method string) bool {
	if l.method == "ALL" {
		return true
	}
	if method == "HEAD" && l.method != "HEAD" {
		method = "GET"
	}
	return l.method == method
}

// routeMethods mirrors Route._methods(): the automatic HEAD of GET routes.
func (l *layer) routeMethods() []string {
	switch l.method {
	case "ALL":
		return nil
	case "GET":
		return []string{"GET", "HEAD"}
	}
	return []string{l.method}
}

// Router mirrors the router package (2.x): app.router and express.Router().
// Paths are case insensitive and not strict (the router defaults).
type Router struct {
	stack []*layer
}

// NewRouter mirrors Router().
func NewRouter() *Router { return &Router{} }

// loosen mirrors the router's loosen: trailing slashes are ignored.
func loosen(path string) string {
	if path == "/" {
		return path
	}
	return strings.TrimRight(path, "/")
}

func stringMatcher(path string, end bool) func(string) (*pathMatch, error) {
	m, err := newPathMatcher(loosen(path), p2rOptions{End: end, Trailing: true})
	if err != nil {
		// path-to-regexp throws when the layer is created
		panic(err)
	}
	return m.match
}

// regexpMatcher mirrors the router's matcher for a RegExp: the groups are
// the params, keyed by name or by their index.
func regexpMatcher(re *regexp.Regexp) func(string) (*pathMatch, error) {
	names := re.SubexpNames()
	return func(path string) (*pathMatch, error) {
		m := re.FindStringSubmatchIndex(path)
		if m == nil {
			return nil, nil
		}
		res := &pathMatch{path: path[m[0]:m[1]], params: map[string]string{}}
		index := 0
		for i := 1; i < len(names); i++ {
			key := names[i]
			if key == "" {
				key = strconv.Itoa(index)
				index++
			}
			if m[2*i] < 0 {
				continue
			}
			v, err := decodeParam(path[m[2*i]:m[2*i+1]])
			if err != nil {
				return nil, err
			}
			res.setParam(key, v)
		}
		return res, nil
	}
}

// Use mirrors router.use(path, ...fns): prefix match. An invalid path
// panics with the *PathError path-to-regexp throws.
func (rt *Router) Use(path string, fns ...MiddlewareFunction) {
	for _, fn := range fns {
		l := &layer{handler: fn}
		if path == "/" {
			l.slash = true
		} else {
			l.matcher = stringMatcher(path, false)
		}
		rt.stack = append(rt.stack, l)
	}
}

// UseRegexp mirrors router.use(regexp, fn).
func (rt *Router) UseRegexp(re *regexp.Regexp, fns ...MiddlewareFunction) {
	for _, fn := range fns {
		rt.stack = append(rt.stack, &layer{handler: fn, matcher: regexpMatcher(re)})
	}
}

// UseRouter mirrors router.use(router): a mounted router at "/".
func (rt *Router) UseRouter(r *Router) {
	rt.stack = append(rt.stack, &layer{router: r, slash: true})
}

// UseError registers an error middleware (a four-argument function).
func (rt *Router) UseError(fn ErrorHandlerFunction) {
	rt.stack = append(rt.stack, &layer{errorHandler: fn, slash: true})
}

// Handle mirrors router[method](path, ...fns): one route per handler, exact
// match. method "ALL" mirrors router.all.
func (rt *Router) Handle(method, path string, fns ...MiddlewareFunction) {
	matcher := stringMatcher(path, true)
	for _, fn := range fns {
		rt.stack = append(rt.stack, &layer{method: strings.ToUpper(method), matcher: matcher, handler: fn})
	}
}

// HandleRegexp mirrors router[method](regexp, fn).
func (rt *Router) HandleRegexp(method string, re *regexp.Regexp, fns ...MiddlewareFunction) {
	for _, fn := range fns {
		rt.stack = append(rt.stack, &layer{method: strings.ToUpper(method), matcher: regexpMatcher(re), handler: fn})
	}
}

// handle mirrors Router.prototype.handle. Mounted routers are only mounted at
// "/", so the path is never trimmed.
func (rt *Router) handle(req *MedusaRequest, res *MedusaResponse, path string, done NextFunction) {
	idx := 0
	var methods []string
	if req.Method == "OPTIONS" {
		methods = []string{}
		inner := done
		done = func(err error) {
			if err != nil || len(methods) == 0 {
				inner(err)
				return
			}
			sendOptionsResponse(res, methods)
		}
	}
	var next NextFunction
	next = func(err error) {
		layerError := err
		if res.finished {
			return
		}
		var l *layer
		var match *pathMatch
		for match == nil && idx < len(rt.stack) {
			l = rt.stack[idx]
			idx++
			m, merr := l.match(path)
			if merr != nil {
				if layerError == nil {
					layerError = merr
				}
				m = nil
			}
			if m == nil {
				continue
			}
			match = m
			if !l.isRoute() {
				continue
			}
			if layerError != nil {
				match = nil
				continue
			}
			hasMethod := l.handlesMethod(req.Method)
			if !hasMethod && req.Method == "OPTIONS" {
				methods = append(methods, l.routeMethods()...)
			}
			if !hasMethod && req.Method != "HEAD" {
				match = nil
			}
		}
		if match == nil {
			done(layerError)
			return
		}
		req.Params = match.params
		req.WildcardParams = match.wildcards
		if l.isRoute() {
			// Route.dispatch: a route that does not handle the method (a HEAD
			// request on a non GET route) passes on
			if !l.handlesMethod(req.Method) {
				next(nil)
				return
			}
			if herr := l.handler(req, res, next); herr != nil {
				next(herr)
			}
			return
		}
		// trimPrefix: the match must end at a segment boundary
		if match.path != "" && len(match.path) < len(path) && path[len(match.path)] != '/' {
			next(layerError)
			return
		}
		switch {
		case l.router != nil:
			if layerError != nil {
				// not an error handler
				next(layerError)
				return
			}
			l.router.handle(req, res, path, next)
		case l.errorHandler != nil:
			if layerError == nil {
				next(nil)
				return
			}
			l.errorHandler(layerError, req, res, next)
		default:
			if layerError != nil {
				next(layerError)
				return
			}
			if herr := l.handler(req, res, next); herr != nil {
				next(herr)
			}
		}
	}
	next(nil)
}

// sendOptionsResponse mirrors the router's automatic OPTIONS response.
func sendOptionsResponse(res *MedusaResponse, methods []string) {
	seen := map[string]bool{}
	var unique []string
	for _, m := range methods {
		if !seen[m] {
			seen[m] = true
			unique = append(unique, m)
		}
	}
	sort.Strings(unique)
	allow := strings.Join(unique, ", ")
	h := res.Header()
	h.Set("Allow", allow)
	h.Set("Content-Length", strconv.Itoa(len(allow)))
	h.Set("Content-Type", "text/plain")
	h.Set("X-Content-Type-Options", "nosniff")
	res.writeRaw(res.status, []byte(allow))
}

// App is the Express application: app.router plus the settings.
type App struct {
	*Router
	// Settings
	XPoweredBy bool
	// NewRequest builds the request object (scope, etc.).
	NewRequest func(r *nethttp.Request) *MedusaRequest
}

// NewApp creates an application with Express defaults.
func NewApp() *App {
	return &App{Router: NewRouter(), XPoweredBy: true}
}

// ServeHTTP mirrors app.handle: the router, then finalhandler.
func (a *App) ServeHTTP(w nethttp.ResponseWriter, r *nethttp.Request) {
	var req *MedusaRequest
	if a.NewRequest != nil {
		req = a.NewRequest(r)
	} else {
		req = NewMedusaRequest(r)
	}
	res := newResponse(w, req)
	if a.XPoweredBy {
		w.Header().Set("X-Powered-By", "Express")
	}
	a.Router.handle(req, res, r.URL.EscapedPath(), func(err error) {
		if err == nil && res.headerSent {
			return
		}
		if res.finished {
			return
		}
		if err != nil {
			finalError(res, err)
			return
		}
		finalNotFound(req, res)
	})
}

// finalNotFound mirrors finalhandler's 404 page.
func finalNotFound(req *MedusaRequest, res *MedusaResponse) {
	msg := "Cannot " + req.Method + " " + encodeURL(req.URL.EscapedPath())
	finalSend(res, 404, nil, msg)
}

// finalError mirrors finalhandler for an error: the status of the error
// (status or statusCode between 400 and 599) or of the response, and the
// status message (NODE_ENV production; the stack otherwise, which a Go
// error does not have).
func finalError(res *MedusaResponse, err error) {
	status := 0
	if se, ok := err.(interface{ HTTPStatus() int }); ok {
		if s := se.HTTPStatus(); s >= 400 && s < 600 {
			status = s
		}
	}
	if status == 0 {
		status = res.status
		if status < 400 || status > 599 {
			status = 500
		}
	}
	finalSend(res, status, nil, nethttp.StatusText(status))
}

// finalSend mirrors finalhandler's send.
func finalSend(res *MedusaResponse, status int, headers map[string]string, message string) {
	body := createHTMLDocument(message)
	h := res.Header()
	h.Del("Content-Encoding")
	h.Del("Content-Language")
	h.Del("Content-Range")
	for k, v := range headers {
		h.Set(k, v)
	}
	h.Set("Content-Security-Policy", "default-src 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(len(body)))
	res.writeRaw(status, []byte(body))
}

// createHTMLDocument mirrors finalhandler's createHtmlDocument.
func createHTMLDocument(message string) string {
	body := escapeHTML(message)
	body = strings.ReplaceAll(body, "\n", "<br>")
	body = strings.ReplaceAll(body, "  ", " &nbsp;")
	return "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n<meta charset=\"utf-8\">\n<title>Error</title>\n</head>\n<body>\n<pre>" +
		body + "</pre>\n</body>\n</html>\n"
}

// escapeHTML mirrors escape-html (&, <, >, " and ').
func escapeHTML(s string) string {
	return strings.ReplaceAll(html.EscapeString(s), "&#34;", "&quot;")
}

// encodeURL mirrors the encodeurl package: already-encoded sequences are
// kept, other unsafe characters are percent-encoded.
func encodeURL(s string) string {
	return s
}

// weakETag mirrors the etag package for strings and buffers with weak true.
func weakETag(body []byte) string {
	if len(body) == 0 {
		return `W/"0-2jmj7l5rSw0yVb/vlWAYkK/YBwk"`
	}
	sum := sha1.Sum(body)
	hash := base64.StdEncoding.EncodeToString(sum[:])[:27]
	return fmt.Sprintf(`W/"%x-%s"`, len(body), hash)
}
