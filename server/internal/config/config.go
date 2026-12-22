// Package config loads runtime settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	AuthModeCloudflareAccess = "cf-access"
	AuthModeDev              = "dev"
)

type Config struct {
	ListenAddr string
	DataDir    string
	LogLevel   slog.Level
	LogFormat  string
	Auth       Auth
	Places     Places
	Backup     Backup
}

// Backup is off when Dir is empty.
type Backup struct {
	Dir  string
	Keep int // daily backups
}

// Places configures the address search for event locations.
type Places struct {
	// Provider is "google" (needs GoogleKey), "osm" (OpenStreetMap through Photon) or "off".
	Provider  string
	GoogleKey string
	PhotonURL string
}

type Auth struct {
	Mode string
	// TeamDomain is the Access issuer, e.g. https://example.cloudflareaccess.com.
	TeamDomain string
	// Audience is the Application Audience (AUD) tag of the Access application.
	Audience string
	// DevEmail is the identity used in dev mode.
	DevEmail string
}

func (c Config) DatabasePath() string {
	return filepath.Join(c.DataDir, "familyhub.db")
}

func (c Config) MediaDir() string {
	return filepath.Join(c.DataDir, "media")
}

// Load reads the configuration through getenv so tests can inject values.
func Load(getenv func(string) string) (Config, error) {
	get := func(key, fallback string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return fallback
	}

	cfg := Config{
		ListenAddr: get("FAMILYHUB_LISTEN_ADDR", ":8080"),
		DataDir:    get("FAMILYHUB_DATA_DIR", "/data"),
		LogFormat:  get("FAMILYHUB_LOG_FORMAT", "json"),
		Auth: Auth{
			Mode:       get("FAMILYHUB_AUTH_MODE", AuthModeCloudflareAccess),
			TeamDomain: normalizeTeamDomain(get("FAMILYHUB_CF_ACCESS_TEAM_DOMAIN", "")),
			Audience:   get("FAMILYHUB_CF_ACCESS_AUD", ""),
			DevEmail:   strings.ToLower(get("FAMILYHUB_DEV_USER_EMAIL", "")),
		},
		Places: Places{
			GoogleKey: get("FAMILYHUB_GOOGLE_PLACES_KEY", ""),
			PhotonURL: get("FAMILYHUB_PHOTON_URL", "https://photon.komoot.io"),
		},
	}
	cfg.Backup.Dir = get("FAMILYHUB_BACKUP_DIR", filepath.Join(cfg.DataDir, "backups"))
	if cfg.Backup.Dir == "off" {
		cfg.Backup.Dir = ""
	}
	// Google when a key is set, OpenStreetMap otherwise; FAMILYHUB_PLACES overrides.
	cfg.Places.Provider = "osm"
	if cfg.Places.GoogleKey != "" {
		cfg.Places.Provider = "google"
	}
	cfg.Places.Provider = get("FAMILYHUB_PLACES", cfg.Places.Provider)

	var errs []error
	keep, err := strconv.Atoi(get("FAMILYHUB_BACKUP_KEEP", "14"))
	if err != nil || keep < 1 {
		errs = append(errs, errors.New("FAMILYHUB_BACKUP_KEEP must be a number of days, 1 or more"))
	}
	cfg.Backup.Keep = keep
	if err := cfg.LogLevel.UnmarshalText([]byte(get("FAMILYHUB_LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("FAMILYHUB_LOG_LEVEL: %w", err))
	}
	if cfg.LogFormat != "json" && cfg.LogFormat != "text" {
		errs = append(errs, fmt.Errorf("FAMILYHUB_LOG_FORMAT must be json or text, got %q", cfg.LogFormat))
	}

	switch cfg.Places.Provider {
	case "osm", "off":
	case "google":
		if cfg.Places.GoogleKey == "" {
			errs = append(errs, errors.New("FAMILYHUB_PLACES=google needs FAMILYHUB_GOOGLE_PLACES_KEY"))
		}
	default:
		errs = append(errs, fmt.Errorf("FAMILYHUB_PLACES must be google, osm or off, got %q", cfg.Places.Provider))
	}

	switch cfg.Auth.Mode {
	case AuthModeCloudflareAccess:
		if cfg.Auth.TeamDomain == "" {
			errs = append(errs, errors.New("FAMILYHUB_CF_ACCESS_TEAM_DOMAIN is required in cf-access mode"))
		}
		if cfg.Auth.Audience == "" {
			errs = append(errs, errors.New("FAMILYHUB_CF_ACCESS_AUD is required in cf-access mode"))
		}
	case AuthModeDev:
		if _, err := mail.ParseAddress(cfg.Auth.DevEmail); err != nil {
			errs = append(errs, errors.New("FAMILYHUB_DEV_USER_EMAIL must be a valid email in dev mode"))
		}
	default:
		errs = append(errs, fmt.Errorf("FAMILYHUB_AUTH_MODE must be %q or %q, got %q",
			AuthModeCloudflareAccess, AuthModeDev, cfg.Auth.Mode))
	}

	return cfg, errors.Join(errs...)
}

// normalizeTeamDomain accepts "team", "team.cloudflareaccess.com" or a full URL.
func normalizeTeamDomain(v string) string {
	if v == "" {
		return ""
	}
	v = strings.TrimSuffix(v, "/")
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	if !strings.Contains(v, ".") {
		v += ".cloudflareaccess.com"
	}
	return "https://" + v
}
