package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Zoyhar/FamilyHub/server/internal/auth"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

type denyAll struct{}

func (denyAll) Authenticate(*http.Request) (auth.Identity, error) {
	return auth.Identity{}, auth.ErrUnauthenticated
}

func newTestServer(t *testing.T, authn auth.Authenticator) *httptest.Server {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	srv := httptest.NewServer(New(Options{
		Version:       "test",
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store:         s,
		Authenticator: authn,
		WebUI:         fstest.MapFS{"index.html": {Data: []byte("<html>shell</html>")}},
	}))
	t.Cleanup(srv.Close)
	return srv
}

func do(t *testing.T, method, url, body string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestHealthNeedsNoAuth(t *testing.T) {
	srv := newTestServer(t, denyAll{})
	status, body := do(t, http.MethodGet, srv.URL+"/api/v1/healthz", "", nil)
	if status != http.StatusOK || body["status"] != "ok" || body["version"] != "test" {
		t.Fatalf("status %d body %v", status, body)
	}
}

func TestMeRequiresAuth(t *testing.T) {
	srv := newTestServer(t, denyAll{})
	status, body := do(t, http.MethodGet, srv.URL+"/api/v1/me", "", nil)
	if status != http.StatusUnauthorized || body["code"] != "unauthenticated" {
		t.Fatalf("status %d body %v", status, body)
	}
}

func TestMeLifecycle(t *testing.T) {
	srv := newTestServer(t, auth.Dev{Email: "anna.thelen@example.com"})
	me := srv.URL + "/api/v1/me"

	status, body := do(t, http.MethodGet, me, "", nil)
	if status != http.StatusOK || body["email"] != "anna.thelen@example.com" || body["displayName"] != "Anna Thelen" {
		t.Fatalf("GET: status %d body %v", status, body)
	}
	if v, present := body["locale"]; !present || v != nil {
		t.Fatalf("locale should be present and null: %v", body)
	}
	id := body["id"]

	status, body = do(t, http.MethodPatch, me, `{"locale":"fr","displayName":" Anna "}`, nil)
	if status != http.StatusOK || body["locale"] != "fr" || body["displayName"] != "Anna" || body["id"] != id {
		t.Fatalf("PATCH: status %d body %v", status, body)
	}

	status, body = do(t, http.MethodPatch, me, `{"displayName":"Anna T."}`, nil)
	if status != http.StatusOK || body["locale"] != "fr" {
		t.Fatalf("omitted locale must stay unchanged: status %d body %v", status, body)
	}

	status, body = do(t, http.MethodPatch, me, `{"locale":null}`, nil)
	if status != http.StatusOK || body["locale"] != nil {
		t.Fatalf("null locale must clear it: status %d body %v", status, body)
	}

	// A second user gets a separate account.
	status, body = do(t, http.MethodGet, me, "", map[string]string{auth.HeaderDevUser: "kid@example.com"})
	if status != http.StatusOK || body["id"] == id {
		t.Fatalf("second user: status %d body %v", status, body)
	}
}

func TestUpdateMeValidation(t *testing.T) {
	srv := newTestServer(t, auth.Dev{Email: "a@example.com"})
	for name, payload := range map[string]string{
		"bad locale":   `{"locale":"de"}`,
		"empty name":   `{"displayName":"   "}`,
		"long name":    `{"displayName":"` + strings.Repeat("x", 81) + `"}`,
		"invalid json": `{`,
	} {
		t.Run(name, func(t *testing.T) {
			if status, body := do(t, http.MethodPatch, srv.URL+"/api/v1/me", payload, nil); status != http.StatusBadRequest {
				t.Fatalf("status %d body %v", status, body)
			}
		})
	}
}

func TestCrossOriginWritesRejected(t *testing.T) {
	srv := newTestServer(t, auth.Dev{Email: "a@example.com"})
	for name, headers := range map[string]map[string]string{
		"sec-fetch-site": {"Sec-Fetch-Site": "cross-site"},
		"origin":         {"Origin": "https://evil.example"},
	} {
		t.Run(name, func(t *testing.T) {
			status, _ := do(t, http.MethodPatch, srv.URL+"/api/v1/me", `{"locale":"en"}`, headers)
			if status != http.StatusForbidden {
				t.Fatalf("status %d", status)
			}
		})
	}
	status, _ := do(t, http.MethodPatch, srv.URL+"/api/v1/me", `{"locale":"en"}`,
		map[string]string{"Sec-Fetch-Site": "same-origin", "Origin": srv.URL})
	if status != http.StatusOK {
		t.Fatalf("same-origin write rejected: %d", status)
	}
}

func TestUnknownAPIRouteIsJSON404(t *testing.T) {
	srv := newTestServer(t, auth.Dev{Email: "a@example.com"})
	status, body := do(t, http.MethodGet, srv.URL+"/api/v1/nope", "", nil)
	if status != http.StatusNotFound || body["code"] != "not_found" {
		t.Fatalf("status %d body %v", status, body)
	}
}

func TestSPAFallbackAndHeaders(t *testing.T) {
	srv := newTestServer(t, denyAll{})
	res, err := http.Get(srv.URL + "/calendar")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "shell") {
		t.Fatalf("status %d body %q", res.StatusCode, b)
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("security headers missing: %v", res.Header)
	}
}
