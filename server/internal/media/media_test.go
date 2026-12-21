package media

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
)

func TestPutGetRemove(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const key = "0193b5a2-photo-1"
	if err := d.Put(key, []byte("full"), []byte("thumb")); err != nil {
		t.Fatal(err)
	}
	for thumb, want := range map[bool]string{false: "full", true: "thumb"} {
		f, size, err := d.Get(key, thumb)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(f)
		f.Close()
		if string(got) != want || size != int64(len(want)) {
			t.Errorf("thumb=%v: got %q (%d bytes)", thumb, got, size)
		}
	}
	if err := d.Remove(key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Get(key, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("after remove: %v", err)
	}
	if err := d.Remove(key); err != nil {
		t.Errorf("removing twice: %v", err)
	}
}

func TestKeysCantEscapeTheRoot(t *testing.T) {
	d, _ := Open(t.TempDir())
	for _, key := range []string{"../../etc/passwd", "short", "a/b/c/d/e/f"} {
		if err := d.Put(key, []byte("x"), []byte("x")); err == nil {
			t.Errorf("Put(%q) accepted", key)
		}
		if _, _, err := d.Get(key, false); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) = %v", key, err)
		}
	}
}

type fakeTrash struct{ keys []string }

func (f *fakeTrash) TakeMediaTrash(_ context.Context, limit int) ([]string, error) {
	n := min(limit, len(f.keys))
	out := f.keys[:n]
	f.keys = f.keys[n:]
	return out, nil
}

func TestSweepEmptiesTheTrash(t *testing.T) {
	d, _ := Open(t.TempDir())
	trash := &fakeTrash{}
	for i := range 150 {
		key := "photo-key-" + string(rune('a'+i%26)) + string(rune('a'+i/26))
		if err := d.Put(key, []byte("f"), []byte("t")); err != nil {
			t.Fatal(err)
		}
		trash.keys = append(trash.keys, key)
	}
	keys := append([]string(nil), trash.keys...)
	d.empty(context.Background(), trash, slog.New(slog.DiscardHandler))
	for _, k := range keys {
		if _, _, err := d.Get(k, true); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s still there: %v", k, err)
		}
	}
}

func TestIsJPEG(t *testing.T) {
	if !IsJPEG([]byte{0xFF, 0xD8, 0xFF, 0xE0}) || IsJPEG([]byte("GIF89a")) || IsJPEG(nil) {
		t.Error("IsJPEG")
	}
}
