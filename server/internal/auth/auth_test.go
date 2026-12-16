package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

const testAudience = "test-aud"

type fakeAccess struct {
	issuer string
	signer jose.Signer
}

// newFakeAccess serves a JWKS like Cloudflare's /cdn-cgi/access/certs and signs tokens with its key.
func newFakeAccess(t *testing.T) *fakeAccess {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	jwk := jose.JSONWebKey{Key: &key.PublicKey, KeyID: "kid-1", Algorithm: string(jose.RS256), Use: "sig"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/cdn-cgi/access/certs" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{jwk}})
	}))
	t.Cleanup(srv.Close)

	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "kid-1"))
	if err != nil {
		t.Fatal(err)
	}
	return &fakeAccess{issuer: srv.URL, signer: signer}
}

type claims struct {
	jwt.Claims
	Email string `json:"email,omitempty"`
}

func (f *fakeAccess) token(t *testing.T, mutate func(*claims)) string {
	t.Helper()
	now := time.Now()
	c := claims{
		Claims: jwt.Claims{
			Issuer:   f.issuer,
			Audience: jwt.Audience{testAudience},
			Subject:  "user-1",
			IssuedAt: jwt.NewNumericDate(now),
			Expiry:   jwt.NewNumericDate(now.Add(time.Hour)),
		},
		Email: "Anna@Example.com",
	}
	if mutate != nil {
		mutate(&c)
	}
	raw, err := jwt.Signed(f.signer).Claims(c).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func request(token string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	if token != "" {
		r.Header.Set(HeaderAccessJWT, token)
	}
	return r
}

func TestCloudflareAccess(t *testing.T) {
	fake := newFakeAccess(t)
	authn := NewCloudflareAccess(context.Background(), fake.issuer, testAudience)

	id, err := authn.Authenticate(request(fake.token(t, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if id.Email != "anna@example.com" {
		t.Fatalf("email = %q", id.Email)
	}

	rejected := map[string]string{
		"missing header": "",
		"wrong audience": fake.token(t, func(c *claims) { c.Audience = jwt.Audience{"other"} }),
		"wrong issuer":   fake.token(t, func(c *claims) { c.Issuer = "https://evil.example" }),
		"expired":        fake.token(t, func(c *claims) { c.Expiry = jwt.NewNumericDate(time.Now().Add(-time.Minute)) }),
		"no email":       fake.token(t, func(c *claims) { c.Email = "" }),
		"garbage":        "not.a.jwt",
	}
	for name, token := range rejected {
		t.Run(name, func(t *testing.T) {
			if _, err := authn.Authenticate(request(token)); !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("err = %v, want ErrUnauthenticated", err)
			}
		})
	}
}

func TestCloudflareAccessRejectsForeignKey(t *testing.T) {
	trusted, attacker := newFakeAccess(t), newFakeAccess(t)
	authn := NewCloudflareAccess(context.Background(), trusted.issuer, testAudience)
	forged := attacker.token(t, func(c *claims) { c.Issuer = trusted.issuer })
	if _, err := authn.Authenticate(request(forged)); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("token signed by another key accepted: %v", err)
	}
}

func TestDev(t *testing.T) {
	d := Dev{Email: "dev@example.com"}
	if id, _ := d.Authenticate(request("")); id.Email != "dev@example.com" {
		t.Fatalf("email = %q", id.Email)
	}
	r := request("")
	r.Header.Set(HeaderDevUser, "Kid@Example.com")
	if id, _ := d.Authenticate(r); id.Email != "kid@example.com" {
		t.Fatalf("override email = %q", id.Email)
	}
	r.Header.Set(HeaderDevUser, "nope")
	if _, err := d.Authenticate(r); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("err = %v", err)
	}
}
