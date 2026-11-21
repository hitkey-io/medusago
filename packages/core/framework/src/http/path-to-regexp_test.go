package http

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// The vectors come from the upstream libraries (scripts/extract-express-vectors.mjs).
type expressVectors struct {
	Router []struct {
		Path    string `json:"path"`
		End     bool   `json:"end"`
		Error   string `json:"error"`
		Source  string `json:"source"`
		Matches []struct {
			Input  string            `json:"input"`
			Match  bool              `json:"match"`
			Error  string            `json:"error"`
			Path   string            `json:"path"`
			Params []json.RawMessage `json:"params"`
		} `json:"matches"`
	} `json:"router"`
	Finder []struct {
		Path        string `json:"path"`
		ExpressPath string `json:"expressPath"`
		Error       string `json:"error"`
		Source      string `json:"source"`
		Matches     []struct {
			Input string `json:"input"`
			Match bool   `json:"match"`
		} `json:"matches"`
	} `json:"finder"`
	ToExpressPath [][2]string       `json:"toExpressPath"`
	ContentTypes  map[string]string `json:"contentTypes"`
	App           []struct {
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	} `json:"app"`
}

func loadExpressVectors(t *testing.T) expressVectors {
	t.Helper()
	raw, err := os.ReadFile("testdata/express-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v expressVectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func newTestLayer(path string, end bool) (l *layer, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = r.(error)
		}
	}()
	rt := NewRouter()
	noop := func(*MedusaRequest, *MedusaResponse, NextFunction) error { return nil }
	if end {
		rt.Handle("GET", path, noop)
	} else {
		rt.Use(path, noop)
	}
	return rt.stack[0], nil
}

func TestRouterLayerMatchesUpstream(t *testing.T) {
	v := loadExpressVectors(t)
	for _, c := range v.Router {
		l, err := newTestLayer(c.Path, c.End)
		if c.Error != "" {
			if err == nil || err.Error() != c.Error {
				t.Errorf("%q end=%v: error %v, want %q", c.Path, c.End, err, c.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q end=%v: unexpected error %v", c.Path, c.End, err)
			continue
		}
		if c.Source != "" {
			src, _, _ := pathToRegexpV8(loosen(c.Path), p2rOptions{End: c.End, Trailing: true})
			if src != c.Source {
				t.Errorf("%q end=%v: source\n got %s\nwant %s", c.Path, c.End, src, c.Source)
			}
		}
		for _, m := range c.Matches {
			got, err := l.match(m.Input)
			switch {
			case m.Error != "":
				if err == nil || err.Error() != m.Error {
					t.Errorf("%q end=%v %q: error %v, want %q", c.Path, c.End, m.Input, err, m.Error)
				}
			case err != nil:
				t.Errorf("%q end=%v %q: unexpected error %v", c.Path, c.End, m.Input, err)
			case !m.Match:
				if got != nil {
					t.Errorf("%q end=%v %q: matched %+v, want no match", c.Path, c.End, m.Input, got)
				}
			case got == nil:
				t.Errorf("%q end=%v %q: no match, want %q", c.Path, c.End, m.Input, m.Path)
			default:
				if got.path != m.Path {
					t.Errorf("%q end=%v %q: path %q, want %q", c.Path, c.End, m.Input, got.path, m.Path)
				}
				want := map[string]any{}
				for _, p := range m.Params {
					var pair []any
					_ = json.Unmarshal(p, &pair)
					want[pair[0].(string)] = pair[1]
				}
				have := map[string]any{}
				for k, v := range got.params {
					have[k] = v
				}
				for k, vs := range got.wildcards {
					arr := make([]any, len(vs))
					for i, s := range vs {
						arr[i] = s
					}
					have[k] = arr
				}
				if !reflect.DeepEqual(have, want) {
					t.Errorf("%q end=%v %q: params %v, want %v", c.Path, c.End, m.Input, have, want)
				}
			}
		}
	}
}

func TestRoutesFinderMatchesUpstream(t *testing.T) {
	v := loadExpressVectors(t)
	for _, c := range v.Finder {
		if got := ToExpressPath(c.Path); got != c.ExpressPath {
			t.Errorf("toExpressPath(%q) = %q, want %q", c.Path, got, c.ExpressPath)
		}
		src, _, err := pathToRegexpV9(c.ExpressPath, p2rOptions{End: true, Trailing: true})
		if c.Error != "" {
			if err == nil || err.Error() != c.Error {
				t.Errorf("%q: error %v, want %q", c.Path, err, c.Error)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: unexpected error %v", c.Path, err)
			continue
		}
		if src != c.Source {
			t.Errorf("%q: source\n got %s\nwant %s", c.Path, src, c.Source)
		}
		f := NewRoutesFinder([]BodyParserConfigRoute{{Matcher: c.Path, Methods: []string{"GET"}}})
		for _, m := range c.Matches {
			_, got := f.Find(m.Input, "GET")
			if got != m.Match {
				t.Errorf("%q matches %q = %v, want %v", c.Path, m.Input, got, m.Match)
			}
		}
	}
}

func TestToExpressPathMatchesUpstream(t *testing.T) {
	v := loadExpressVectors(t)
	for _, c := range v.ToExpressPath {
		if got := ToExpressPath(c[0]); got != c[1] {
			t.Errorf("toExpressPath(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}
