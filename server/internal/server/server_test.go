package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Zoyhar/FamilyHub/server/internal/auth"
	"github.com/Zoyhar/FamilyHub/server/internal/media"
	"github.com/Zoyhar/FamilyHub/server/internal/places"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

type denyAll struct{}

type fakeNotifier struct{}

func (fakeNotifier) PublicKey() string                                  { return "public" }
func (fakeNotifier) Test(context.Context, string, *string) (int, error) { return 2, nil }

func (denyAll) Authenticate(*http.Request) (auth.Identity, error) {
	return auth.Identity{}, auth.ErrUnauthenticated
}

func newTestServer(t *testing.T, authn auth.Authenticator) *httptest.Server {
	t.Helper()
	return newTestServerWithPlaces(t, authn, nil)
}

func newTestServerWithPlaces(t *testing.T, authn auth.Authenticator, p places.Provider) *httptest.Server {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	m, err := media.Open(filepath.Join(t.TempDir(), "media"))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(Options{
		Version:       "test",
		Logger:        slog.New(slog.NewTextHandler(io.Discard, nil)),
		Store:         s,
		Media:         m,
		Places:        p,
		Notifier:      fakeNotifier{},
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
	var decoded any
	_ = json.NewDecoder(res.Body).Decode(&decoded)
	uniqueIDs(t, method+" "+url, decoded)
	out, _ := decoded.(map[string]any)
	return res.StatusCode, out
}

// uniqueIDs fails when a list of a response holds the same id twice: the web app keys what it shows by id.
func uniqueIDs(t *testing.T, at string, v any) {
	t.Helper()
	switch v := v.(type) {
	case map[string]any:
		for k, child := range v {
			uniqueIDs(t, at+"."+k, child)
		}
	case []any:
		seen := map[string]bool{}
		for _, child := range v {
			key, _ := child.(string)
			if m, ok := child.(map[string]any); ok {
				key, _ = m["id"].(string)
			}
			if key != "" && seen[key] {
				t.Errorf("%s holds %q twice", at, key)
			}
			seen[key] = true
			uniqueIDs(t, at+"[]", child)
		}
	}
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
	for _, field := range []string{"locale", "birthdate"} {
		if v, present := body[field]; !present || v != nil {
			t.Fatalf("%s should be present and null: %v", field, body)
		}
	}
	id := body["id"]

	status, body = do(t, http.MethodPatch, me, `{"locale":"fr","displayName":" Anna ","birthdate":"1990-04-01"}`, nil)
	if status != http.StatusOK || body["locale"] != "fr" || body["displayName"] != "Anna" || body["id"] != id || body["birthdate"] != "1990-04-01" {
		t.Fatalf("PATCH: status %d body %v", status, body)
	}

	status, body = do(t, http.MethodPatch, me, `{"displayName":"Anna T."}`, nil)
	if status != http.StatusOK || body["locale"] != "fr" || body["birthdate"] != "1990-04-01" {
		t.Fatalf("omitted fields must stay unchanged: status %d body %v", status, body)
	}

	status, body = do(t, http.MethodPatch, me, `{"locale":null,"birthdate":null}`, nil)
	if status != http.StatusOK || body["locale"] != nil || body["birthdate"] != nil {
		t.Fatalf("null must clear: status %d body %v", status, body)
	}
}

func TestInvitationGate(t *testing.T) {
	srv := newTestServer(t, auth.Dev{Email: "alice@example.com"})
	api := srv.URL + "/api/v1"
	asKid := map[string]string{auth.HeaderDevUser: "kid@example.com"}

	// The first user bootstraps the instance; anyone else needs an invitation.
	if status, _ := do(t, http.MethodGet, api+"/me", "", nil); status != http.StatusOK {
		t.Fatalf("first user: status %d", status)
	}
	if status, body := do(t, http.MethodGet, api+"/me", "", asKid); status != http.StatusForbidden || body["code"] != "not_invited" {
		t.Fatalf("uninvited: status %d body %v", status, body)
	}

	status, body := do(t, http.MethodPost, api+"/households", `{"name":"Thelen"}`, nil)
	if status != http.StatusCreated || body["myRole"] != "admin" {
		t.Fatalf("create household: status %d body %v", status, body)
	}
	hh := body["id"].(string)

	status, body = do(t, http.MethodPost, api+"/households/"+hh+"/invitations", `{"email":"Kid@Example.com","role":"member"}`, nil)
	if status != http.StatusCreated || body["email"] != "kid@example.com" {
		t.Fatalf("invite: status %d body %v", status, body)
	}
	if _, present := body["targetUser"]; present {
		t.Fatalf("plain invitation should have no targetUser: %v", body)
	}

	if status, body = do(t, http.MethodGet, api+"/households", "", asKid); status != http.StatusOK {
		t.Fatalf("invited kid: status %d body %v", status, body)
	}
	if status, body = do(t, http.MethodGet, api+"/households/"+hh, "", asKid); status != http.StatusOK || body["myRole"] != "member" {
		t.Fatalf("kid reading household: status %d body %v", status, body)
	}

	// Domain errors map to statuses with stable codes.
	if status, body = do(t, http.MethodPatch, api+"/households/"+hh, `{"name":"Mine"}`, asKid); status != http.StatusForbidden || body["code"] != "forbidden" {
		t.Fatalf("member renaming: status %d body %v", status, body)
	}
	if status, body = do(t, http.MethodGet, api+"/households/nope", "", nil); status != http.StatusNotFound || body["code"] != "not_found" {
		t.Fatalf("unknown household: status %d body %v", status, body)
	}
	if status, body = do(t, http.MethodPost, api+"/households/"+hh+"/invitations", `{"email":"kid@example.com","role":"member"}`, nil); status != http.StatusConflict || body["code"] != "already_member" {
		t.Fatalf("inviting a member: status %d body %v", status, body)
	}
	if status, body = do(t, http.MethodPost, api+"/households", `{"name":"  "}`, nil); status != http.StatusBadRequest || body["code"] != "invalid_request" {
		t.Fatalf("blank name: status %d body %v", status, body)
	}
	if status, body = do(t, http.MethodDelete, api+"/households/"+hh+"/members/nobody", "", nil); status != http.StatusNotFound {
		t.Fatalf("removing an unknown member: status %d body %v", status, body)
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

func TestSyncEndpoint(t *testing.T) {
	srv := newTestServer(t, auth.Dev{Email: "alice@example.com"})
	sync := srv.URL + "/api/v1/sync"
	body := `{"known":[],"mutations":[
		{"id":"0193f0c2-0000-7000-8000-000000000001","type":"createList","targetId":"0193f0c2-0000-7000-8000-0000000000a1","kind":"todo","title":"Maison"},
		{"id":"0193f0c2-0000-7000-8000-000000000002","type":"createItem","targetId":"0193f0c2-0000-7000-8000-0000000000b1","listId":"0193f0c2-0000-7000-8000-0000000000a1","text":"Peindre","position":"a0","dueDate":"2027-01-15","assigneeId":null},
		{"id":"0193f0c2-0000-7000-8000-000000000003","type":"deleteList","targetId":"0193f0c2-0000-7000-8000-0000000000ff"}
	]}`
	status, res := do(t, http.MethodPost, sync, body, nil)
	if status != http.StatusOK {
		t.Fatalf("status %d body %v", status, res)
	}
	results := res["results"].([]any)
	if results[0].(map[string]any)["status"] != "applied" || results[2].(map[string]any)["code"] != "not_found" {
		t.Fatalf("results: %v", results)
	}
	lists := res["lists"].([]any)
	if len(lists) != 1 {
		t.Fatalf("lists: %v", lists)
	}
	item := lists[0].(map[string]any)["items"].([]any)[0].(map[string]any)
	if item["dueDate"] != "2027-01-15" || item["assigneeId"] != nil {
		t.Fatalf("item: %v", item)
	}

	tooMany := `{"known":[],"mutations":[` + strings.TrimSuffix(strings.Repeat(`{"id":"x","type":"deleteList","targetId":"y"},`, 501), ",") + `]}`
	if status, res := do(t, http.MethodPost, sync, tooMany, nil); status != http.StatusBadRequest {
		t.Fatalf("oversized batch: status %d body %v", status, res)
	}
}

func photoForm(t *testing.T, fields map[string]string, photo, thumb []byte) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = w.WriteField(k, v)
	}
	for name, data := range map[string][]byte{"photo": photo, "thumb": thumb} {
		part, _ := w.CreateFormFile(name, name+".jpg")
		_, _ = part.Write(data)
	}
	_ = w.Close()
	return &buf, w.FormDataContentType()
}

func TestPhotoEndpoints(t *testing.T) {
	srv := newTestServer(t, auth.Dev{Email: "alice@example.com"})
	const (
		item  = "0193f0c2-0000-7000-8000-0000000000b1"
		photo = "0193f0c2-0000-7000-8000-0000000000c1"
	)
	body := `{"known":[],"mutations":[
		{"id":"0193f0c2-0000-7000-8000-000000000001","type":"createList","targetId":"0193f0c2-0000-7000-8000-0000000000a1","kind":"shopping","title":"Courses"},
		{"id":"0193f0c2-0000-7000-8000-000000000002","type":"createItem","targetId":"` + item + `","listId":"0193f0c2-0000-7000-8000-0000000000a1","text":"Lait","position":"a0"}
	]}`
	if status, res := do(t, http.MethodPost, srv.URL+"/api/v1/sync", body, nil); status != http.StatusOK {
		t.Fatalf("sync: %d %v", status, res)
	}

	full := append([]byte{0xFF, 0xD8, 0xFF, 0xE0}, bytes.Repeat([]byte("f"), 1000)...)
	thumb := []byte{0xFF, 0xD8, 0xFF, 0xE0, 't'}
	fields := map[string]string{"itemId": item, "width": "1600", "height": "1200"}
	upload := func(id string, fields map[string]string, full, thumb []byte) (int, map[string]any) {
		t.Helper()
		form, ct := photoForm(t, fields, full, thumb)
		req, _ := http.NewRequest(http.MethodPut, srv.URL+"/api/v1/photos/"+id, form)
		req.Header.Set("Content-Type", ct)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}

	for range 2 { // the second upload is a replay
		status, res := upload(photo, fields, full, thumb)
		if status != http.StatusOK || res["id"] != photo || res["width"] != float64(1600) {
			t.Fatalf("upload: %d %v", status, res)
		}
	}

	res, err := http.Get(srv.URL + "/api/v1/photos/" + photo + "?size=thumb")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !bytes.Equal(got, thumb) || res.Header.Get("Content-Type") != "image/jpeg" ||
		!strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("thumb: %d %q %v", res.StatusCode, got, res.Header)
	}

	status, snap := do(t, http.MethodPost, srv.URL+"/api/v1/sync", `{"known":[],"mutations":[]}`, nil)
	photos := snap["lists"].([]any)[0].(map[string]any)["photos"].([]any)
	if status != http.StatusOK || len(photos) != 1 {
		t.Fatalf("snapshot photos: %v", photos)
	}

	cases := []struct {
		name        string
		id          string
		fields      map[string]string
		full, thumb []byte
		want        int
	}{
		{"not a JPEG", "0193f0c2-0000-7000-8000-0000000000c2", fields, []byte("GIF89a"), thumb, http.StatusBadRequest},
		{"too wide", "0193f0c2-0000-7000-8000-0000000000c3", map[string]string{"itemId": item, "width": "4000", "height": "10"}, full, thumb, http.StatusBadRequest},
		{"unknown item", "0193f0c2-0000-7000-8000-0000000000c4", map[string]string{"itemId": "0193f0c2-0000-7000-8000-0000000000ee", "width": "10", "height": "10"}, full, thumb, http.StatusNotFound},
		{"photo over 4 MB", "0193f0c2-0000-7000-8000-0000000000c5", fields, append(full, make([]byte, 4<<20)...), thumb, http.StatusBadRequest},
	}
	for _, c := range cases {
		if status, res := upload(c.id, c.fields, c.full, c.thumb); status != c.want {
			t.Errorf("%s: status %d, want %d (%v)", c.name, status, c.want, res)
		}
	}

	if res, err := http.Get(srv.URL + "/api/v1/photos/0193f0c2-0000-7000-8000-0000000000c2"); err != nil || res.StatusCode != http.StatusNotFound {
		t.Errorf("rejected upload is readable: %v %v", res.StatusCode, err)
	}
}

type fakePlaces struct{ fail bool }

func (fakePlaces) Name() string { return "osm" }

func (f fakePlaces) Suggest(_ context.Context, q, _, lang string) ([]places.Suggestion, error) {
	if f.fail {
		return nil, fmt.Errorf("%w: down", places.ErrUnavailable)
	}
	return []places.Suggestion{{ID: "osm:W1", Label: q + " (" + lang + ")", Place: &places.Place{ID: "osm:W1", Address: "Rue 1", Lat: 50.5, Lng: 4.5}}}, nil
}

func (fakePlaces) Details(context.Context, string, string, string) (places.Place, error) {
	return places.Place{}, places.ErrNotFound
}

func TestPlacesEndpoints(t *testing.T) {
	dev := auth.Dev{Email: "alice@example.com"}
	none := newTestServer(t, dev)
	if status, res := do(t, http.MethodGet, none.URL+"/api/v1/places/suggestions?q=hall", "", nil); status != http.StatusOK || res["provider"] != "none" {
		t.Fatalf("without a provider: %d %v", status, res)
	}

	srv := newTestServerWithPlaces(t, dev, fakePlaces{})
	status, res := do(t, http.MethodGet, srv.URL+"/api/v1/places/suggestions?q=hall&lang=fr&session=s1", "", nil)
	first := res["suggestions"].([]any)[0].(map[string]any)
	if status != http.StatusOK || res["provider"] != "osm" || first["label"] != "hall (fr)" || first["place"].(map[string]any)["lat"] != 50.5 {
		t.Fatalf("suggestions: %d %v", status, res)
	}
	if status, _ := do(t, http.MethodGet, srv.URL+"/api/v1/places/suggestions?q=ha", "", nil); status != http.StatusBadRequest {
		t.Errorf("two characters: %d", status)
	}
	if status, _ := do(t, http.MethodGet, srv.URL+"/api/v1/places/details?id=osm:W1", "", nil); status != http.StatusNotFound {
		t.Errorf("details of a complete suggestion: %d", status)
	}
	for range 30 {
		do(t, http.MethodGet, srv.URL+"/api/v1/places/suggestions?q=hall", "", nil)
	}
	if status, res := do(t, http.MethodGet, srv.URL+"/api/v1/places/suggestions?q=hall", "", nil); status != http.StatusTooManyRequests || res["code"] != "too_many_requests" {
		t.Errorf("over the limit: %d %v", status, res)
	}

	down := newTestServerWithPlaces(t, dev, fakePlaces{fail: true})
	if status, res := do(t, http.MethodGet, down.URL+"/api/v1/places/suggestions?q=hall", "", nil); status != http.StatusServiceUnavailable || res["code"] != "places_unavailable" {
		t.Errorf("provider down: %d %v", status, res)
	}
}

func TestPushEndpoints(t *testing.T) {
	srv := newTestServer(t, auth.Dev{Email: "alice@example.com"})
	url := srv.URL + "/api/v1"
	if _, res := do(t, http.MethodGet, url+"/push/key", "", nil); res["publicKey"] != "public" {
		t.Errorf("key: %v", res)
	}
	const good = `{"endpoint":"https://push.example.net/x","p256dh":"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4","auth":"BTBZMqHH6r4Tts7J_aSIgg","timeZone":"Europe/Brussels"}`
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"valid":    {good, http.StatusNoContent},
		"http":     {strings.Replace(good, "https", "http", 1), http.StatusBadRequest},
		"bad key":  {strings.Replace(good, "BCVxsr7N", "AAAAAAAA", 1), http.StatusBadRequest},
		"bad zone": {strings.Replace(good, "Europe/Brussels", "Mars", 1), http.StatusBadRequest},
		"empty":    {`{}`, http.StatusBadRequest},
	} {
		if status, _ := do(t, http.MethodPost, url+"/push/subscriptions", tc.body, nil); status != tc.want {
			t.Errorf("%s: %d", name, status)
		}
	}
	if status, _ := do(t, http.MethodPost, url+"/push/subscriptions/remove", `{"endpoint":"https://push.example.net/x"}`, nil); status != http.StatusNoContent {
		t.Errorf("remove: %d", status)
	}
	if status, res := do(t, http.MethodPost, url+"/push/test", "", nil); status != http.StatusOK || res["devices"] != 2.0 {
		t.Errorf("test: %d %v", status, res)
	}
	if _, res := do(t, http.MethodGet, url+"/notifications/settings", "", nil); res["added"] != true || res["quietFrom"] != "22:00" {
		t.Errorf("defaults: %v", res)
	}
	if _, res := do(t, http.MethodPut, url+"/notifications/settings", `{"added":false,"changed":true,"todos":false,"birthdays":true,"birthdayDaysBefore":3,"morningAt":"08:30","quietFrom":null,"quietTo":null}`, nil); res["added"] != false ||
		res["quietFrom"] != nil || res["todos"] != false || res["birthdayDaysBefore"] != 3.0 || res["morningAt"] != "08:30" {
		t.Errorf("saved: %v", res)
	}
	if status, _ := do(t, http.MethodPut, url+"/notifications/settings", `{"added":true,"changed":true,"todos":false,"birthdays":true,"birthdayDaysBefore":3,"morningAt":"08:30","quietFrom":"22:00","quietTo":null}`, nil); status != http.StatusBadRequest {
		t.Errorf("half quiet hours: %d", status)
	}
}
