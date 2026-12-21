package store

import (
	"context"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

func mut(typ, target string, opts ...func(*Mutation)) Mutation {
	m := Mutation{ID: id.New(), Type: typ, TargetID: target}
	for _, o := range opts {
		o(&m)
	}
	return m
}

func withTitle(v string) func(*Mutation)   { return func(m *Mutation) { m.Title = &v } }
func withText(v string) func(*Mutation)    { return func(m *Mutation) { m.Text = &v } }
func withPos(v string) func(*Mutation)     { return func(m *Mutation) { m.Position = &v } }
func withChecked(v bool) func(*Mutation)   { return func(m *Mutation) { m.Checked = &v } }
func inList(listID string) func(*Mutation) { return func(m *Mutation) { m.ListID = listID } }
func ofKind(k string) func(*Mutation)      { return func(m *Mutation) { m.Kind = k } }
func forRecipient(r string) func(*Mutation) {
	return func(m *Mutation) { m.RecipientID = r }
}
func sharedWith(p ...Principal) func(*Mutation) { return func(m *Mutation) { m.Audience = &p } }
func assignedTo(v *string) func(*Mutation) {
	return func(m *Mutation) { m.AssigneeID, m.SetAssignee = v, true }
}
func dueOn(v *string) func(*Mutation) { return func(m *Mutation) { m.DueDate, m.SetDueDate = v, true } }

func (f *family) sync(t *testing.T, u User, known []KnownList, muts ...Mutation) SyncResult {
	t.Helper()
	res, err := f.s.Sync(context.Background(), u.ID, SyncInput{Lists: known, Mutations: muts})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (f *family) syncApplied(t *testing.T, u User, muts ...Mutation) SyncResult {
	t.Helper()
	res := f.sync(t, u, nil, muts...)
	for _, r := range res.Results {
		if r.Status != "applied" {
			t.Fatalf("mutation %s rejected: %s", r.ID, r.Code)
		}
	}
	return res
}

func findList(res SyncResult, listID string) *ListSnapshot {
	for i := range res.Lists {
		if res.Lists[i].ID == listID {
			return &res.Lists[i]
		}
	}
	return nil
}

func knownFrom(res SyncResult) []KnownList {
	out := []KnownList{}
	for _, l := range res.Lists {
		out = append(out, KnownList{ID: l.ID, Version: l.Version})
	}
	return out
}

func codes(res SyncResult) []string {
	out := []string{}
	for _, r := range res.Results {
		out = append(out, r.Status+":"+r.Code)
	}
	return out
}

func TestListVisibility(t *testing.T) {
	f := newFamily(t)
	listID := id.New()
	f.syncApplied(t, f.alice, mut(MutationCreateList, listID, ofKind(ListShopping), withTitle("Courses")))

	tests := []struct {
		who     User
		visible bool
	}{
		{f.alice, true}, {f.bob, true}, {f.gina, true}, // default audience: alice's household
		{f.carol, false}, {f.dave, false},
	}
	for _, tc := range tests {
		l := findList(f.sync(t, tc.who, nil), listID)
		if (l != nil) != tc.visible {
			t.Errorf("%s sees list: %v, want %v", tc.who.Email, l != nil, tc.visible)
		}
	}
	if l := findList(f.sync(t, f.alice, nil), listID); !l.CanManage || len(l.Audience) != 1 {
		t.Fatalf("owner view: %+v", l)
	}
	if l := findList(f.sync(t, f.bob, nil), listID); l.CanManage || !l.CanEditItems || len(l.Audience) != 0 {
		t.Fatalf("member view: %+v", l)
	}
}

func TestOnlyChangedListsAreSent(t *testing.T) {
	f := newFamily(t)
	a, b := id.New(), id.New()
	first := f.syncApplied(t, f.alice,
		mut(MutationCreateList, a, ofKind(ListShopping), withTitle("A")),
		mut(MutationCreateList, b, ofKind(ListTodo), withTitle("B")))
	known := knownFrom(first)
	if len(known) != 2 {
		t.Fatalf("expected both lists, got %+v", known)
	}
	if res := f.sync(t, f.alice, known); len(res.Lists) != 0 || len(res.Revoked) != 0 {
		t.Fatalf("nothing changed, got %+v", res)
	}
	res := f.sync(t, f.bob, nil, mut(MutationCreateItem, id.New(), inList(a), withText("Pain"), withPos("a0")))
	res = f.sync(t, f.alice, known)
	if len(res.Lists) != 1 || res.Lists[0].ID != a || len(res.Lists[0].Items) != 1 {
		t.Fatalf("only list A changed: %+v", res.Lists)
	}
}

// Two devices edit offline, then sync in either order: different fields of the same item both
// survive, and the same field takes the value that reached the server last.
func TestOfflineEditsConverge(t *testing.T) {
	f := newFamily(t)
	listID, milk := id.New(), id.New()
	f.syncApplied(t, f.alice,
		mut(MutationCreateList, listID, ofKind(ListShopping), withTitle("Courses")),
		mut(MutationCreateItem, milk, inList(listID), withText("Lait"), withPos("a0")))

	bread, eggs := id.New(), id.New()
	aliceQueue := []Mutation{
		mut(MutationUpdateItem, milk, withChecked(true)),
		mut(MutationCreateItem, bread, inList(listID), withText("Pain"), withPos("a1")),
	}
	bobQueue := []Mutation{
		mut(MutationUpdateItem, milk, withText("Lait demi-écrémé")),
		mut(MutationCreateItem, eggs, inList(listID), withText("Œufs"), withPos("a1")),
	}
	f.syncApplied(t, f.bob, bobQueue...)
	f.syncApplied(t, f.alice, aliceQueue...)

	a := findList(f.sync(t, f.alice, nil), listID)
	b := findList(f.sync(t, f.bob, nil), listID)
	if a.Version != b.Version || len(a.Items) != 3 || len(b.Items) != 3 {
		t.Fatalf("devices should converge: %+v vs %+v", a, b)
	}
	if got := a.Items[0]; got.ID != milk || got.Text != "Lait demi-écrémé" || !got.Checked {
		t.Fatalf("both field edits should survive: %+v", got)
	}
	// Same position from both devices: order falls back to the id, identically everywhere.
	if a.Items[1].ID != b.Items[1].ID || a.Items[2].ID != b.Items[2].ID {
		t.Fatal("item order differs between devices")
	}

	f.syncApplied(t, f.alice, mut(MutationUpdateItem, milk, withText("Lait entier")))
	f.syncApplied(t, f.bob, mut(MutationUpdateItem, milk, withText("Lait d'avoine")))
	if got := findList(f.sync(t, f.alice, nil), listID).Items[0].Text; got != "Lait d'avoine" {
		t.Fatalf("last write should win, got %q", got)
	}
}

func TestReplayedMutationsApplyOnce(t *testing.T) {
	f := newFamily(t)
	listID := id.New()
	create := mut(MutationCreateList, listID, ofKind(ListShopping), withTitle("Courses"))
	item := mut(MutationCreateItem, id.New(), inList(listID), withText("Pain"), withPos("a0"))
	f.syncApplied(t, f.alice, create, item)
	// The device lost the response and sends the same queue again.
	res := f.syncApplied(t, f.alice, create, item)
	if l := findList(res, listID); len(l.Items) != 1 {
		t.Fatalf("replay duplicated items: %+v", l.Items)
	}
	// Someone else reusing a mutation id gets nothing applied.
	if got := codes(f.sync(t, f.bob, nil, item)); got[0] != "rejected:invalid_request" {
		t.Fatalf("foreign replay: %v", got)
	}
}

func TestRejectedMutationsDontBlockOthers(t *testing.T) {
	f := newFamily(t)
	mine, theirs := id.New(), id.New()
	f.syncApplied(t, f.carol, mut(MutationCreateList, theirs, ofKind(ListShopping), withTitle("Dupont")))
	res := f.sync(t, f.alice, nil,
		mut(MutationCreateList, mine, ofKind(ListShopping), withTitle("Thelen")),
		mut(MutationCreateItem, id.New(), inList(theirs), withText("Intrus"), withPos("a0")),
		mut(MutationCreateItem, id.New(), inList(mine), withText(""), withPos("a0")),
		mut(MutationCreateItem, id.New(), inList(mine), withText("Pain"), withPos("a1")),
		mut("explode", id.New()),
	)
	want := []string{"applied:", "rejected:not_found", "rejected:invalid_request", "applied:", "rejected:invalid_request"}
	got := codes(res)
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("results = %v, want %v", got, want)
		}
	}
	if l := findList(res, mine); len(l.Items) != 1 {
		t.Fatalf("valid mutations should apply: %+v", l)
	}
}

func TestUnsharedAndDeletedListsAreRevoked(t *testing.T) {
	f := newFamily(t)
	listID := id.New()
	f.syncApplied(t, f.alice, mut(MutationCreateList, listID, ofKind(ListTodo), withTitle("Travaux")))
	bobKnows := knownFrom(f.sync(t, f.bob, nil))

	if got := codes(f.sync(t, f.bob, nil, mut(MutationUpdateList, listID, withTitle("Mine")))); got[0] != "rejected:forbidden" {
		t.Fatalf("member renaming: %v", got)
	}
	if got := codes(f.sync(t, f.bob, nil, mut(MutationDeleteList, listID))); got[0] != "rejected:forbidden" {
		t.Fatalf("member deleting: %v", got)
	}

	f.syncApplied(t, f.alice, mut(MutationUpdateList, listID, sharedWith(Principal{Type: PrincipalUser, ID: f.gina.ID})))
	if res := f.sync(t, f.bob, bobKnows); len(res.Revoked) != 1 || res.Revoked[0] != listID {
		t.Fatalf("bob should lose the list: %+v", res)
	}
	if findList(f.sync(t, f.gina, nil), listID) == nil {
		t.Fatal("gina should still see it")
	}

	aliceKnows := knownFrom(f.sync(t, f.alice, nil))
	f.syncApplied(t, f.alice, mut(MutationDeleteList, listID))
	if res := f.sync(t, f.alice, aliceKnows); len(res.Revoked) != 1 {
		t.Fatalf("deleted list should be revoked: %+v", res)
	}
}

func TestGiftListSecrets(t *testing.T) {
	f := newFamily(t)
	listID, lego, book := id.New(), id.New(), id.New()

	// Only yourself or a child you look after can be the recipient.
	if got := codes(f.sync(t, f.bob, nil, mut(MutationCreateList, id.New(), ofKind(ListGift), withTitle("X"), forRecipient(f.leo.ID)))); got[0] != "rejected:invalid_request" {
		t.Fatalf("gift list for someone else's child: %v", got)
	}
	f.syncApplied(t, f.alice,
		mut(MutationCreateList, listID, ofKind(ListGift), withTitle("Noël de Leo"), forRecipient(f.leo.ID)),
		mut(MutationCreateItem, lego, inList(listID), withText("Lego"), withPos("a0")),
		mut(MutationCreateItem, book, inList(listID), withText("Livre"), withPos("a1")))

	if got := codes(f.sync(t, f.bob, nil, mut(MutationCreateItem, id.New(), inList(listID), withText("Idée"), withPos("a2")))); got[0] != "rejected:forbidden" {
		t.Fatalf("others don't add wishes: %v", got)
	}
	f.syncApplied(t, f.bob, mut(MutationReserveItem, lego))
	if got := codes(f.sync(t, f.gina, nil, mut(MutationReserveItem, lego))); got[0] != "rejected:already_reserved" {
		t.Fatalf("double reservation: %v", got)
	}
	if got := codes(f.sync(t, f.gina, nil, mut(MutationUnreserveItem, lego))); got[0] != "rejected:forbidden" {
		t.Fatalf("cancelling someone else's reservation: %v", got)
	}
	if l := findList(f.sync(t, f.alice, nil), listID); len(l.Reservations) != 1 || !l.CanEditItems {
		t.Fatalf("the guardian sees reservations and edits wishes: %+v", l)
	}

	// Leo gets his own account: he now sees his list, without who reserved what.
	must[Invitation](t)(f.s.CreateInvitation(context.Background(), f.thelen.ID, f.alice.ID, "leo@example.com", RoleMember, f.leo.ID))
	leo := must[User](t)(f.s.SignIn(context.Background(), "leo@example.com"))
	l := findList(f.sync(t, leo, nil), listID)
	if l == nil || len(l.Reservations) != 0 || l.CanReserve || !l.CanEditItems {
		t.Fatalf("recipient view: %+v", l)
	}
	if got := codes(f.sync(t, leo, nil, mut(MutationReserveItem, book))); got[0] != "rejected:forbidden" {
		t.Fatalf("recipient reserving: %v", got)
	}

	// Removing a reserved wish archives it: hidden from Leo, still there for the person who bought it.
	f.syncApplied(t, leo, mut(MutationDeleteItem, lego))
	if l := findList(f.sync(t, leo, nil), listID); len(l.Items) != 1 {
		t.Fatalf("leo should no longer see the removed wish: %+v", l.Items)
	}
	bobView := findList(f.sync(t, f.bob, nil), listID)
	if len(bobView.Items) != 2 || !bobView.Items[0].Archived || len(bobView.Reservations) != 1 {
		t.Fatalf("bob should still see his archived reservation: %+v", bobView)
	}
	if got := codes(f.sync(t, f.gina, nil, mut(MutationReserveItem, lego))); got[0] != "rejected:archived" {
		t.Fatalf("reserving an archived wish: %v", got)
	}
	// Once bob cancels, the archived wish disappears.
	f.syncApplied(t, f.bob, mut(MutationUnreserveItem, lego))
	if l := findList(f.sync(t, f.bob, nil), listID); len(l.Items) != 1 || len(l.Reservations) != 0 {
		t.Fatalf("archived wish without reservation should go: %+v", l)
	}
	// An unreserved wish is simply deleted.
	f.syncApplied(t, leo, mut(MutationDeleteItem, book))
	if l := findList(f.sync(t, f.bob, nil), listID); len(l.Items) != 0 {
		t.Fatalf("unreserved wish should be deleted: %+v", l.Items)
	}
}

func TestTodoFields(t *testing.T) {
	f := newFamily(t)
	todo, shopping, task, milk := id.New(), id.New(), id.New(), id.New()
	f.syncApplied(t, f.alice,
		mut(MutationCreateList, todo, ofKind(ListTodo), withTitle("Maison")),
		mut(MutationCreateList, shopping, ofKind(ListShopping), withTitle("Courses")),
		mut(MutationCreateItem, task, inList(todo), withText("Peindre"), withPos("a0"),
			assignedTo(&f.bob.ID), dueOn(ptr("2027-01-15"))),
		mut(MutationCreateItem, milk, inList(shopping), withText("Lait"), withPos("a0"),
			assignedTo(&f.bob.ID), dueOn(ptr("2027-01-15"))))

	res := f.sync(t, f.alice, nil)
	if it := findList(res, todo).Items[0]; it.AssigneeID == nil || *it.AssigneeID != f.bob.ID || it.DueDate == nil {
		t.Fatalf("to-do should keep assignee and due date: %+v", it)
	}
	if it := findList(res, shopping).Items[0]; it.AssigneeID != nil || it.DueDate != nil {
		t.Fatalf("shopping items carry no assignee or due date: %+v", it)
	}

	for name, m := range map[string]Mutation{
		"stranger assignee": mut(MutationUpdateItem, task, assignedTo(&f.dave.ID)),
		"bad date":          mut(MutationUpdateItem, task, dueOn(ptr("15/01/2027"))),
		"bad position":      mut(MutationUpdateItem, task, withPos("a b")),
		"long title":        mut(MutationUpdateList, todo, withTitle(string(make([]rune, 81)))),
	} {
		if got := codes(f.sync(t, f.alice, nil, m)); got[0] != "rejected:invalid_request" {
			t.Errorf("%s: %v", name, got)
		}
	}

	f.syncApplied(t, f.bob, mut(MutationUpdateItem, task, assignedTo(nil), dueOn(nil), withChecked(true)))
	if it := findList(f.sync(t, f.alice, nil), todo).Items[0]; it.AssigneeID != nil || it.DueDate != nil || !it.Checked {
		t.Fatalf("null should clear, checked should apply: %+v", it)
	}
}

// A constraint the checks missed must reject its change, not fail the whole sync at every retry.
func TestConstraintFailuresAreRejections(t *testing.T) {
	f := newFamily(t)
	_, err := f.s.db.ExecContext(context.Background(),
		`INSERT INTO gift_reservations (item_id, reserved_by) VALUES ('nothing', 'nobody')`)
	if code := rejectionCode(err); err == nil || code != "invalid_request" {
		t.Fatalf("code %q for %v", code, err)
	}
	if code := rejectionCode(context.Canceled); code != "" {
		t.Fatalf("a cancelled request is no rejection: %q", code)
	}
}
