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
	"github.com/Zoyhar/FamilyHub/server/internal/backup"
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
	backupInterval     = time.Hour // how often it looks whether tonight's was made

	// pushContact tells push services who runs the software sending to them; Apple requires a valid address.
	pushContact = "https://github.com/Zoyhar/FamilyHub"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var err error
	switch command, args := command(os.Args[1:]); command {
	case "":
		err = run(ctx, os.Getenv)
	case "healthcheck":
		err = healthcheck(ctx, os.Getenv)
	case "backup":
		err = makeBackup(ctx, os.Getenv)
	case "restore":
		err = restore(ctx, os.Getenv, args)
	default:
		err = fmt.Errorf("unknown command %q: use backup, restore or healthcheck, or none to start the server", command)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "familyhub:", err)
		os.Exit(1)
	}
}

func command(args []string) (string, []string) {
	if len(args) == 0 {
		return "", nil
	}
	return args[0], args[1:]
}

func openBackups(getenv func(string) string) (*backup.Backups, error) {
	cfg, err := config.Load(getenv)
	if err != nil {
		return nil, err
	}
	if cfg.Backup.Dir == "" {
		return nil, errors.New("backups are off: set FAMILYHUB_BACKUP_DIR")
	}
	return backup.New(cfg.Backup.Dir, cfg.DatabasePath(), cfg.MediaDir(), cfg.Backup.Keep, newLogger(cfg)), nil
}

func makeBackup(ctx context.Context, getenv func(string) string) error {
	b, err := openBackups(getenv)
	if err != nil {
		return err
	}
	_, err = b.Create(ctx, backup.Manual)
	return err
}

// restore lists the backups, or puts back the one named.
func restore(ctx context.Context, getenv func(string) string, args []string) error {
	b, err := openBackups(getenv)
	if err != nil {
		return err
	}
	if len(args) != 1 {
		names, err := b.List()
		if err != nil {
			return err
		}
		fmt.Println("Usage: restore <name>, or restore latest. Backups, oldest first:")
		for _, n := range names {
			fmt.Println(" ", n)
		}
		return nil
	}
	replaced, err := b.Restore(ctx, args[0])
	if err != nil {
		return err
	}
	fmt.Println("Restored", args[0])
	if replaced != "" {
		fmt.Println("The previous database is in", replaced)
	}
	return nil
}

func run(ctx context.Context, getenv func(string) string) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return err
	}
	logger := newLogger(cfg)
	slog.SetDefault(logger)

	var backups *backup.Backups
	if cfg.Backup.Dir != "" {
		backups = backup.New(cfg.Backup.Dir, cfg.DatabasePath(), cfg.MediaDir(), cfg.Backup.Keep, logger)
		// A failed backup is loud but doesn't keep the family out of the app.
		if upgrade, err := store.NeedsUpgrade(ctx, cfg.DatabasePath()); err != nil {
			logger.Error("check for an upgrade", "err", err)
		} else if upgrade {
			if _, err := backups.Create(ctx, backup.BeforeUpgrade); err != nil {
				logger.Error("backup before the upgrade failed", "err", err)
			}
		}
	}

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

	if backups != nil {
		go backups.Run(ctx, backupInterval)
	}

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
		// Requests under way may finish: Shutdown below waits for them.
		BaseContext: func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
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
