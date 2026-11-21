package http

import (
	"encoding/json"
	"os"
	"testing"
)

// The vectors come from qs (scripts/extract-express-vectors.mjs): the query
// string as loaders/api.ts parses it and a form body as body-parser 2 does.
func TestParseQSMatchesUpstream(t *testing.T) {
	raw, err := os.ReadFile("testdata/express-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		QS []struct {
			Input     string `json:"input"`
			Query     string `json:"query"`
			Body      string `json:"body"`
			BodyError string `json:"bodyError"`
		} `json:"qs"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	for _, c := range v.QS {
		got, _ := ParseQS(c.Input).MarshalJSON()
		if string(got) != c.Query {
			t.Errorf("query %q: got %s want %s", c.Input, got, c.Query)
		}
		body, err := ParseQSBodyWithCharset(c.Input, "utf-8")
		if c.BodyError != "" {
			if err == nil || err.Error() != c.BodyError {
				t.Errorf("body %q: error %v, want %q", c.Input, err, c.BodyError)
			}
			continue
		}
		if err != nil {
			t.Errorf("body %q: unexpected error %v", c.Input, err)
			continue
		}
		got, _ = body.MarshalJSON()
		if string(got) != c.Body {
			t.Errorf("body %q: got %s want %s", c.Input, got, c.Body)
		}
	}
}
