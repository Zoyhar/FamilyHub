package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestEnsureUserIsIdempotentAndCaseInsensitive(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	a, err := s.EnsureUser(ctx, "Thomas.Thelen@Example.com")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.EnsureUser(ctx, "thomas.thelen@example.com ")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != b.ID {
		t.Fatalf("expected same user, got %s and %s", a.ID, b.ID)
	}
	if a.Email != "thomas.thelen@example.com" || a.DisplayName != "Thomas Thelen" || a.Locale != nil {
		t.Fatalf("unexpected user: %+v", a)
	}
}

func TestUpdateProfile(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u, _ := s.EnsureUser(ctx, "anna@example.com")

	fr, name := "fr", "  Anna T.  "
	u, err := s.UpdateProfile(ctx, u.ID, ProfileUpdate{DisplayName: &name, Locale: &fr, SetLocale: true})
	if err != nil {
		t.Fatal(err)
	}
	if u.DisplayName != "Anna T." || u.Locale == nil || *u.Locale != "fr" {
		t.Fatalf("update not applied: %+v", u)
	}

	// Leaving SetLocale false keeps the locale; setting it with nil clears it.
	u, _ = s.UpdateProfile(ctx, u.ID, ProfileUpdate{})
	if u.Locale == nil || u.DisplayName != "Anna T." {
		t.Fatalf("empty update changed fields: %+v", u)
	}
	u, _ = s.UpdateProfile(ctx, u.ID, ProfileUpdate{SetLocale: true})
	if u.Locale != nil {
		t.Fatalf("locale not cleared: %+v", u)
	}

	bad := "de"
	if _, err := s.UpdateProfile(ctx, u.ID, ProfileUpdate{Locale: &bad, SetLocale: true}); err == nil {
		t.Fatal("expected CHECK constraint failure for unsupported locale")
	}
}

func TestUpdateProfileUnknownUser(t *testing.T) {
	s := openTest(t)
	if _, err := s.UpdateProfile(context.Background(), "nope", ProfileUpdate{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestMigrationsAreReentrant(t *testing.T) {
	path := filepath.Join(t.TempDir(), "re.db")
	for range 2 {
		s, err := Open(context.Background(), path)
		if err != nil {
			t.Fatal(err)
		}
		s.Close()
	}
}

func TestDisplayNameFromEmail(t *testing.T) {
	for in, want := range map[string]string{
		"jean-luc.thelen@x.be":   "Jean-Luc Thelen",
		"marie_dupont+fh@x.be":   "Marie Dupont",
		"élodie@x.be":            "Élodie",
		"@x.be":                  "@x.be",
	} {
		if got := displayNameFromEmail(in); got != want {
			t.Errorf("displayNameFromEmail(%q) = %q, want %q", in, got, want)
		}
	}
}
