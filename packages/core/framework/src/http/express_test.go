package http

import (
	"net/http/httptest"
	"regexp"
	"testing"
)

type statusError struct {
	msg    string
	status int
}

func (e *statusError) Error() string   { return e.msg }
func (e *statusError) HTTPStatus() int { return e.status }

// expressTestApp builds the app of scripts/extract-express-vectors.mjs: a
// router mounted on the app, the error handler after it on the app.
func expressTestApp() *App {
	app := NewApp()
	app.Use("/", func(_ *MedusaRequest, res *MedusaResponse, next NextFunction) error {
		res.SetHeader("X-Before", "1")
		next(nil)
		return nil
	})
	router := NewRouter()
	app.UseRouter(router)
	app.UseError(func(err error, _ *MedusaRequest, res *MedusaResponse, _ NextFunction) {
		status := 500
		if se, ok := err.(interface{ HTTPStatus() int }); ok && se.HTTPStatus() != 0 {
			status = se.HTTPStatus()
		}
		_ = res.Status(status).JSON(map[string]any{"message": err.Error()})
	})
	router.Use("/store", func(req *MedusaRequest, _ *MedusaResponse, next NextFunction) error {
		if req.URL.Query().Get("fail") != "" {
			next(&statusError{msg: "middleware failed"})
			return nil
		}
		next(nil)
		return nil
	})
	params := func(req *MedusaRequest) map[string]any {
		out := map[string]any{}
		for k, v := range req.Params {
			out[k] = v
		}
		for k, v := range req.WildcardParams {
			out[k] = v
		}
		return out
	}
	router.Handle("GET", "/store/products/:id", func(req *MedusaRequest, res *MedusaResponse, _ NextFunction) error {
		return res.JSON(map[string]any{"params": params(req)})
	})
	router.Handle("POST", "/store/products/:id", func(req *MedusaRequest, res *MedusaResponse, _ NextFunction) error {
		return res.JSON(map[string]any{"created": req.Params["id"]})
	})
	router.Handle("DELETE", "/store/products/:id", func(_ *MedusaRequest, res *MedusaResponse, _ NextFunction) error {
		res.Status(204).End()
		return nil
	})
	router.Handle("GET", "/files/{*splat}", func(req *MedusaRequest, res *MedusaResponse, _ NextFunction) error {
		return res.JSON(map[string]any{"params": params(req)})
	})
	router.UseRegexp(regexp.MustCompile(`^/re/(a|b)`), func(req *MedusaRequest, res *MedusaResponse, next NextFunction) error {
		res.SetHeader("X-Re", req.Params["0"])
		next(nil)
		return nil
	})
	ok := func(_ *MedusaRequest, res *MedusaResponse, _ NextFunction) error {
		return res.JSON(map[string]any{"ok": true})
	}
	router.Handle("GET", "/re/a/x", ok)
	router.Handle("GET", "/re/ab", ok)
	router.Handle("ALL", "/all", func(req *MedusaRequest, res *MedusaResponse, _ NextFunction) error {
		res.Send(req.Method)
		return nil
	})
	router.Handle("GET", "/throws/:id", func(*MedusaRequest, *MedusaResponse, NextFunction) error {
		return &statusError{msg: "teapot", status: 418}
	})
	app.Handle("GET", "/health", func(_ *MedusaRequest, res *MedusaResponse, _ NextFunction) error {
		res.Send("OK")
		return nil
	})
	return app
}

func TestExpressAppMatchesUpstream(t *testing.T) {
	v := loadExpressVectors(t)
	app := expressTestApp()
	for _, c := range v.App {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(c.Method, c.URL, nil))
		name := c.Method + " " + c.URL
		if w.Code != c.Status {
			t.Errorf("%s: status %d, want %d", name, w.Code, c.Status)
		}
		body := w.Body.String()
		if c.Method == "HEAD" {
			body = ""
		}
		if body != c.Body {
			t.Errorf("%s: body %q, want %q", name, body, c.Body)
		}
		for _, h := range []string{"allow", "content-type", "content-length", "x-content-type-options", "content-security-policy", "x-re", "x-before", "etag", "x-powered-by"} {
			if got, want := w.Header().Get(h), c.Headers[h]; got != want {
				t.Errorf("%s: %s %q, want %q", name, h, got, want)
			}
		}
	}
}
