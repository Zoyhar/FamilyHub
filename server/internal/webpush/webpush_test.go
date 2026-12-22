package webpush

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The example of RFC 8291, appendix A.
var rfcSub = Subscription{
	Endpoint: "https://push.example.net/push/JzLQ3raZJfFBR0aqvOMsLrt54w4rJUsV",
	P256dh:   "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
	Auth:     "BTBZMqHH6r4Tts7J_aSIgg",
}

func TestEncryptMatchesTheRFC(t *testing.T) {
	raw, _ := decode("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")
	key, err := ecdh.P256().NewPrivateKey(raw)
	if err != nil {
		t.Fatal(err)
	}
	salt, _ := decode("DGv6ra1nlYgDCS1FRnbzlw")
	got, err := encrypt(rfcSub, []byte("When I grow up, I want to be a watermelon"), key, salt)
	if err != nil {
		t.Fatal(err)
	}
	const want = "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Fatalf("got %s", b64.EncodeToString(got))
	}
}

func testSender(t *testing.T) *Sender {
	t.Helper()
	key, err := NewKey()
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewSender(key, "https://example.com")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSend(t *testing.T) {
	status := http.StatusCreated
	var got *http.Request
	var body []byte
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, "because")
	}))
	defer srv.Close()
	s := testSender(t)
	s.client = srv.Client()
	sub := rfcSub
	sub.Endpoint = srv.URL + "/secret-path"

	if err := s.Send(context.Background(), sub, []byte("hi"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if got.Header.Get("TTL") != "3600" || got.Header.Get("Content-Encoding") != "aes128gcm" || len(body) < 86+3+16 {
		t.Fatalf("headers %v, %d bytes", got.Header, len(body))
	}
	token := strings.TrimPrefix(strings.Split(got.Header.Get("Authorization"), ",")[0], "vapid t=")
	parts := strings.Split(token, ".")
	raw, _ := b64.DecodeString(parts[1])
	var claims struct {
		Aud, Sub string
		Exp      int64
	}
	if err := json.Unmarshal(raw, &claims); err != nil || claims.Aud != srv.URL || claims.Sub != "https://example.com" {
		t.Fatalf("claims %s", raw)
	}
	if left := time.Until(time.Unix(claims.Exp, 0)); left > 24*time.Hour || left < time.Hour {
		t.Fatalf("token valid for %s", left)
	}
	sig, _ := b64.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(&s.key.PublicKey, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Fatal("bad signature")
	}

	status = http.StatusGone
	if err := s.Send(context.Background(), sub, []byte("hi"), time.Hour); !errors.Is(err, ErrGone) {
		t.Fatalf("gone: %v", err)
	}
	status = http.StatusForbidden
	if err := s.Send(context.Background(), sub, []byte("hi"), time.Hour); err == nil || !strings.Contains(err.Error(), "403: because") || strings.Contains(err.Error(), "secret-path") {
		t.Fatalf("refused: %v", err)
	}
}

func TestNeverReachesTheHomeNetwork(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:443", "192.168.1.10:443", "10.0.0.1:443", "169.254.1.1:443", "100.100.1.1:443",
		"0.0.0.0:443", "[::1]:443", "[fd00::1]:443", "[fe80::1]:443", "[::ffff:192.168.1.10]:443"} {
		if err := publicOnly("tcp", addr, nil); !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: %v", addr, err)
		}
	}
	if err := publicOnly("tcp", "142.250.1.1:443", nil); err != nil {
		t.Error(err)
	}
	sub := rfcSub
	sub.Endpoint = "https://127.0.0.1/x"
	if err := testSender(t).Send(context.Background(), sub, []byte("x"), time.Minute); !errors.Is(err, ErrBlocked) {
		t.Errorf("the check isn't wired in: %v", err)
	}
}

func TestValidate(t *testing.T) {
	for name, change := range map[string]func(*Subscription){
		"http":      func(s *Subscription) { s.Endpoint = "http://push.example.net/x" },
		"no host":   func(s *Subscription) { s.Endpoint = "https:///x" },
		"bad key":   func(s *Subscription) { s.P256dh = "AAAA" },
		"bad auth":  func(s *Subscription) { s.Auth = "AAAA" },
		"empty":     func(s *Subscription) { *s = Subscription{} },
		"user info": func(s *Subscription) { s.Endpoint = "https://a:b@push.example.net/x" },
	} {
		s := rfcSub
		change(&s)
		if err := s.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	padded := rfcSub
	padded.Auth += "=="
	if err := padded.Validate(); err != nil {
		t.Errorf("padded: %v", err)
	}
}
