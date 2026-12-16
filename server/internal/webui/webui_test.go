package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

var files = fstest.MapFS{
	"index.html":                     {Data: []byte("<html>shell</html>")},
	"service-worker.js":              {Data: []byte("sw")},
	"manifest.webmanifest":           {Data: []byte("{}")},
	"_app/immutable/entry/app.js":    {Data: []byte("app")},
	"icons/icon-192.png":             {Data: []byte("png")},
}

func get(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestHandler(t *testing.T) {
	h := Handler(files)
	tests := []struct {
		target, wantBody, wantCache string
		wantStatus                  int
	}{
		{"/", "shell", "no-cache", 200},
		{"/calendar", "shell", "no-cache", 200},
		{"/lists/42/items", "shell", "no-cache", 200},
		{"/_app/immutable/entry/app.js", "app", "public, max-age=31536000, immutable", 200},
		{"/service-worker.js", "sw", "no-cache", 200},
		{"/icons/icon-192.png", "png", "public, max-age=86400", 200},
		{"/_app/immutable/entry/missing.js", "", "", 404},
		{"/missing.png", "", "", 404},
	}
	for _, tc := range tests {
		t.Run(tc.target, func(t *testing.T) {
			rec := get(t, h, http.MethodGet, tc.target)
			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if tc.wantStatus != 200 {
				return
			}
			if !strings.Contains(rec.Body.String(), tc.wantBody) {
				t.Errorf("body = %q, want %q", rec.Body.String(), tc.wantBody)
			}
			if got := rec.Header().Get("Cache-Control"); got != tc.wantCache {
				t.Errorf("Cache-Control = %q, want %q", got, tc.wantCache)
			}
		})
	}
}

func TestManifestContentType(t *testing.T) {
	rec := get(t, Handler(files), http.MethodGet, "/manifest.webmanifest")
	if ct := rec.Header().Get("Content-Type"); ct != "application/manifest+json" {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestRejectsWrites(t *testing.T) {
	if rec := get(t, Handler(files), http.MethodPost, "/"); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestNotBuilt(t *testing.T) {
	if rec := get(t, Handler(fstest.MapFS{}), http.MethodGet, "/"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
}
