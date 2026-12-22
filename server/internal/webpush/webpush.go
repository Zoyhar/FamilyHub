// Package webpush sends encrypted Web Push messages (RFC 8030, 8188, 8291) identified by VAPID (RFC 8292).
package webpush

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	recordSize = 4096
	// MaxPayload keeps the encrypted message within one record, the most push services accept.
	MaxPayload = 3000

	tokenLifetime = 12 * time.Hour
)

var (
	// ErrGone means the subscription no longer exists and must be forgotten.
	ErrGone = errors.New("push subscription is gone")
	// ErrInvalid means the subscription could never work.
	ErrInvalid = errors.New("invalid push subscription")
	// ErrBlocked means the push service's name leads to a private address. That can be this network's DNS,
	// so it says nothing about the subscription.
	ErrBlocked = errors.New("push service resolves to a private address")

	b64 = base64.RawURLEncoding

	carrierNAT = netip.MustParsePrefix("100.64.0.0/10") // also used by VPNs such as Tailscale
)

// Subscription is what a browser returns when it subscribes: where to send, and the keys to encrypt with.
type Subscription struct {
	Endpoint string
	P256dh   string
	Auth     string
}

// Validate checks the form of a subscription received from a browser.
func (s Subscription) Validate() error {
	_, _, _, err := s.parse()
	return err
}

func (s Subscription) parse() (*url.URL, *ecdh.PublicKey, []byte, error) {
	u, err := url.Parse(s.Endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(s.Endpoint) > 2000 {
		return nil, nil, nil, fmt.Errorf("%w: endpoint", ErrInvalid)
	}
	raw, err := decode(s.P256dh)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: p256dh", ErrInvalid)
	}
	key, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%w: p256dh", ErrInvalid)
	}
	auth, err := decode(s.Auth)
	if err != nil || len(auth) != 16 {
		return nil, nil, nil, fmt.Errorf("%w: auth", ErrInvalid)
	}
	return u, key, auth, nil
}

// decode accepts base64url with or without padding: browsers differ.
func decode(v string) ([]byte, error) {
	return b64.DecodeString(strings.TrimRight(v, "="))
}

// NewKey generates the server's identity towards push services, to be stored: subscriptions are bound to it.
func NewKey() (string, error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(k.Bytes()), nil
}

// Sender delivers messages with one server identity.
type Sender struct {
	key     *ecdsa.PrivateKey
	public  string
	contact string
	client  *http.Client
	now     func() time.Time
}

// NewSender uses a key made by NewKey. contact is a mailto: or https: address push services may use.
func NewSender(key, contact string) (*Sender, error) {
	raw, err := b64.DecodeString(key)
	if err != nil {
		return nil, fmt.Errorf("push key: %w", err)
	}
	priv, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), raw)
	if err != nil {
		return nil, fmt.Errorf("push key: %w", err)
	}
	pub, err := priv.PublicKey.Bytes()
	if err != nil {
		return nil, fmt.Errorf("push key: %w", err)
	}
	// Endpoints come from users' browsers: never let one point the server at the home network.
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: publicOnly}
	return &Sender{
		key: priv, public: b64.EncodeToString(pub), contact: contact, now: time.Now,
		client: &http.Client{
			Timeout:       10 * time.Second,
			Transport:     &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, IdleConnTimeout: time.Minute},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

func publicOnly(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ip := ap.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || carrierNAT.Contains(ip) {
		return fmt.Errorf("%w: %s", ErrBlocked, ip)
	}
	return nil
}

// PublicKey is what browsers need to subscribe.
func (s *Sender) PublicKey() string { return s.public }

// Send delivers payload, which the push service keeps for at most ttl while the device is unreachable.
func (s *Sender) Send(ctx context.Context, sub Subscription, payload []byte, ttl time.Duration) error {
	u, _, _, err := sub.parse()
	if err != nil {
		return err
	}
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	body, err := encrypt(sub, payload, ephemeral, salt)
	if err != nil {
		return err
	}
	token, err := s.token(u.Scheme + "://" + u.Host)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", strconv.Itoa(int(ttl.Seconds())))
	req.Header.Set("Urgency", "high")
	req.Header.Set("Authorization", "vapid t="+token+", k="+s.public)
	res, err := s.client.Do(req)
	if err != nil {
		// The endpoint is a secret address: keep it out of logs.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("push to %s: %w", u.Host, err)
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return nil
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusGone:
		return ErrGone
	}
	reason, _ := io.ReadAll(io.LimitReader(res.Body, 200)) // only for the message below
	return fmt.Errorf("%s answered %d: %s", u.Host, res.StatusCode, strings.TrimSpace(string(reason)))
}

// token is the VAPID JWT proving to a push service which server is sending.
func (s *Sender) token(audience string) (string, error) {
	claims, err := json.Marshal(map[string]any{"aud": audience, "exp": s.now().Add(tokenLifetime).Unix(), "sub": s.contact})
	if err != nil {
		return "", err
	}
	unsigned := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	digest := sha256.Sum256([]byte(unsigned))
	r, v, err := ecdsa.Sign(rand.Reader, s.key, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	v.FillBytes(sig[32:])
	return unsigned + "." + b64.EncodeToString(sig), nil
}

func encrypt(sub Subscription, payload []byte, ephemeral *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(payload) > MaxPayload {
		return nil, fmt.Errorf("push payload of %d bytes is too large", len(payload))
	}
	_, device, auth, err := sub.parse()
	if err != nil {
		return nil, err
	}
	shared, err := ephemeral.ECDH(device)
	if err != nil {
		return nil, err
	}
	sender := ephemeral.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, auth, "WebPush: info\x00"+string(device.Bytes())+string(sender), 32)
	if err != nil {
		return nil, err
	}
	key, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, byte(len(sender)))
	out = append(out, sender...)
	// 0x02 marks the last (here: only) record.
	return gcm.Seal(out, nonce, append(bytes.Clone(payload), 2), nil), nil
}
