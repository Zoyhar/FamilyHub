// Package backup keeps copies of the database and photos, and puts them back.
//
// The folder holds one file per backup, and media/, a copy of the photos shared by all of them: photos never
// change once stored, and one that was deleted stays there for as long as a backup refers to it.
package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

const (
	Daily         = "daily"
	Manual        = "manual"
	BeforeUpgrade = "before-upgrade"

	nightHour  = 3 // local time
	keepOthers = 5
	// Photos are copied after the database, or not at all before an upgrade: be generous when removing them.
	mediaMargin = 48 * time.Hour

	// Names sort by age.
	stampLayout = "2006-01-02_15-04-05"
	extension   = ".db"
	mediaFolder = "media"
)

type Backups struct {
	dir, database, media string
	keep                 int
	log                  *slog.Logger
	now                  func() time.Time // local time
}

// New describes backups in dir of the database file and photo folder; keep is the number of daily ones.
func New(dir, database, media string, keep int, log *slog.Logger) *Backups {
	return &Backups{dir: dir, database: database, media: media, keep: keep, log: log, now: time.Now}
}

// Run makes a backup every night, or as soon as it can when the server was off, until ctx ends.
func (b *Backups) Run(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		due, err := b.due()
		if err == nil && due {
			_, err = b.Create(ctx, Daily)
		}
		if err != nil && ctx.Err() == nil {
			b.log.ErrorContext(ctx, "backup failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (b *Backups) due() (bool, error) {
	now := b.now()
	if now.Hour() < nightHour {
		return false, nil
	}
	names, err := b.List()
	if err != nil {
		return false, err
	}
	today := now.Format(time.DateOnly)
	return !slices.ContainsFunc(names, func(n string) bool { return strings.HasPrefix(n, today) && kindOf(n) == Daily }), nil
}

// List returns the names of the backups, oldest first.
func (b *Backups) List() ([]string, error) {
	entries, err := os.ReadDir(b.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries { // sorted by name
		if _, err := takenAt(e.Name()); err == nil && !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

func takenAt(name string) (time.Time, error) {
	stamp, ok := strings.CutSuffix(name, extension)
	if !ok || len(stamp) <= len(stampLayout) || stamp[len(stampLayout)] != '_' {
		return time.Time{}, fmt.Errorf("%q is not a backup", name)
	}
	return time.ParseInLocation(stampLayout, stamp[:len(stampLayout)], time.Local)
}

func kindOf(name string) string {
	return strings.TrimSuffix(name[len(stampLayout)+1:], extension)
}

// Create makes a backup, checks that it can be read and removes those too old. Before an upgrade the photos are
// left out, to start quickly: an upgrade doesn't touch them.
func (b *Backups) Create(ctx context.Context, kind string) (string, error) {
	start := b.now()
	// Private: it holds everything the family wrote.
	if err := os.MkdirAll(b.dir, 0o700); err != nil {
		return "", err
	}
	name := start.Format(stampLayout) + "_" + kind + extension
	target := filepath.Join(b.dir, name)
	part := target + ".part"
	if err := os.Remove(part); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if err := b.snapshot(ctx, part, target); err != nil {
		// Best effort: a partial file is never listed as a backup.
		_ = os.Remove(part)
		return "", fmt.Errorf("back up the database: %w", err)
	}

	photos := 0
	if kind != BeforeUpgrade {
		var err error
		if photos, err = b.copyMedia(ctx, start); err != nil {
			return "", fmt.Errorf("back up photos: %w", err)
		}
	}
	if err := b.prune(); err != nil {
		return "", fmt.Errorf("remove old backups: %w", err)
	}
	b.log.InfoContext(ctx, "backup made", "name", name, "newPhotoFiles", photos, "duration", b.now().Sub(start))
	return name, nil
}

func (b *Backups) snapshot(ctx context.Context, part, target string) error {
	if err := store.SnapshotFile(ctx, b.database, part); err != nil {
		return err
	}
	if err := store.CheckFile(ctx, part); err != nil {
		return err
	}
	if err := os.Chmod(part, 0o600); err != nil {
		return err
	}
	f, err := os.OpenFile(part, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(part, target)
}

// copyMedia copies new photos and marks all current ones as seen now; it returns how many files were new.
func (b *Backups) copyMedia(ctx context.Context, now time.Time) (int, error) {
	copied := 0
	err := eachFile(ctx, b.media, func(rel string, size int64) error {
		target := filepath.Join(b.dir, mediaFolder, rel)
		fresh, err := copyMissing(filepath.Join(b.media, rel), target, size)
		if errors.Is(err, fs.ErrNotExist) {
			return nil // deleted meanwhile
		}
		if err != nil {
			return err
		}
		if fresh {
			copied++
		}
		return os.Chtimes(target, now, now)
	})
	return copied, err
}

// prune keeps the latest backups of each sort, and the photos any of them may refer to.
func (b *Backups) prune() error {
	names, err := b.List()
	if err != nil {
		return err
	}
	slices.Reverse(names)
	daily, others := 0, 0
	oldest := b.now()
	for _, n := range names {
		count, limit := &others, keepOthers
		if kindOf(n) == Daily {
			count, limit = &daily, b.keep
		}
		if *count++; *count > limit {
			if err := os.Remove(filepath.Join(b.dir, n)); err != nil {
				return err
			}
			continue
		}
		if at, err := takenAt(n); err == nil && at.Before(oldest) {
			oldest = at
		}
	}
	root := filepath.Join(b.dir, mediaFolder)
	return eachFile(context.Background(), root, func(rel string, _ int64) error {
		p := filepath.Join(root, rel)
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if info.ModTime().Before(oldest.Add(-mediaMargin)) {
			return os.Remove(p)
		}
		return nil
	})
}

// Restore puts a backup back: a name from List, or "latest". The database it replaces is moved aside, to the
// folder it returns, "" if there was none. FamilyHub must be stopped.
func (b *Backups) Restore(ctx context.Context, name string) (replaced string, err error) {
	names, err := b.List()
	if err != nil {
		return "", err
	}
	if name == "latest" && len(names) > 0 {
		name = names[len(names)-1]
	}
	if !slices.Contains(names, name) {
		return "", fmt.Errorf("no backup named %q in %s", name, b.dir)
	}
	source := filepath.Join(b.dir, name)
	if err := store.CheckFile(ctx, source); err != nil {
		return "", fmt.Errorf("backup %s: %w", name, err)
	}
	switch err := store.CheckUnused(ctx, b.database); {
	case errors.Is(err, store.ErrInUse):
		return "", err
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		b.log.WarnContext(ctx, "the current database can't be read, which may be why you restore", "err", err)
	}

	part := b.database + ".restoring"
	for _, f := range databaseFiles(part) {
		if err := os.Remove(f); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
	}
	if err := os.MkdirAll(filepath.Dir(b.database), 0o750); err != nil {
		return "", err
	}
	if err := copyFile(source, part); err != nil {
		return "", err
	}
	if err := prepare(ctx, part); err != nil {
		return "", fmt.Errorf("prepare the restored database: %w", err)
	}
	// Photos first: should this stop halfway, the current database is still in place.
	root := filepath.Join(b.dir, mediaFolder)
	if err := eachFile(ctx, root, func(rel string, size int64) error {
		_, err := copyMissing(filepath.Join(root, rel), filepath.Join(b.media, rel), size)
		return err
	}); err != nil {
		return "", fmt.Errorf("restore photos: %w", err)
	}

	for _, f := range databaseFiles(b.database) {
		if _, err := os.Stat(f); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if replaced == "" {
			replaced = filepath.Join(filepath.Dir(b.database), "replaced_"+b.now().Format(stampLayout))
			if err := os.Mkdir(replaced, 0o700); err != nil {
				return "", err
			}
		}
		if err := os.Rename(f, filepath.Join(replaced, filepath.Base(f))); err != nil {
			return replaced, err
		}
	}
	return replaced, os.Rename(part, b.database)
}

// prepare upgrades a restored database to this version of FamilyHub.
func prepare(ctx context.Context, path string) error {
	s, err := store.Open(ctx, path)
	if err != nil {
		return err
	}
	return errors.Join(s.ForgetDevices(ctx), s.Close())
}

func databaseFiles(path string) []string { return []string{path, path + "-wal", path + "-shm"} }

// eachFile visits the finished files under root, which may not exist, with their path relative to it.
func eachFile(ctx context.Context, root string, visit func(rel string, size int64) error) error {
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !e.Type().IsRegular() || strings.HasPrefix(e.Name(), ".") {
			return nil
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		return visit(rel, info.Size())
	})
	return err
}

// copyMissing copies a photo unless target already has it, and reports whether it did.
func copyMissing(source, target string, size int64) (bool, error) {
	if info, err := os.Stat(target); err == nil && info.Size() == size {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return false, err
	}
	return true, copyFile(source, target)
}

// copyFile writes target in one step, so that it is never seen half written.
func copyFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.CreateTemp(filepath.Dir(target), ".copy-*") // readable by its owner only
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(out.Name(), target)
	}
	if err != nil {
		// Best effort: the temp file is garbage either way.
		_ = os.Remove(out.Name())
	}
	return err
}
