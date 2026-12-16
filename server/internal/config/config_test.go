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
	if cfg.ListenAddr != ":8080" || cfg.DatabasePath() != "/data/familyhub.db" {
		t.Errorf("defaults not applied: %+v", cfg)
	}
}

func TestNormalizeTeamDomain(t *testing.T) {
	for in, want := range map[string]string{
		"thelen":                                 "https://thelen.cloudflareaccess.com",
		"thelen.cloudflareaccess.com":            "https://thelen.cloudflareaccess.com",
		"https://thelen.cloudflareaccess.com/":   "https://thelen.cloudflareaccess.com",
		"https://login.thelen-family.be":         "https://login.thelen-family.be",
		"":                                       "",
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
