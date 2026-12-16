// Package auth turns an incoming request into a verified identity.
//
// In production Cloudflare Access sits in front of the app and injects a signed JWT in the
// Cf-Access-Jwt-Assertion header; the app verifies signature, issuer and audience on every request
// instead of trusting the network path.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
)

const (
	HeaderAccessJWT = "Cf-Access-Jwt-Assertion"
	// HeaderDevUser lets a dev-mode request act as another user, for testing multi-user flows locally.
	HeaderDevUser = "X-Dev-User"
)

var ErrUnauthenticated = errors.New("unauthenticated")

type Identity struct {
	Email string
}

type Authenticator interface {
	Authenticate(r *http.Request) (Identity, error)
}

type CloudflareAccess struct {
	verifier *oidc.IDTokenVerifier
}

// NewCloudflareAccess verifies tokens against the team's rotating public keys, fetched lazily
// from <teamDomain>/cdn-cgi/access/certs and refreshed when an unknown key ID shows up.
func NewCloudflareAccess(ctx context.Context, teamDomain, audience string) *CloudflareAccess {
	keySet := oidc.NewRemoteKeySet(ctx, teamDomain+"/cdn-cgi/access/certs")
	return &CloudflareAccess{
		verifier: oidc.NewVerifier(teamDomain, keySet, &oidc.Config{ClientID: audience}),
	}
}

func (c *CloudflareAccess) Authenticate(r *http.Request) (Identity, error) {
	raw := r.Header.Get(HeaderAccessJWT)
	if raw == "" {
		return Identity{}, fmt.Errorf("%w: missing %s header", ErrUnauthenticated, HeaderAccessJWT)
	}
	token, err := c.verifier.Verify(r.Context(), raw)
	if err != nil {
		return Identity{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := token.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("%w: %v", ErrUnauthenticated, err)
	}
	// Service tokens carry no email; they are not users.
	if claims.Email == "" {
		return Identity{}, fmt.Errorf("%w: token has no email claim", ErrUnauthenticated)
	}
	return Identity{Email: strings.ToLower(claims.Email)}, nil
}

// Dev authenticates every request as a fixed user. Never use it behind a public hostname.
type Dev struct {
	Email string
}

func (d Dev) Authenticate(r *http.Request) (Identity, error) {
	if override := r.Header.Get(HeaderDevUser); override != "" {
		addr, err := mail.ParseAddress(override)
		if err != nil {
			return Identity{}, fmt.Errorf("%w: invalid %s header", ErrUnauthenticated, HeaderDevUser)
		}
		return Identity{Email: strings.ToLower(addr.Address)}, nil
	}
	return Identity{Email: d.Email}, nil
}
