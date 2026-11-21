package middlewares

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
)

// The vectors come from body-parser 2 as bodyparser.ts uses it
// (scripts/extract-express-vectors.mjs).
func TestBodyParserMatchesUpstream(t *testing.T) {
	raw, err := os.ReadFile("../testdata/express-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Bodies []struct {
			Name     string  `json:"name"`
			Type     *string `json:"type"`
			Encoding *string `json:"encoding"`
			Payload  *string `json:"payload"`
			Status   int     `json:"status"`
			Response string  `json:"response"`
		} `json:"bodies"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	app := medusahttp.NewApp()
	for _, kind := range []string{"json", "text", "urlencoded"} {
		app.Use("/", BodyParser(kind, nil))
	}
	app.Handle("ALL", "/echo", func(req *medusahttp.MedusaRequest, res *medusahttp.MedusaResponse, _ medusahttp.NextFunction) error {
		typ := "object"
		if _, ok := req.Body.(string); ok {
			typ = "string"
		}
		out := dal.NewRecord()
		out.Set("body", req.Body)
		out.Set("type", typ)
		return res.JSON(out)
	})
	app.UseError(func(err error, _ *medusahttp.MedusaRequest, res *medusahttp.MedusaResponse, _ medusahttp.NextFunction) {
		he := err.(*HttpError)
		_ = res.Status(he.StatusCode).JSON(map[string]any{"message": he.Message})
	})
	for _, c := range v.Bodies {
		method := "GET"
		var body []byte
		if c.Payload != nil {
			method = "POST"
			body, _ = base64.StdEncoding.DecodeString(*c.Payload)
		}
		req := httptest.NewRequest(method, "/echo", bytes.NewReader(body))
		if c.Type != nil {
			req.Header.Set("Content-Type", *c.Type)
		}
		if c.Encoding != nil {
			req.Header.Set("Content-Encoding", *c.Encoding)
		}
		if c.Payload != nil {
			req.Header.Set("Content-Length", strconv.Itoa(len(body)))
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
		if w.Code != c.Status {
			t.Errorf("%s: status %d, want %d (%s)", c.Name, w.Code, c.Status, w.Body.String())
			continue
		}
		if got := w.Body.String(); got != c.Response {
			t.Errorf("%s: body\n got %.300s\nwant %.300s", c.Name, got, c.Response)
		}
	}
}
