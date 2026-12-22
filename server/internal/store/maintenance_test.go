package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

// A device that kept changes the backup doesn't have must take over what the restored server says.
func TestDevicesFollowARestoredDatabase(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	cal := f.newCalendar(t, f.alice)
	list, event := id.New(), f.newEvent(t, f.alice, cal, withTitle("Old"), at("2027-03-20T15:00", "2027-03-20T16:00"))
	f.syncApplied(t, f.alice, mut(MutationCreateList, list, ofKind(ListTodo), withTitle("Old")))
	copyPath := filepath.Join(t.TempDir(), "copy.db")
	if err := SnapshotFile(ctx, f.path(t), copyPath); err != nil {
		t.Fatal(err)
	}

	f.syncApplied(t, f.alice, mut(MutationUpdateList, list, withTitle("New")), mut(MutationUpdateEvent, event, withTitle("New")))
	seen := f.sync(t, f.alice, nil)
	lists, calendars := knownFrom(seen), knownCalendars(seen)

	for range 2 { // restoring the same backup again must work too
		again := filepath.Join(t.TempDir(), "restored.db")
		if err := SnapshotFile(ctx, copyPath, again); err != nil {
			t.Fatal(err)
		}
		restored := must[*Store](t)(Open(ctx, again))
		if err := restored.ForgetDevices(ctx); err != nil {
			t.Fatal(err)
		}
		res := must[SyncResult](t)(restored.Sync(ctx, f.alice.ID, SyncInput{Lists: lists, Calendars: calendars}))
		l, c := findList(res, list), findCalendar(res, cal)
		if l == nil || l.Title != "Old" || c == nil || !c.Full || len(c.Events) != 1 || c.Events[0].Title != "Old" {
			t.Fatalf("list %+v, calendar %+v", l, c)
		}
		if l.Version <= lists[0].Version {
			t.Errorf("version %d after %d", l.Version, lists[0].Version)
		}
		restored.Close()
	}
}

func (f *family) path(t *testing.T) string {
	t.Helper()
	var seq int
	var name, path string
	if err := f.s.db.QueryRow(`PRAGMA database_list`).Scan(&seq, &name, &path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNeedsUpgrade(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	path := f.path(t)
	check := func(path string, want bool) {
		t.Helper()
		if got, err := NeedsUpgrade(ctx, path); err != nil || got != want {
			t.Errorf("%v %v, want %v", got, err, want)
		}
	}
	check(filepath.Join(t.TempDir(), "none.db"), false)
	check(path, false)
	if _, err := f.s.db.Exec(`DELETE FROM schema_migrations WHERE version = (SELECT MAX(version) FROM schema_migrations)`); err != nil {
		t.Fatal(err)
	}
	check(path, true)
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	f := newFamily(t)
	path := f.path(t)
	if _, err := f.s.db.Exec(`INSERT INTO schema_migrations (version, applied_at) VALUES (9999, 'x')`); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(context.Background(), path); err == nil {
		s.Close()
		t.Error("opened a database made by a newer version")
	}
}

func TestDatabaseIsPrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	s := must[*Store](t)(Open(context.Background(), path))
	defer s.Close()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if info := must[os.FileInfo](t)(os.Stat(path + suffix)); info.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v", suffix, info.Mode())
		}
	}
}
