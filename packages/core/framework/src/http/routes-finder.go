package http

import (
	"regexp"
	"sync"
)

// FindableRoute is what RoutesFinder searches.
type FindableRoute interface {
	findMatcher() (matcher string, re *regexp.Regexp)
	// findMethods returns the methods the entry applies to.
	findMethods() []string
}

type finderEntry struct {
	route FindableRoute
	re    interface{ MatchString(string) bool }
}

// RoutesFinder mirrors RoutesFinder: the first added entry whose methods
// include the method and whose matcher (path-to-regexp 9) matches the path.
type RoutesFinder[T FindableRoute] struct {
	mu      sync.Mutex
	routes  []finderEntry
	matches map[string]*T
}

// NewRoutesFinder creates a finder over routes.
func NewRoutesFinder[T FindableRoute](routes []T) *RoutesFinder[T] {
	f := &RoutesFinder[T]{matches: map[string]*T{}}
	for _, r := range routes {
		f.Add(r)
	}
	return f
}

// Add mirrors RoutesFinder.add: a regexp matcher is used as is, a string
// matcher goes through toExpressPath and path-to-regexp 9 (default options:
// end, trailing, case insensitive). An invalid matcher panics with the
// *PathError path-to-regexp throws.
func (f *RoutesFinder[T]) Add(route T) {
	matcher, re := route.findMatcher()
	var t interface{ MatchString(string) bool }
	if re != nil {
		t = re
	} else {
		source, _, err := pathToRegexpV9(ToExpressPath(matcher), p2rOptions{End: true, Trailing: true})
		if err != nil {
			panic(err)
		}
		js, err := compileJSRegExp(source, true)
		if err != nil {
			panic(err)
		}
		t = jsTester{js}
	}
	f.mu.Lock()
	f.routes = append(f.routes, finderEntry{route: route, re: t})
	f.matches = map[string]*T{}
	f.mu.Unlock()
}

type jsTester struct{ re *jsRegExp }

func (t jsTester) MatchString(s string) bool { return t.re.test(s) }

// Find mirrors RoutesFinder.find.
func (f *RoutesFinder[T]) Find(url, method string) (T, bool) {
	var zero T
	key := method + ":" + url
	f.mu.Lock()
	defer f.mu.Unlock()
	if m, ok := f.matches[key]; ok {
		if m == nil {
			return zero, false
		}
		return *m, true
	}
	for _, e := range f.routes {
		methods := e.route.findMethods()
		has := false
		for _, m := range methods {
			if m == method {
				has = true
				break
			}
		}
		if has && e.re.MatchString(url) {
			r := e.route.(T)
			f.matches[key] = &r
			return r, true
		}
	}
	f.matches[key] = nil
	return zero, false
}
