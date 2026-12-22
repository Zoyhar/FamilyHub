package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

func names(people []PersonSummary) []string {
	out := []string{}
	for _, p := range people {
		out = append(out, p.DisplayName)
	}
	return out
}

func (f *family) isGuardian(t *testing.T, u User, child Person) bool {
	t.Helper()
	return must[bool](t)(isGuardian(context.Background(), f.s.db, u.ID, child.ID))
}

// One looks after a child for as long as one shares a household with them.
func TestGuardianshipEndsWithTheLastSharedHousehold(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	leave := func(hh Household, by, who string) string {
		t.Helper()
		err := f.s.RemoveMember(ctx, hh.ID, by, who)
		var c *ConflictError
		if errors.As(err, &c) {
			return c.Code
		}
		if err != nil {
			t.Fatal(err)
		}
		return ""
	}
	var inv *InvalidError
	if _, err := f.s.AddGuardian(ctx, f.gina.ID, f.leo.ID, f.gina.ID); !errors.Is(err, ErrForbidden) {
		t.Errorf("gina isn't leo's guardian: %v", err)
	}
	must[Group](t)(f.s.CreateGroup(ctx, f.gina.ID, "All", []string{f.alice.ID, f.carol.ID}))
	if _, err := f.s.AddGuardian(ctx, f.alice.ID, f.leo.ID, f.carol.ID); !errors.As(err, &inv) {
		t.Errorf("carol lives elsewhere: %v", err)
	}
	must[Person](t)(f.s.AddGuardian(ctx, f.alice.ID, f.leo.ID, f.bob.ID))
	list := id.New()
	f.syncApplied(t, f.alice, mut(MutationCreateList, list, ofKind(ListGift), withTitle("Leo's"), forRecipient(f.leo.ID), sharedWith()))

	// Bob makes a home of his own and takes Leo along: leaving the first one changes nothing.
	home := must[Household](t)(f.s.CreateHousehold(ctx, f.bob.ID, "Bob's"))
	for _, tc := range []struct {
		who   User
		where Household
		want  error
	}{{f.gina, f.dupont, ErrForbidden}, {f.alice, home, ErrNotFound}, {f.dave, home, ErrNotFound}} {
		if _, err := f.s.AddChildToHousehold(ctx, tc.where.ID, tc.who.ID, f.leo.ID); !errors.Is(err, tc.want) {
			t.Errorf("%s adding leo: %v, want %v", tc.who.DisplayName, err, tc.want)
		}
	}
	for range 2 { // repeating it is harmless
		must[Person](t)(f.s.AddChildToHousehold(ctx, home.ID, f.bob.ID, f.leo.ID))
	}
	if r := must[Removal](t)(f.s.PreviewRemoval(ctx, f.thelen.ID, f.alice.ID, f.bob.ID)); len(r.LostChildren)+len(r.WithoutGuardian) != 0 {
		t.Errorf("%+v", r)
	}
	if code := leave(f.thelen, f.alice.ID, f.bob.ID); code != "" || !f.isGuardian(t, f.bob, f.leo) || !f.isGuardian(t, f.alice, f.leo) {
		t.Fatalf("%s: both still look after him", code)
	}

	// Leo leaves Alice's: she no longer looks after him, and his wishes leave her sight only if they weren't hers.
	r := must[Removal](t)(f.s.PreviewRemoval(ctx, f.thelen.ID, f.alice.ID, f.leo.ID))
	if !slices.Equal(names(r.LostGuardians), []string{f.alice.DisplayName}) || r.DeletesProfile || len(r.WithoutGuardian) != 0 {
		t.Errorf("%+v", r)
	}
	if code := leave(f.thelen, f.alice.ID, f.leo.ID); code != "" || f.isGuardian(t, f.alice, f.leo) || !f.isGuardian(t, f.bob, f.leo) {
		t.Fatalf("%s: only Bob still looks after him", code)
	}
	if findList(f.sync(t, f.bob, nil), list) == nil {
		t.Error("bob sees leo's wishes")
	}

	// Without the second home, it ends; but never for the last one.
	must[Person](t)(f.s.AddGuardian(ctx, f.carol.ID, f.mia.ID, f.dave.ID))
	if r := must[Removal](t)(f.s.PreviewRemoval(ctx, f.dupont.ID, f.dave.ID, f.dave.ID)); !slices.Equal(names(r.LostChildren), []string{"Mia"}) || len(r.WithoutGuardian) != 0 {
		t.Errorf("%+v", r)
	}
	if code := leave(f.dupont, f.carol.ID, f.dave.ID); code != "" || f.isGuardian(t, f.dave, f.mia) {
		t.Errorf("%s: dave no longer looks after mia", code)
	}
	if people := must[[]Person](t)(f.s.People(ctx, f.dave.ID)); len(people) != 0 {
		t.Errorf("dave still knows %v", people)
	}
	must[Household](t)(f.s.SetMemberRole(ctx, f.dupont.ID, f.carol.ID, f.gina.ID, RoleAdmin))
	if code := leave(f.dupont, f.gina.ID, f.carol.ID); code != "last_guardian" || !f.isGuardian(t, f.carol, f.mia) {
		t.Errorf("mia left without a guardian: %q", code)
	}
	if r := must[Removal](t)(f.s.PreviewRemoval(ctx, f.dupont.ID, f.carol.ID, f.mia.ID)); !r.DeletesProfile {
		t.Errorf("mia is nowhere else: %+v", r)
	}
	for who, want := range map[string]error{f.bob.ID: ErrNotFound, f.dave.ID: ErrNotFound} {
		if _, err := f.s.PreviewRemoval(ctx, f.dupont.ID, who, f.gina.ID); !errors.Is(err, want) {
			t.Errorf("preview for an outsider: %v", err)
		}
	}
}

// What was shared with a household stays there, with an admin; what wasn't leaves with its owner.
func TestLeavingHandsOverWhatWasShared(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	thelen, dupont := Principal{Type: PrincipalHousehold, ID: f.thelen.ID}, Principal{Type: PrincipalHousehold, ID: f.dupont.ID}
	when := at("2027-03-10T10:00", "2027-03-10T11:00")
	// Gina belongs to both households.
	shared, both, elsewhere, own := f.newCalendar(t, f.gina, thelen), f.newCalendar(t, f.gina, thelen, dupont), f.newCalendar(t, f.gina, dupont), f.newCalendar(t, f.gina)
	alices := f.newCalendar(t, f.alice, thelen)
	public := f.newEvent(t, f.gina, shared, when, withTitle("Dinner"))
	secret := f.newEvent(t, f.gina, shared, when, withTitle("Lawyer"), repeating("FREQ=WEEKLY"), visibleTo())
	moved := id.New()
	f.syncApplied(t, f.gina, mut(MutationCreateEvent, moved, occurrence(secret, "2027-03-17T10:00"), withTitle("Lawyer"), at("2027-03-18T10:00", "2027-03-18T11:00")))
	secretAtAlices := f.newEvent(t, f.gina, alices, when, withTitle("Doctor"), visibleTo())
	plainAtAlices := f.newEvent(t, f.gina, alices, when, withTitle("Party"))
	newList := func(kind string, audience ...Principal) string {
		v := id.New()
		f.syncApplied(t, f.gina, mut(MutationCreateList, v, ofKind(kind), withTitle("L"), sharedWith(audience...)))
		return v
	}
	chores, private, wishes := newList(ListTodo, thelen), newList(ListTodo), newList(ListGift, thelen)
	bobKnew := knownCalendars(f.calendars(t, f.bob))

	if r := must[Removal](t)(f.s.PreviewRemoval(ctx, f.thelen.ID, f.alice.ID, f.gina.ID)); r.HandedOver != 3 {
		t.Errorf("hands over %d", r.HandedOver)
	}
	if err := f.s.RemoveMember(ctx, f.thelen.ID, f.alice.ID, f.gina.ID); err != nil {
		t.Fatal(err)
	}

	owner := func(res SyncResult, cal string) string {
		if c := findCalendar(res, cal); c != nil {
			return c.OwnerID
		}
		return ""
	}
	a, g := f.calendars(t, f.alice), f.calendars(t, f.gina)
	for _, tc := range []struct {
		name, cal, alice, gina string
	}{
		{"shared", shared, f.alice.ID, ""}, {"with both homes", both, f.alice.ID, f.alice.ID}, {"other home", elsewhere, "", f.gina.ID},
		{"own", own, "", f.gina.ID}, {"Alice's", alices, f.alice.ID, ""},
	} {
		if gotA, gotG := owner(a, tc.cal), owner(g, tc.cal); gotA != tc.alice || gotG != tc.gina {
			t.Errorf("%s: alice sees owner %q, gina %q", tc.name, gotA, gotG)
		}
	}
	if c := findCalendar(a, shared); !c.CanManage || !slices.Equal(eventIDs(c), []string{public}) || !c.Events[0].CanDelete {
		t.Errorf("alice's new calendar: %+v", c)
	}
	if got := eventIDs(findCalendar(a, alices)); !slices.Equal(got, []string{plainAtAlices}) {
		t.Errorf("alice sees %v in her own", got)
	}
	private2 := []string{}
	for i := range g.Calendars {
		if c := &g.Calendars[i]; c.OwnerID == f.gina.ID && c.ID != own && c.ID != elsewhere {
			private2 = append(private2, eventIDs(c)...)
		}
	}
	if want := sorted(secret, moved, secretAtAlices); !slices.Equal(sorted(private2...), want) {
		t.Errorf("gina kept %v, want %v", private2, want)
	}
	if c := findCalendar(f.calendars(t, f.bob, bobKnew...), shared); c == nil || c.OwnerID != f.alice.ID {
		t.Errorf("bob's phone doesn't hear of the new owner: %+v", c)
	}

	la, lg := f.sync(t, f.alice, nil), f.sync(t, f.gina, nil)
	if l := findList(la, chores); l == nil || !l.CanManage || findList(lg, chores) != nil {
		t.Errorf("chores: alice has %+v", l)
	}
	if findList(lg, private) == nil || findList(la, private) != nil {
		t.Error("the private list changed hands")
	}
	if l := findList(lg, wishes); l == nil || !l.CanManage {
		t.Errorf("her own wishes: %+v", l)
	}

	// Leaving by oneself: another admin takes over.
	bobs := f.newCalendar(t, f.bob, thelen)
	if err := f.s.RemoveMember(ctx, f.thelen.ID, f.bob.ID, f.bob.ID); err != nil {
		t.Fatal(err)
	}
	if got := owner(f.calendars(t, f.alice), bobs); got != f.alice.ID {
		t.Errorf("bob's calendar went to %q", got)
	}
}
