package http

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSendContentTypeMatchesUpstream(t *testing.T) {
	v := loadExpressVectors(t)
	for ext, want := range v.ContentTypes {
		if got := sendContentType("file." + ext); got != want {
			t.Errorf("%s: %q, want %q", ext, got, want)
		}
	}
	if got := sendContentType("file.unknownext"); got != "application/octet-stream" {
		t.Errorf("unknown: %q", got)
	}
}

func TestStaticLikeServeStatic(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "a.png"), []byte("png"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".env"), []byte("secret"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "sub", "index.html"), []byte("<p>"), 0o644)
	app := NewApp()
	app.Use("/static", Static("/static", dir))
	cases := []struct {
		method, url string
		status      int
		header      string
		value       string
	}{
		{"GET", "/static/a.png", 200, "Content-Type", "image/png"},
		{"HEAD", "/static/a.png", 200, "Cache-Control", "public, max-age=0"},
		{"POST", "/static/a.png", 404, "", ""},
		{"GET", "/static/.env", 404, "", ""},
		{"GET", "/static/missing.png", 404, "", ""},
		{"GET", "/static/sub", 301, "Location", "/static/sub/"},
		{"GET", "/static/sub?x=1", 301, "Location", "/static/sub/?x=1"},
		{"GET", "/static/sub/", 200, "Content-Type", "text/html; charset=utf-8"},
		{"GET", "/static", 301, "Location", "/static/"},
		{"GET", "/static/", 404, "", ""},
		{"GET", "/static/%FF", 404, "", ""},
		{"GET", "/static/a.png/", 404, "", ""},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(c.method, c.url, nil))
		if w.Code != c.status {
			t.Errorf("%s %s: status %d, want %d", c.method, c.url, w.Code, c.status)
		}
		if c.header != "" && w.Header().Get(c.header) != c.value {
			t.Errorf("%s %s: %s %q, want %q", c.method, c.url, c.header, w.Header().Get(c.header), c.value)
		}
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/static/a.png", nil))
	etag := w.Header().Get("ETag")
	req := httptest.NewRequest("GET", "/static/a.png", nil)
	req.Header.Set("If-None-Match", etag)
	w = httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if w.Code != 304 {
		t.Errorf("conditional GET: %d", w.Code)
	}
}
