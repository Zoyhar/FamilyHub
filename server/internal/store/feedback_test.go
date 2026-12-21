package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

func onItem(itemID string) func(*Mutation) { return func(m *Mutation) { m.ItemID = itemID } }

// newItem creates a list owned by u with one item, and returns both ids.
func (f *family) newItem(t *testing.T, u User, kind string, opts ...func(*Mutation)) (string, string) {
	t.Helper()
	listID, itemID := id.New(), id.New()
	f.syncApplied(t, u,
		mut(MutationCreateList, listID, append([]func(*Mutation){ofKind(kind), withTitle("L")}, opts...)...),
		mut(MutationCreateItem, itemID, inList(listID), withText("Item"), withPos("a0")))
	return listID, itemID
}

func (f *family) addPhoto(t *testing.T, u User, itemID string) string {
	t.Helper()
	photoID := id.New()
	if _, err := f.s.AddPhoto(context.Background(), u.ID, PhotoInput{ID: photoID, ItemID: itemID, Width: 800, Height: 600}); err != nil {
		t.Fatal(err)
	}
	return photoID
}

func TestItemComments(t *testing.T) {
	f := newFamily(t)
	listID, itemID := f.newItem(t, f.alice, ListShopping)
	byBob, byGina := id.New(), id.New()
	before := knownFrom(f.sync(t, f.alice, nil))

	f.syncApplied(t, f.bob, mut(MutationAddComment, byBob, onItem(itemID), withText(" Bio si possible ")))
	f.syncApplied(t, f.gina, mut(MutationAddComment, byGina, onItem(itemID), withText("OK")))

	res := f.sync(t, f.alice, before)
	l := findList(res, listID)
	if l == nil || len(l.Comments) != 2 || l.Comments[0].Text != "Bio si possible" || l.Comments[0].AuthorID != f.bob.ID {
		t.Fatalf("alice should get the changed list with both comments: %+v", l)
	}

	tests := []struct {
		name string
		who  User
		m    Mutation
		want string
	}{
		{"author edits", f.bob, mut(MutationEditComment, byBob, withText("Bio")), "applied:"},
		{"others can't edit", f.alice, mut(MutationEditComment, byBob, withText("Non")), "rejected:forbidden"},
		{"empty text", f.bob, mut(MutationEditComment, byBob, withText("  ")), "rejected:invalid_request"},
		{"outsider", f.carol, mut(MutationAddComment, id.New(), onItem(itemID), withText("?")), "rejected:not_found"},
		{"unknown item", f.bob, mut(MutationAddComment, id.New(), onItem(id.New()), withText("?")), "rejected:not_found"},
		{"duplicate id", f.bob, mut(MutationAddComment, byGina, onItem(itemID), withText("?")), "rejected:already_exists"},
		{"member deletes another's", f.bob, mut(MutationDeleteComment, byGina), "rejected:forbidden"},
		{"owner deletes any", f.alice, mut(MutationDeleteComment, byGina), "applied:"},
	}
	for _, tc := range tests {
		if got := codes(f.sync(t, tc.who, nil, tc.m)); got[0] != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got[0], tc.want)
		}
	}
	l = findList(f.sync(t, f.bob, nil), listID)
	if len(l.Comments) != 1 || l.Comments[0].Text != "Bio" || l.Comments[0].EditedAt == nil {
		t.Fatalf("after edits: %+v", l.Comments)
	}
}

// Givers coordinate on a wish list without the recipient seeing it; the recipient's own notes stay visible.
func TestGiftFeedbackIsHiddenFromTheRecipient(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	listID, wish := f.newItem(t, f.bob, ListGift)
	bobsNote, alicesNote := id.New(), id.New()
	f.syncApplied(t, f.bob, mut(MutationAddComment, bobsNote, onItem(wish), withText("Taille M")))
	f.syncApplied(t, f.alice, mut(MutationAddComment, alicesNote, onItem(wish), withText("Je l’achète avec Gina")))
	bobsPhoto, alicesPhoto := f.addPhoto(t, f.bob, wish), f.addPhoto(t, f.alice, wish)

	bob := findList(f.sync(t, f.bob, nil), listID)
	if len(bob.Comments) != 1 || bob.Comments[0].ID != bobsNote || len(bob.Photos) != 1 || bob.Photos[0].ID != bobsPhoto {
		t.Fatalf("bob should only get his own: %+v %+v", bob.Comments, bob.Photos)
	}
	gina := findList(f.sync(t, f.gina, nil), listID)
	if len(gina.Comments) != 2 || len(gina.Photos) != 2 {
		t.Fatalf("givers see everything: %+v %+v", gina.Comments, gina.Photos)
	}

	// Even as the list's owner, bob can't reach what he may not see.
	for _, m := range []Mutation{
		mut(MutationEditComment, alicesNote, withText("x")),
		mut(MutationDeleteComment, alicesNote),
		mut(MutationDeletePhoto, alicesPhoto),
	} {
		if got := codes(f.sync(t, f.bob, nil, m)); got[0] != "rejected:not_found" {
			t.Errorf("%s by recipient: %s", m.Type, got[0])
		}
	}
	if err := f.s.CanSeePhoto(ctx, f.bob.ID, alicesPhoto); !errors.Is(err, ErrNotFound) {
		t.Errorf("recipient downloading a giver's photo: %v", err)
	}
	if err := f.s.CanSeePhoto(ctx, f.gina.ID, bobsPhoto); err != nil {
		t.Errorf("giver downloading the recipient's photo: %v", err)
	}

	// A child's guardians are givers too.
	leoList, leoWish := f.newItem(t, f.alice, ListGift, forRecipient(f.leo.ID))
	f.syncApplied(t, f.gina, mut(MutationAddComment, id.New(), onItem(leoWish), withText("Pour Noël")))
	if l := findList(f.sync(t, f.alice, nil), leoList); len(l.Comments) != 1 {
		t.Fatalf("guardian should see givers' comments: %+v", l.Comments)
	}
}

func TestPhotoUploads(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	_, itemID := f.newItem(t, f.alice, ListShopping)
	in := PhotoInput{ID: id.New(), ItemID: itemID, Width: 2048, Height: 1536}

	if p, err := f.s.CheckPhotoUpload(ctx, f.bob.ID, in); err != nil || p != nil {
		t.Fatalf("new upload: %v %v", p, err)
	}
	stored := must[Photo](t)(f.s.AddPhoto(ctx, f.bob.ID, in))
	if p, err := f.s.CheckPhotoUpload(ctx, f.bob.ID, in); err != nil || p == nil || p.ID != stored.ID {
		t.Fatalf("replay should return the stored photo: %v %v", p, err)
	}
	if again := must[Photo](t)(f.s.AddPhoto(ctx, f.bob.ID, in)); again != stored {
		t.Fatalf("replay changed the photo: %+v vs %+v", again, stored)
	}

	var conflictErr *ConflictError
	var invalidErr *InvalidError
	tests := []struct {
		name  string
		who   User
		in    PhotoInput
		check func(error) bool
	}{
		{"someone else's id", f.gina, in, func(err error) bool { return errors.As(err, &conflictErr) && conflictErr.Code == "already_exists" }},
		{"outsider", f.carol, PhotoInput{ID: id.New(), ItemID: itemID, Width: 10, Height: 10}, func(err error) bool { return errors.Is(err, ErrNotFound) }},
		{"too large", f.bob, PhotoInput{ID: id.New(), ItemID: itemID, Width: 2049, Height: 10}, func(err error) bool { return errors.As(err, &invalidErr) }},
		{"bad id", f.bob, PhotoInput{ID: "../x", ItemID: itemID, Width: 10, Height: 10}, func(err error) bool { return errors.As(err, &invalidErr) }},
	}
	for _, tc := range tests {
		if _, err := f.s.CheckPhotoUpload(ctx, tc.who.ID, tc.in); !tc.check(err) {
			t.Errorf("%s: %v", tc.name, err)
		}
	}

	for range MaxItemPhotos - 1 {
		f.addPhoto(t, f.alice, itemID)
	}
	_, err := f.s.AddPhoto(ctx, f.alice.ID, PhotoInput{ID: id.New(), ItemID: itemID, Width: 10, Height: 10})
	if !errors.As(err, &conflictErr) || conflictErr.Code != "too_many_photos" {
		t.Fatalf("21st photo: %v", err)
	}
}

// Deleting a photo, its item or its list queues the files for removal; comments go with their item.
func TestDeletedPhotosReachTheTrash(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	listID, first := f.newItem(t, f.alice, ListShopping)
	second := id.New()
	f.syncApplied(t, f.alice, mut(MutationCreateItem, second, inList(listID), withText("Deux"), withPos("a1")))
	f.syncApplied(t, f.bob, mut(MutationAddComment, id.New(), onItem(first), withText("!")))
	direct, viaItem, viaList := f.addPhoto(t, f.bob, first), f.addPhoto(t, f.alice, first), f.addPhoto(t, f.alice, second)

	if got := codes(f.sync(t, f.gina, nil, mut(MutationDeletePhoto, direct))); got[0] != "rejected:forbidden" {
		t.Fatalf("a member deleting another's photo: %v", got)
	}
	f.syncApplied(t, f.bob, mut(MutationDeletePhoto, direct))
	f.syncApplied(t, f.alice, mut(MutationDeleteItem, first))
	f.syncApplied(t, f.alice, mut(MutationDeleteList, listID))

	trash := must[[]string](t)(f.s.TakeMediaTrash(ctx, 10))
	slices.Sort(trash)
	want := []string{direct, viaItem, viaList}
	slices.Sort(want)
	if !slices.Equal(trash, want) {
		t.Fatalf("trash = %v, want %v", trash, want)
	}
	if again := must[[]string](t)(f.s.TakeMediaTrash(ctx, 10)); len(again) != 0 {
		t.Fatalf("trash is emptied once taken: %v", again)
	}
	var left int
	if err := f.s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM comments) + (SELECT COUNT(*) FROM photos)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("rows left: %d %v", left, err)
	}
}

// A wish removed after it was reserved is archived, not deleted: its photos must survive.
func TestArchivedWishKeepsItsPhotos(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	listID, wish := f.newItem(t, f.bob, ListGift)
	photo := f.addPhoto(t, f.bob, wish)
	f.syncApplied(t, f.alice, mut(MutationReserveItem, wish))
	f.syncApplied(t, f.bob, mut(MutationDeleteItem, wish))

	if l := findList(f.sync(t, f.alice, nil), listID); len(l.Photos) != 1 || l.Photos[0].ID != photo {
		t.Fatalf("giver should still see the archived wish's photo: %+v", l.Photos)
	}
	if l := findList(f.sync(t, f.bob, nil), listID); len(l.Photos) != 0 {
		t.Fatalf("the recipient no longer sees the archived wish: %+v", l.Photos)
	}
	if trash := must[[]string](t)(f.s.TakeMediaTrash(ctx, 10)); len(trash) != 0 {
		t.Fatalf("nothing to remove yet: %v", trash)
	}
}
