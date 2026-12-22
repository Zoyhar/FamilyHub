package config

import (
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadCloudflareAccess(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"FAMILYHUB_CF_ACCESS_TEAM_DOMAIN": "thelen",
		"FAMILYHUB_CF_ACCESS_AUD":         "aud123",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Auth.TeamDomain != "https://thelen.cloudflareaccess.com" {
		t.Errorf("team domain = %q", cfg.Auth.TeamDomain)
	}
	if cfg.Backup != (Backup{Dir: "/data/backups", Keep: 14}) {
		t.Errorf("backups = %+v", cfg.Backup)
	}
	if cfg.ListenAddr != ":8080" || cfg.DatabasePath() != "/data/familyhub.db" {
		t.Errorf("defaults not applied: %+v", cfg)
	}
}

func TestNormalizeTeamDomain(t *testing.T) {
	for in, want := range map[string]string{
		"thelen":                               "https://thelen.cloudflareaccess.com",
		"thelen.cloudflareaccess.com":          "https://thelen.cloudflareaccess.com",
		"https://thelen.cloudflareaccess.com/": "https://thelen.cloudflareaccess.com",
		"https://login.thelen-family.be":       "https://login.thelen-family.be",
		"":                                     "",
	} {
		if got := normalizeTeamDomain(in); got != want {
			t.Errorf("normalizeTeamDomain(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLoadErrors(t *testing.T) {
	tests := map[string]struct {
		env  map[string]string
		want string
	}{
		"missing access settings": {map[string]string{}, "FAMILYHUB_CF_ACCESS_TEAM_DOMAIN"},
		"unknown mode":            {map[string]string{"FAMILYHUB_AUTH_MODE": "none"}, "FAMILYHUB_AUTH_MODE"},
		"dev without email":       {map[string]string{"FAMILYHUB_AUTH_MODE": "dev"}, "FAMILYHUB_DEV_USER_EMAIL"},
		"bad log level":           {map[string]string{"FAMILYHUB_AUTH_MODE": "dev", "FAMILYHUB_DEV_USER_EMAIL": "a@b.c", "FAMILYHUB_LOG_LEVEL": "loud"}, "FAMILYHUB_LOG_LEVEL"},
		"google without key":      {map[string]string{"FAMILYHUB_AUTH_MODE": "dev", "FAMILYHUB_DEV_USER_EMAIL": "a@b.c", "FAMILYHUB_PLACES": "google"}, "FAMILYHUB_GOOGLE_PLACES_KEY"},
		"no backups kept":         {map[string]string{"FAMILYHUB_AUTH_MODE": "dev", "FAMILYHUB_DEV_USER_EMAIL": "a@b.c", "FAMILYHUB_BACKUP_KEEP": "0"}, "FAMILYHUB_BACKUP_KEEP"},
		"unknown places":          {map[string]string{"FAMILYHUB_AUTH_MODE": "dev", "FAMILYHUB_DEV_USER_EMAIL": "a@b.c", "FAMILYHUB_PLACES": "bing"}, "FAMILYHUB_PLACES"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := Load(env(tc.env))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want mention of %s", err, tc.want)
			}
		})
	}
}

func TestPlacesProviderDefaults(t *testing.T) {
	base := map[string]string{"FAMILYHUB_AUTH_MODE": "dev", "FAMILYHUB_DEV_USER_EMAIL": "a@b.c"}
	with := func(extra map[string]string) Places {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for k, v := range extra {
			m[k] = v
		}
		cfg, err := Load(env(m))
		if err != nil {
			t.Fatal(err)
		}
		return cfg.Places
	}
	if p := with(nil); p.Provider != "osm" || p.PhotonURL != "https://photon.komoot.io" {
		t.Errorf("default: %+v", p)
	}
	if p := with(map[string]string{"FAMILYHUB_GOOGLE_PLACES_KEY": "k"}); p.Provider != "google" {
		t.Errorf("with a key: %+v", p)
	}
	if p := with(map[string]string{"FAMILYHUB_GOOGLE_PLACES_KEY": "k", "FAMILYHUB_PLACES": "off"}); p.Provider != "off" {
		t.Errorf("forced off: %+v", p)
	}
}
