package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/auth"
	"github.com/Zoyhar/FamilyHub/server/internal/config"
	"github.com/Zoyhar/FamilyHub/server/internal/media"
	"github.com/Zoyhar/FamilyHub/server/internal/notify"
	"github.com/Zoyhar/FamilyHub/server/internal/places"
	"github.com/Zoyhar/FamilyHub/server/internal/server"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
	"github.com/Zoyhar/FamilyHub/server/internal/webpush"
	"github.com/Zoyhar/FamilyHub/server/internal/webui"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const (
	mediaSweepInterval = 10 * time.Minute
	notifyInterval     = 20 * time.Second

	// pushContact tells push services who runs the software sending to them; Apple requires a valid address.
	pushContact = "https://github.com/Zoyhar/FamilyHub"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		err = healthcheck(ctx, os.Getenv)
	} else {
		err = run(ctx, os.Getenv)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "familyhub:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, getenv func(string) string) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(cfg)
	slog.SetDefault(logger)

	st, err := store.Open(ctx, cfg.DatabasePath())
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer st.Close()

	photos, err := media.Open(cfg.MediaDir())
	if err != nil {
		return err
	}
	go photos.Sweep(ctx, st, mediaSweepInterval, logger)

	pushKey, err := st.ServerKey(ctx, "push", webpush.NewKey)
	if err != nil {
		return fmt.Errorf("push key: %w", err)
	}
	sender, err := webpush.NewSender(pushKey, pushContact)
	if err != nil {
		return err
	}
	notifier := notify.New(st, sender, logger)
	go notifier.Run(ctx, notifyInterval)

	var authn auth.Authenticator
	switch cfg.Auth.Mode {
	case config.AuthModeDev:
		logger.Warn("DEV AUTH MODE: every request is trusted as " + cfg.Auth.DevEmail + "; never expose this instance")
		authn = auth.Dev{Email: cfg.Auth.DevEmail}
	default:
		authn = auth.NewCloudflareAccess(ctx, cfg.Auth.TeamDomain, cfg.Auth.Audience)
	}

	srv := &http.Server{
		Addr: cfg.ListenAddr,
		Handler: server.New(server.Options{
			Version:       version,
			Logger:        logger,
			Store:         st,
			Media:         photos,
			Places:        placesProvider(cfg.Places),
			Notifier:      notifier,
			Authenticator: authn,
			WebUI:         webui.Embedded(),
		}),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	errc := make(chan error, 1)
	go func() {
		logger.Info("listening", "addr", cfg.ListenAddr, "version", version, "auth", cfg.Auth.Mode, "places", cfg.Places.Provider)
		errc <- srv.ListenAndServe()
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// healthcheck lets the distroless image (no curl, no shell) run a Docker HEALTHCHECK.
func healthcheck(ctx context.Context, getenv func(string) string) error {
	addr := getenv("FAMILYHUB_LISTEN_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+port+"/api/v1/healthz", nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("health endpoint returned %d", res.StatusCode)
	}
	return nil
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.LogFormat == "text" {
		return slog.New(slog.NewTextHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, opts))
}

func placesProvider(c config.Places) places.Provider {
	switch c.Provider {
	case "google":
		return places.NewGoogle(c.GoogleKey)
	case "osm":
		return places.NewPhoton(c.PhotonURL, version)
	}
	return nil
}
