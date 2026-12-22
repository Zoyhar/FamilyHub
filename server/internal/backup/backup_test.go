package backup

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/media"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

type home struct {
	*Backups
	t      *testing.T
	data   string
	s      *store.Store
	photos *media.Dir
}

func newHome(t *testing.T, keep int) *home {
	t.Helper()
	h := &home{t: t, data: t.TempDir()}
	h.Backups = New(filepath.Join(h.data, "backups"), filepath.Join(h.data, "familyhub.db"), filepath.Join(h.data, "media"), keep, slog.New(slog.DiscardHandler))
	h.open()
	h.ok(h.s.Ping(context.Background()))
	return h
}

func (h *home) open() {
	h.t.Helper()
	var err error
	h.s, err = store.Open(context.Background(), h.database)
	h.ok(err)
	h.t.Cleanup(func() { h.s.Close() })
	h.photos, err = media.Open(h.media)
	h.ok(err)
}

func (h *home) ok(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatal(err)
	}
}

func (h *home) at(v string) {
	h.t.Helper()
	at, err := time.ParseInLocation("2006-01-02T15:04", v, time.Local)
	h.ok(err)
	h.now = func() time.Time { return at }
}

func (h *home) create(at, kind string) string {
	h.t.Helper()
	h.at(at)
	name, err := h.Create(context.Background(), kind)
	h.ok(err)
	return name
}

func (h *home) households() []string {
	h.t.Helper()
	u, err := h.s.SignIn(context.Background(), "alice@example.com")
	h.ok(err)
	list, err := h.s.ListHouseholds(context.Background(), u.ID)
	h.ok(err)
	names := []string{}
	for _, v := range list {
		names = append(names, v.Name)
	}
	return names
}

func (h *home) addHousehold(name string) {
	h.t.Helper()
	u, err := h.s.SignIn(context.Background(), "alice@example.com")
	h.ok(err)
	_, err = h.s.CreateHousehold(context.Background(), u.ID, name)
	h.ok(err)
}

// addPhoto puts a photo on a new to-do, files included.
func (h *home) addPhoto(key string) {
	h.t.Helper()
	ctx := context.Background()
	u, err := h.s.SignIn(ctx, "alice@example.com")
	h.ok(err)
	kind, title, text, pos := store.ListTodo, "List", "Item", "a"
	list, item := "list-"+key, "item-"+key
	_, err = h.s.Sync(ctx, u.ID, store.SyncInput{Mutations: []store.Mutation{
		{ID: "m-list-" + key, Type: store.MutationCreateList, TargetID: list, Kind: kind, Title: &title},
		{ID: "m-item-" + key, Type: store.MutationCreateItem, TargetID: item, ListID: list, Text: &text, Position: &pos},
	}})
	h.ok(err)
	h.ok(h.photos.Put(key, []byte("full"), []byte("thumb")))
	_, err = h.s.AddPhoto(ctx, u.ID, store.PhotoInput{ID: key, ItemID: item, Width: 1, Height: 1})
	h.ok(err)
}

func (h *home) has(key string) bool {
	f, _, err := h.photos.Get(key, false)
	if err == nil {
		f.Close()
	}
	return err == nil
}

func TestBackupAndRestore(t *testing.T) {
	h := newHome(t, 14)
	ctx := context.Background()
	h.addHousehold("Before")
	h.addPhoto("photo-one")
	h.addPhoto("photo-two")
	name := h.create("2027-03-01T03:00", Daily) // while the app has the database open

	h.addHousehold("After")
	h.addPhoto("photo-new")
	h.ok(h.photos.Remove("photo-one"))
	h.at("2027-03-01T10:00")
	if _, err := h.Restore(ctx, name); !errors.Is(err, store.ErrInUse) {
		t.Fatalf("restored under a running app: %v", err)
	}
	if got := h.households(); len(got) != 2 {
		t.Fatalf("the refused restore changed something: %v", got)
	}

	h.ok(h.s.Close())
	replaced, err := h.Restore(ctx, "latest")
	h.ok(err)
	h.open()
	if got := h.households(); !slices.Equal(got, []string{"Before"}) {
		t.Errorf("restored %v", got)
	}
	if !h.has("photo-one") || !h.has("photo-two") {
		t.Error("a photo is missing")
	}
	h.ok(store.CheckFile(ctx, filepath.Join(replaced, "familyhub.db")))
	h.ok(h.s.Close())

	// The whole data folder is lost, or the database is damaged.
	h.ok(os.RemoveAll(h.media))
	h.ok(os.WriteFile(h.database, []byte(strings.Repeat("not a database ", 100)), 0o600))
	h.at("2027-03-01T11:00")
	_, err = h.Restore(ctx, name)
	h.ok(err)
	h.open()
	if got := h.households(); !slices.Equal(got, []string{"Before"}) || !h.has("photo-one") {
		t.Errorf("after damage: %v", got)
	}

	for _, f := range []string{"2027-03-01_03-00-00_daily.db", "media/ph/photo-one.jpg"} {
		info, err := os.Stat(filepath.Join(h.dir, f))
		h.ok(err)
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%s can be read by others: %v", f, info.Mode())
		}
	}
}

func TestRestoreRefuses(t *testing.T) {
	h := newHome(t, 14)
	h.addHousehold("Home")
	name := h.create("2027-03-01T03:00", Daily)
	h.ok(h.s.Close())
	h.ok(os.WriteFile(filepath.Join(h.dir, "2027-03-02_03-00-00_daily.db"), []byte("damaged"), 0o600))
	for _, bad := range []string{"", "nope", "../familyhub.db", "2027-03-02_03-00-00_daily.db", "latest"} {
		if _, err := h.Restore(context.Background(), bad); err == nil {
			t.Errorf("%q was restored", bad)
		}
	}
	h.open()
	if got := h.households(); !slices.Equal(got, []string{"Home"}) {
		t.Errorf("a refused restore changed the data: %v (%s)", got, name)
	}
}

func TestOldBackupsGo(t *testing.T) {
	h := newHome(t, 3)
	h.ok(h.photos.Put("photo-one", []byte("full"), []byte("thumb")))
	first := h.create("2027-03-01T03:00", Daily)
	h.ok(h.photos.Remove("photo-one"))
	kept := filepath.Join(h.dir, "media", "ph", "photo-one.jpg")
	for _, day := range []string{"02", "03"} {
		h.create("2027-03-"+day+"T03:00", Daily)
	}
	upgrade := h.create("2027-03-03T12:00", BeforeUpgrade)
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("a photo %s refers to is gone: %v", first, err)
	}
	for _, day := range []string{"04", "05", "06", "07", "08"} {
		h.create("2027-03-"+day+"T03:00", Daily)
	}
	names, err := h.List()
	h.ok(err)
	if want := []string{upgrade, "2027-03-06_03-00-00_daily.db", "2027-03-07_03-00-00_daily.db", "2027-03-08_03-00-00_daily.db"}; !slices.Equal(names, want) {
		t.Errorf("kept %v", names)
	}
	if _, err := os.Stat(kept); err == nil {
		t.Error("a photo no backup refers to is still there")
	}
}

func TestWhenABackupIsDue(t *testing.T) {
	h := newHome(t, 3)
	check := func(at string, want bool) {
		t.Helper()
		h.at(at)
		if due, err := h.due(); err != nil || due != want {
			t.Errorf("at %s: %v %v", at, due, err)
		}
	}
	check("2027-03-01T02:59", false)
	check("2027-03-01T03:00", true)
	check("2027-03-01T18:00", true) // the NAS was off at night
	h.create("2027-03-01T18:00", Manual)
	check("2027-03-01T18:01", true)
	h.create("2027-03-01T18:02", Daily)
	check("2027-03-01T18:03", false)
	check("2027-03-02T02:00", false)
	check("2027-03-02T04:00", true)
}

func TestFailedBackupLeavesNothing(t *testing.T) {
	h := newHome(t, 3)
	h.ok(h.s.Close())
	h.ok(os.WriteFile(h.database, []byte("damaged"), 0o600))
	h.at("2027-03-01T03:00")
	if _, err := h.Create(context.Background(), Daily); err == nil {
		t.Fatal("no error")
	}
	entries, err := os.ReadDir(h.dir)
	h.ok(err)
	if len(entries) > 0 {
		t.Errorf("left %v", entries)
	}
}

func TestPhotosThatCannotBeCopied(t *testing.T) {
	h := newHome(t, 2)
	h.addPhoto("photo-one")
	// A file where the folder of the copies should be.
	h.ok(os.MkdirAll(h.dir, 0o700))
	blocker := filepath.Join(h.dir, "media")
	h.ok(os.WriteFile(blocker, nil, 0o600))
	future := time.Now().AddDate(20, 0, 0) // or it would be cleaned up as an old photo
	h.ok(os.Chtimes(blocker, future, future))
	for _, day := range []string{"01", "02", "03", "04"} {
		h.at("2027-03-" + day + "T03:00")
		if _, err := h.Create(context.Background(), Daily); err == nil {
			t.Fatal("no error")
		}
	}
	if names, err := h.List(); err != nil || len(names) != 2 {
		t.Errorf("the database is still backed up, and old backups go: %v %v", names, err)
	}
}

func TestWrongClock(t *testing.T) {
	h := newHome(t, 2)
	h.addPhoto("photo-one")
	h.create("2099-01-01T03:00", Daily)
	good := h.create("2027-03-01T03:00", Daily)
	h.create("2027-03-02T03:00", Manual)
	last := h.create("2027-03-02T04:00", Daily)
	h.at("1970-01-01T05:00")
	if _, err := h.Create(context.Background(), Daily); err == nil {
		t.Error("a backup dated 1970 was made")
	}
	h.at("2027-03-02T05:00")
	names, err := h.List()
	h.ok(err)
	if !slices.Contains(names, good) || !slices.Contains(names, last) {
		t.Errorf("good backups went: %v", names)
	}
	h.ok(h.s.Close())
	h.ok(os.WriteFile(filepath.Join(h.dir, "2099-01-01_03-00-00_daily.db"), []byte("would fail"), 0o600))
	if _, err := h.Restore(context.Background(), "latest"); err != nil {
		t.Errorf("latest isn't the one of today: %v", err)
	}
}

func TestInterruptedBackupsAreCleanedUp(t *testing.T) {
	h := newHome(t, 2)
	h.create("2027-03-01T03:00", Daily)
	old, running := filepath.Join(h.dir, "2027-02-01_03-00-00_daily.db.part"), filepath.Join(h.dir, "2027-03-02_02-59-00_manual.db.part")
	for path, at := range map[string]string{old: "2027-02-01", running: "2027-03-02"} {
		h.ok(os.WriteFile(path, nil, 0o600))
		when, err := time.ParseInLocation("2006-01-02", at, time.Local)
		h.ok(err)
		h.ok(os.Chtimes(path, when, when))
	}
	h.create("2027-03-02T03:00", Daily)
	if _, err := os.Stat(old); err == nil {
		t.Error("the leftover of an interrupted backup stays")
	}
	if _, err := os.Stat(running); err != nil {
		t.Error("removed the file of a backup under way")
	}
}
