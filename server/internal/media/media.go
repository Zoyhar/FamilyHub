// Package media stores photo files on disk, two JPEGs per photo: the full image and its thumbnail.
package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// ErrNotFound means the file is missing on disk.
var ErrNotFound = errors.New("media: not found")

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// Dir keeps files under root/<first two characters of the key>/.
type Dir struct {
	root string
}

func Open(root string) (*Dir, error) {
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, fmt.Errorf("create media dir: %w", err)
	}
	return &Dir{root: root}, nil
}

func (d *Dir) path(key string, thumb bool) (string, error) {
	if !keyPattern.MatchString(key) {
		return "", fmt.Errorf("media: invalid key %q", key)
	}
	name := key + ".jpg"
	if thumb {
		name = key + ".thumb.jpg"
	}
	return filepath.Join(d.root, key[:2], name), nil
}

// IsJPEG reports whether data starts like a JPEG file.
func IsJPEG(data []byte) bool {
	return bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF})
}

// Put writes both files of a photo atomically, so a reader never sees a partial file.
func (d *Dir) Put(key string, full, thumb []byte) error {
	for _, f := range []struct {
		thumb bool
		data  []byte
	}{{false, full}, {true, thumb}} {
		p, err := d.path(key, f.thumb)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			return err
		}
		tmp, err := os.CreateTemp(filepath.Dir(p), ".upload-*")
		if err != nil {
			return err
		}
		_, err = tmp.Write(f.data)
		if err == nil {
			err = tmp.Sync()
		}
		if cerr := tmp.Close(); err == nil {
			err = cerr
		}
		if err == nil {
			err = os.Rename(tmp.Name(), p)
		}
		if err != nil {
			// Best effort: the temp file is garbage either way.
			_ = os.Remove(tmp.Name())
			return fmt.Errorf("store photo: %w", err)
		}
	}
	return nil
}

// Get opens the full image or the thumbnail; the caller closes it.
func (d *Dir) Get(key string, thumb bool) (*os.File, int64, error) {
	p, err := d.path(key, thumb)
	if err != nil {
		return nil, 0, ErrNotFound
	}
	f, err := os.Open(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, info.Size(), nil
}

// Remove deletes both files of a photo; missing files are fine.
func (d *Dir) Remove(key string) error {
	var errs []error
	for _, thumb := range []bool{false, true} {
		p, err := d.path(key, thumb)
		if err != nil {
			return err
		}
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Trash hands out keys of deleted photos, forgetting them as it does.
type Trash interface {
	TakeMediaTrash(ctx context.Context, limit int) ([]string, error)
}

// Sweep removes the files of deleted photos now and then every interval, until ctx ends.
func (d *Dir) Sweep(ctx context.Context, trash Trash, interval time.Duration, log *slog.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		d.empty(ctx, trash, log)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (d *Dir) empty(ctx context.Context, trash Trash, log *slog.Logger) {
	for {
		keys, err := trash.TakeMediaTrash(ctx, 100)
		if err != nil {
			if ctx.Err() == nil {
				log.Error("media sweep", "err", err)
			}
			return
		}
		for _, k := range keys {
			if err := d.Remove(k); err != nil {
				log.Warn("media sweep: file left behind", "key", k, "err", err)
			}
		}
		if len(keys) < 100 {
			return
		}
	}
}
