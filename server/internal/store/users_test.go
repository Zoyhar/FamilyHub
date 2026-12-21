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

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func TestFirstUserBootstrapsAndOthersNeedInvitation(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()

	first := must[User](t)(s.SignIn(ctx, "Thomas.Thelen@Example.com"))
	again := must[User](t)(s.SignIn(ctx, "thomas.thelen@example.com "))
	if first.ID != again.ID || first.Email != "thomas.thelen@example.com" || first.DisplayName != "Thomas Thelen" || first.Kind != KindFull {
		t.Fatalf("unexpected users: %+v / %+v", first, again)
	}
	if _, err := s.SignIn(ctx, "stranger@example.com"); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("stranger: err = %v, want ErrNotInvited", err)
	}
}

func TestUpdateProfile(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u := must[User](t)(s.SignIn(ctx, "anna@example.com"))

	fr, name := "fr", "  Anna T.  "
	u = must[User](t)(s.UpdateProfile(ctx, u.ID, ProfileUpdate{DisplayName: &name, Locale: &fr, SetLocale: true}))
	if u.DisplayName != "Anna T." || u.Locale == nil || *u.Locale != "fr" {
		t.Fatalf("update not applied: %+v", u)
	}

	u = must[User](t)(s.UpdateProfile(ctx, u.ID, ProfileUpdate{}))
	if u.Locale == nil || u.DisplayName != "Anna T." {
		t.Fatalf("empty update changed fields: %+v", u)
	}
	u = must[User](t)(s.UpdateProfile(ctx, u.ID, ProfileUpdate{SetLocale: true}))
	if u.Locale != nil {
		t.Fatalf("locale not cleared: %+v", u)
	}

	for name, upd := range map[string]ProfileUpdate{
		"locale":          {Locale: ptr("de"), SetLocale: true},
		"empty name":      {DisplayName: ptr("  ")},
		"bad birthdate":   {Birthdate: ptr("31/12/1990"), SetBirthdate: true},
		"future birthday": {Birthdate: ptr("2999-01-01"), SetBirthdate: true},
		"theme":           {Theme: ptr("sepia")},
		"accent":          {Accent: ptr("#ff0000")},
	} {
		var inv *InvalidError
		if _, err := s.UpdateProfile(ctx, u.ID, upd); !errors.As(err, &inv) {
			t.Errorf("%s: err = %v, want InvalidError", name, err)
		}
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
		"jean-luc.thelen@x.be": "Jean-Luc Thelen",
		"marie_dupont+fh@x.be": "Marie Dupont",
		"élodie@x.be":          "Élodie",
		"@x.be":                "@x.be",
	} {
		if got := displayNameFromEmail(in); got != want {
			t.Errorf("displayNameFromEmail(%q) = %q, want %q", in, got, want)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func TestAppearance(t *testing.T) {
	s := openTest(t)
	ctx := context.Background()
	u := must[User](t)(s.SignIn(ctx, "anna@example.com"))
	if u.Theme != "system" || u.Accent != "terracotta" {
		t.Fatalf("defaults: %q %q", u.Theme, u.Accent)
	}
	u = must[User](t)(s.UpdateProfile(ctx, u.ID, ProfileUpdate{Theme: ptr("dark"), Accent: ptr("teal")}))
	if u.Theme != "dark" || u.Accent != "teal" {
		t.Fatalf("update not applied: %q %q", u.Theme, u.Accent)
	}
	u = must[User](t)(s.UpdateProfile(ctx, u.ID, ProfileUpdate{DisplayName: ptr("Anna")}))
	if u.Theme != "dark" || u.Accent != "teal" {
		t.Fatalf("other updates keep the appearance: %q %q", u.Theme, u.Accent)
	}
}
