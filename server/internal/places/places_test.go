package places

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestGoogleSuggestAndDetails(t *testing.T) {
	var gotBody map[string]string
	var gotMask, gotKey, gotSession string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Goog-Api-Key")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/places:autocomplete":
			b, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(b, &gotBody)
			_, _ = io.WriteString(w, `{"suggestions":[
				{"placePrediction":{"placeId":"ChIJabc","text":{"text":"Hall omnisports, Wavre, Belgique"},
				 "structuredFormat":{"mainText":{"text":"Hall omnisports"},"secondaryText":{"text":"Wavre, Belgique"}}}},
				{"queryPrediction":{"text":{"text":"hall omnisports près de moi"}}}]}`)
		case r.Method == http.MethodGet && r.URL.Path == "/places/ChIJabc":
			gotMask = r.Header.Get("X-Goog-FieldMask")
			gotSession = r.URL.Query().Get("sessionToken")
			_, _ = io.WriteString(w, `{"formattedAddress":"Av. Edison 1, 1300 Wavre, Belgique","location":{"latitude":50.71,"longitude":4.6}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	g := NewGoogle("secret-key")
	g.base = srv.URL

	ctx := context.Background()
	got, err := g.Suggest(ctx, "hall omni", "sess-1", "fr")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "google:ChIJabc" || got[0].Label != "Hall omnisports" || got[0].Secondary != "Wavre, Belgique" || got[0].Place != nil {
		t.Fatalf("suggestions: %+v", got)
	}
	if gotKey != "secret-key" || gotBody["input"] != "hall omni" || gotBody["sessionToken"] != "sess-1" || gotBody["languageCode"] != "fr" {
		t.Fatalf("request: key=%q body=%v", gotKey, gotBody)
	}

	p, err := g.Details(ctx, "google:ChIJabc", "sess-1", "fr")
	if err != nil {
		t.Fatal(err)
	}
	if p.Address != "Av. Edison 1, 1300 Wavre, Belgique" || p.Lat != 50.71 || p.Lng != 4.6 || p.ID != "google:ChIJabc" {
		t.Fatalf("details: %+v", p)
	}
	// Only Essentials fields, and the session closes on the same token.
	if gotMask != "formattedAddress,location" || gotSession != "sess-1" {
		t.Fatalf("mask=%q session=%q", gotMask, gotSession)
	}

	for _, id := range []string{"osm:N1", "google:", "google:a/../b", "google:missing"} {
		if _, err := g.Details(ctx, id, "", "fr"); !errors.Is(err, ErrNotFound) {
			t.Errorf("Details(%q) = %v", id, err)
		}
	}
}

func TestGoogleQuotaIsUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	g := NewGoogle("k")
	g.base = srv.URL
	if _, err := g.Suggest(context.Background(), "x", "", "en"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestPhotonSuggest(t *testing.T) {
	var gotUA, gotLang string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA, gotLang = r.Header.Get("User-Agent"), r.URL.Query().Get("lang")
		_, _ = io.WriteString(w, `{"features":[
			{"geometry":{"coordinates":[4.6,50.71]},"properties":{"osm_type":"W","osm_id":42,"name":"Hall omnisports",
			 "street":"Avenue Edison","housenumber":"1","postcode":"1300","city":"Wavre","country":"Belgique"}},
			{"geometry":{"coordinates":[4.35,50.85]},"properties":{"osm_type":"N","osm_id":7,
			 "street":"Rue Neuve","postcode":"1000","city":"Bruxelles","country":"Belgique"}},
			{"geometry":{"coordinates":[4.6,50.71]},"properties":{"osm_type":"W","osm_id":42,"name":"Hall omnisports"}},
			{"geometry":{"coordinates":[]},"properties":{"osm_type":"N","osm_id":8,"name":"Broken"}}]}`)
	}))
	defer srv.Close()
	p := NewPhoton(srv.URL+"/", "1.2.3")
	got, err := p.Suggest(context.Background(), "hall", "", "fr")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("suggestions: %+v", got)
	}
	first := got[0]
	if first.ID != "osm:W42" || first.Label != "Hall omnisports" || first.Place == nil ||
		first.Place.Address != "Hall omnisports, Avenue Edison 1, 1300 Wavre, Belgique" || first.Place.Lat != 50.71 {
		t.Fatalf("first: %+v %+v", first, first.Place)
	}
	if got[1].Label != "Rue Neuve, Bruxelles" {
		t.Fatalf("unnamed place label: %q", got[1].Label)
	}
	if gotUA != "FamilyHub/1.2.3 (+https://github.com/Zoyhar/FamilyHub)" || gotLang != "fr" {
		t.Fatalf("ua=%q lang=%q", gotUA, gotLang)
	}
	if _, err := p.Suggest(context.Background(), "x", "", "nl"); err != nil || gotLang != "" {
		t.Fatalf("unsupported language should fall back: %v %q", err, gotLang)
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(3)
	now := time.Date(2027, 1, 1, 10, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	for i := range 3 {
		if !l.Allow("anna") {
			t.Fatalf("request %d refused", i)
		}
	}
	if l.Allow("anna") {
		t.Fatal("fourth request in a minute allowed")
	}
	if !l.Allow("ben") {
		t.Fatal("limits are per user")
	}
	now = now.Add(61 * time.Second)
	if !l.Allow("anna") {
		t.Fatal("the window should have moved on")
	}
}

func TestGoogleRefusalExplainsWhy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":{"code":403,"message":"Places API (New) has not been used in project 123 before or it is disabled.","status":"PERMISSION_DENIED","details":[{"@type":"type.googleapis.com/google.rpc.ErrorInfo","reason":"SERVICE_DISABLED"}]}}`))
	}))
	defer srv.Close()
	g := NewGoogle("secret-key")
	g.base = srv.URL
	_, err := g.Suggest(context.Background(), "wavre", "s", "fr")
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "SERVICE_DISABLED: Places API (New) has not been used") || strings.Contains(err.Error(), "secret-key") {
		t.Fatalf("err = %v", err)
	}
}
