// Package places searches addresses for event locations, through Google Places (New) when an API key
// is configured, or OpenStreetMap's Photon otherwise.
package places

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"time"
)

var (
	// ErrUnavailable means the provider failed or no provider is configured.
	ErrUnavailable = errors.New("places: search unavailable")
	// ErrRateLimited means the user searched too often in the last minute.
	ErrRateLimited = errors.New("places: too many searches")
	// ErrNotFound means the place id is unknown to the provider.
	ErrNotFound = errors.New("places: not found")
)

// Place is a resolved location: enough for a Maps link and a pin.
type Place struct {
	ID      string // provider-prefixed: "google:…" or "osm:…"
	Address string
	Lat     float64
	Lng     float64
}

// Suggestion is one search result. Place is set when the provider already returned everything,
// otherwise Details(ID) resolves it (and, for Google, closes the billing session).
type Suggestion struct {
	ID        string
	Label     string
	Secondary string
	Place     *Place
}

// Provider is an address search backend. session groups one search's requests (Google bills per
// session); lang is a BCP 47 language such as "fr".
type Provider interface {
	Name() string
	Suggest(ctx context.Context, query, session, lang string) ([]Suggestion, error)
	Details(ctx context.Context, id, session, lang string) (Place, error)
}

// Limiter caps searches per user per minute, so one client can't run up the provider's quota.
type Limiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	now    func() time.Time
	seen   map[string][]time.Time
}

func NewLimiter(perMinute int) *Limiter {
	return &Limiter{limit: perMinute, window: time.Minute, now: time.Now, seen: map[string][]time.Time{}}
}

// Allow records a request by user and reports whether it is within the limit.
func (l *Limiter) Allow(user string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	recent := l.seen[user][:0]
	for _, t := range l.seen[user] {
		if now.Sub(t) < l.window {
			recent = append(recent, t)
		}
	}
	if len(recent) >= l.limit {
		l.seen[user] = recent
		return false
	}
	l.seen[user] = append(recent, now)
	// Forget idle users so the map doesn't grow with everyone who ever searched.
	if len(l.seen) > 1000 {
		for u, ts := range l.seen {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= l.window {
				delete(l.seen, u)
			}
		}
	}
	return true
}

// withoutURL keeps what someone typed, which is part of the address called, out of the logs.
func withoutURL(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}
