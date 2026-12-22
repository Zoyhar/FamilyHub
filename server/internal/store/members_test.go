package store

import (
	"context"
	"errors"
	"testing"
)

// family builds the reference scenario from the plan's M1 exit criterion:
//
//	Thelen household: alice (admin), bob (member), leo (child of alice)
//	Dupont household: carol (admin), dave (member), mia (child of carol)
//	gina belongs to both households; her group "Grandchildren" has leo, mia and herself.
//	zoe is invited nowhere.
type family struct {
	s                             *Store
	alice, bob, carol, dave, gina User
	leo, mia                      Person
	thelen, dupont                Household
	grandkids                     Group
}

func newFamily(t *testing.T) *family {
	t.Helper()
	ctx := context.Background()
	s := openTest(t)
	f := &family{s: s}
	f.alice = must[User](t)(s.SignIn(ctx, "alice@example.com"))
	f.thelen = must[Household](t)(s.CreateHousehold(ctx, f.alice.ID, "Thelen"))

	invite := func(hh Household, by User, email, role string) User {
		t.Helper()
		must[Invitation](t)(s.CreateInvitation(ctx, hh.ID, by.ID, email, role, ""))
		return must[User](t)(s.SignIn(ctx, email))
	}
	f.bob = invite(f.thelen, f.alice, "bob@example.com", RoleMember)
	f.carol = invite(f.thelen, f.alice, "carol@example.com", RoleMember)
	f.dupont = must[Household](t)(s.CreateHousehold(ctx, f.carol.ID, "Dupont"))
	// carol only joined Thelen to get an account; she leaves it again.
	if err := s.RemoveMember(ctx, f.thelen.ID, f.carol.ID, f.carol.ID); err != nil {
		t.Fatal(err)
	}
	f.dave = invite(f.dupont, f.carol, "dave@example.com", RoleMember)
	f.gina = invite(f.thelen, f.alice, "gina@example.com", RoleMember)
	inv := must[Invitation](t)(s.CreateInvitation(ctx, f.dupont.ID, f.carol.ID, "gina@example.com", RoleMember, ""))
	must[Household](t)(s.AcceptInvitation(ctx, inv.ID, f.gina.ID))

	f.leo = must[Person](t)(s.CreateManagedProfile(ctx, f.thelen.ID, f.alice.ID, "Leo", ptr("2018-05-02")))
	f.mia = must[Person](t)(s.CreateManagedProfile(ctx, f.dupont.ID, f.carol.ID, "Mia", nil))
	f.grandkids = must[Group](t)(s.CreateGroup(ctx, f.gina.ID, "Grandchildren", []string{f.leo.ID, f.mia.ID}))
	return f
}

func ids(people []Person) map[string]bool {
	out := map[string]bool{}
	for _, p := range people {
		out[p.ID] = true
	}
	return out
}

func TestScenarioVisibility(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()

	// Households stay independent: Thelen members don't see Dupont's household.
	if _, err := f.s.Household(ctx, f.dupont.ID, f.alice.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("alice reading Dupont: err = %v, want ErrNotFound", err)
	}
	hh := must[Household](t)(f.s.Household(ctx, f.dupont.ID, f.gina.ID))
	if len(hh.Members) != 4 {
		t.Fatalf("Dupont should have carol, dave, gina, mia: %+v", hh.Members)
	}

	tests := []struct {
		viewer User
		sees   []string
		misses []string
	}{
		{f.alice, []string{f.bob.ID, f.gina.ID, f.leo.ID}, []string{f.carol.ID, f.dave.ID, f.mia.ID}},
		{f.dave, []string{f.carol.ID, f.gina.ID, f.mia.ID}, []string{f.alice.ID, f.bob.ID, f.leo.ID}},
		{f.gina, []string{f.alice.ID, f.bob.ID, f.carol.ID, f.dave.ID, f.leo.ID, f.mia.ID}, nil},
	}
	for _, tc := range tests {
		people := ids(must[[]Person](t)(f.s.People(ctx, tc.viewer.ID)))
		for _, id := range tc.sees {
			if !people[id] {
				t.Errorf("%s should see %s", tc.viewer.Email, id)
			}
		}
		for _, id := range tc.misses {
			if people[id] {
				t.Errorf("%s should not see %s", tc.viewer.Email, id)
			}
			if _, err := f.s.Person(ctx, tc.viewer.ID, id); !errors.Is(err, ErrNotFound) {
				t.Errorf("%s reading %s: err = %v, want ErrNotFound", tc.viewer.Email, id, err)
			}
		}
	}

	// The group crosses households: leo and mia now share it.
	leoView := must[Person](t)(f.s.Person(ctx, f.gina.ID, f.mia.ID))
	if len(leoView.Groups) != 1 || leoView.Groups[0].ID != f.grandkids.ID {
		t.Fatalf("gina should share the group with mia: %+v", leoView.Groups)
	}
}

func TestBirthdateAudience(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	s := f.s

	// A first birthdate defaults to the person's households.
	must[User](t)(s.UpdateProfile(ctx, f.bob.ID, ProfileUpdate{Birthdate: ptr("1990-03-04"), SetBirthdate: true}))
	visible := func(viewer User) bool {
		t.Helper()
		p := must[Person](t)(s.Person(ctx, viewer.ID, f.bob.ID))
		return p.Birthdate != nil
	}
	if !visible(f.alice) || !visible(f.gina) {
		t.Fatal("household members should see bob's birthdate by default")
	}

	// Narrowed to one person.
	only := []Principal{{Type: PrincipalUser, ID: f.alice.ID}}
	must[User](t)(s.UpdateProfile(ctx, f.bob.ID, ProfileUpdate{BirthdateAudience: &only}))
	if !visible(f.alice) || visible(f.gina) {
		t.Fatal("only alice should see bob's birthdate")
	}

	// Empty audience hides it from everyone else; bob still sees his own.
	none := []Principal{}
	must[User](t)(s.UpdateProfile(ctx, f.bob.ID, ProfileUpdate{BirthdateAudience: &none}))
	if visible(f.alice) || !visible(f.bob) {
		t.Fatal("empty audience should hide the birthdate from others only")
	}
	if p := must[Person](t)(s.Person(ctx, f.alice.ID, f.bob.ID)); len(p.BirthdateAudience) != 0 {
		t.Fatal("only bob and guardians may read who sees bob's birthdate")
	}

	// Sharing with a group gina belongs to, through gina.
	group := []Principal{{Type: PrincipalGroup, ID: f.grandkids.ID}}
	must[User](t)(s.UpdateProfile(ctx, f.gina.ID, ProfileUpdate{Birthdate: ptr("1950-12-24"), SetBirthdate: true, BirthdateAudience: &group}))
	if p := must[Person](t)(s.Person(ctx, f.carol.ID, f.gina.ID)); p.Birthdate != nil {
		t.Fatal("carol is not in the group and should not see gina's birthdate")
	}
	// Guardians see their child's audience-gated data; the child itself is in the group.
	if p := must[Person](t)(s.Person(ctx, f.gina.ID, f.leo.ID)); p.Birthdate == nil {
		t.Fatal("leo's default audience (Thelen) includes gina")
	}

	// You can only share with households and groups you belong to, and people you know.
	for name, audience := range map[string][]Principal{
		"foreign household": {{Type: PrincipalHousehold, ID: f.dupont.ID}},
		"stranger":          {{Type: PrincipalUser, ID: f.dave.ID}},
		"bad type":          {{Type: "planet", ID: "x"}},
	} {
		var inv *InvalidError
		if _, err := s.UpdateProfile(ctx, f.bob.ID, ProfileUpdate{BirthdateAudience: &audience}); !errors.As(err, &inv) {
			t.Errorf("%s: err = %v, want InvalidError", name, err)
		}
	}
}

func TestHouseholdRules(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	s := f.s
	var cerr *ConflictError

	if _, err := s.SetMemberRole(ctx, f.thelen.ID, f.alice.ID, f.alice.ID, RoleMember); !errors.As(err, &cerr) || cerr.Code != "last_admin" {
		t.Fatalf("demoting the last admin: err = %v", err)
	}
	if err := s.RemoveMember(ctx, f.thelen.ID, f.alice.ID, f.alice.ID); !errors.As(err, &cerr) || cerr.Code != "last_admin" {
		t.Fatalf("last admin leaving: err = %v", err)
	}
	if err := s.RemoveMember(ctx, f.thelen.ID, f.bob.ID, f.gina.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member removing someone: err = %v", err)
	}
	if _, err := s.RenameHousehold(ctx, f.thelen.ID, f.bob.ID, "Mine"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member renaming: err = %v", err)
	}
	var inv *InvalidError
	if _, err := s.SetMemberRole(ctx, f.thelen.ID, f.alice.ID, f.leo.ID, RoleAdmin); !errors.As(err, &inv) {
		t.Fatalf("child as admin: err = %v", err)
	}

	// With a second admin, alice can step down and leave.
	must[Household](t)(s.SetMemberRole(ctx, f.thelen.ID, f.alice.ID, f.bob.ID, RoleAdmin))
	if err := s.RemoveMember(ctx, f.thelen.ID, f.alice.ID, f.alice.ID); !errors.As(err, &cerr) || cerr.Code != "last_guardian" {
		t.Fatalf("leo's only guardian leaving: err = %v", err)
	}
	must[Person](t)(s.AddGuardian(ctx, f.alice.ID, f.leo.ID, f.bob.ID))
	if err := s.RemoveMember(ctx, f.thelen.ID, f.alice.ID, f.alice.ID); err != nil {
		t.Fatal(err)
	}

	// A child profile left without household is deleted.
	if err := s.RemoveMember(ctx, f.dupont.ID, f.carol.ID, f.mia.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UserByID(ctx, f.mia.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("orphan child profile should be deleted: err = %v", err)
	}
}

func TestInvitationRules(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	s := f.s
	var cerr *ConflictError

	if _, err := s.CreateInvitation(ctx, f.thelen.ID, f.alice.ID, "bob@example.com", RoleMember, ""); !errors.As(err, &cerr) || cerr.Code != "already_member" {
		t.Fatalf("inviting a member: err = %v", err)
	}
	must[Invitation](t)(s.CreateInvitation(ctx, f.thelen.ID, f.alice.ID, "zoe@example.com", RoleMember, ""))
	if _, err := s.CreateInvitation(ctx, f.thelen.ID, f.alice.ID, "ZOE@example.com", RoleMember, ""); !errors.As(err, &cerr) || cerr.Code != "already_invited" {
		t.Fatalf("duplicate invitation: err = %v", err)
	}
	if _, err := s.CreateInvitation(ctx, f.thelen.ID, f.bob.ID, "x@example.com", RoleMember, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member inviting: err = %v", err)
	}
	if _, err := s.CreateInvitation(ctx, f.dupont.ID, f.alice.ID, "x@example.com", RoleMember, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("outsider inviting: err = %v", err)
	}
	var inv *InvalidError
	if _, err := s.CreateInvitation(ctx, f.thelen.ID, f.alice.ID, "not an email", RoleMember, ""); !errors.As(err, &inv) {
		t.Fatalf("bad email: err = %v", err)
	}

	// An existing user sees the invitation and decides.
	dupontInvite := must[Invitation](t)(s.CreateInvitation(ctx, f.dupont.ID, f.carol.ID, "bob@example.com", RoleMember, ""))
	mine := must[[]Invitation](t)(s.MyInvitations(ctx, f.bob.ID))
	if len(mine) != 1 || mine[0].ID != dupontInvite.ID || mine[0].Household.Name != "Dupont" {
		t.Fatalf("bob's invitations: %+v", mine)
	}
	if err := s.DeclineInvitation(ctx, dupontInvite.ID, f.bob.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AcceptInvitation(ctx, dupontInvite.ID, f.bob.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("accepting a declined invitation: err = %v", err)
	}
	// Someone else's invitation is invisible.
	other := must[Invitation](t)(s.CreateInvitation(ctx, f.dupont.ID, f.carol.ID, "alice@example.com", RoleMember, ""))
	if _, err := s.AcceptInvitation(ctx, other.ID, f.bob.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("accepting another person's invitation: err = %v", err)
	}
	if err := s.RevokeInvitation(ctx, other.ID, f.dave.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member revoking: err = %v", err)
	}
	if err := s.RevokeInvitation(ctx, other.ID, f.carol.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(ctx, "zoe2@example.com"); !errors.Is(err, ErrNotInvited) {
		t.Fatalf("revoked or missing invitation must not let anyone in: err = %v", err)
	}
}

func TestChildProfileHandover(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	s := f.s
	var cerr *ConflictError

	if _, err := s.CreateInvitation(ctx, f.thelen.ID, f.alice.ID, "bob@example.com", RoleMember, f.leo.ID); !errors.As(err, &cerr) || cerr.Code != "email_in_use" {
		t.Fatalf("handing a child profile to an existing account: err = %v", err)
	}
	if _, err := s.CreateInvitation(ctx, f.thelen.ID, f.bob.ID, "leo@example.com", RoleMember, f.leo.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-guardian member handing over: err = %v", err)
	}
	must[Household](t)(s.SetMemberRole(ctx, f.thelen.ID, f.alice.ID, f.bob.ID, RoleAdmin))
	if _, err := s.CreateInvitation(ctx, f.thelen.ID, f.bob.ID, "leo@example.com", RoleMember, f.leo.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("admin who is not a guardian handing over: err = %v", err)
	}

	// Leo's relation and group membership must survive the handover.
	must[Person](t)(s.SetRelation(ctx, f.alice.ID, f.leo.ID, "child"))
	must[Invitation](t)(s.CreateInvitation(ctx, f.thelen.ID, f.alice.ID, "leo@example.com", RoleMember, f.leo.ID))
	leo := must[User](t)(s.SignIn(ctx, "leo@example.com"))
	if leo.ID != f.leo.ID || leo.Kind != KindFull || leo.Email != "leo@example.com" || leo.Birthdate == nil {
		t.Fatalf("handover should keep the same profile: %+v", leo)
	}
	view := must[Person](t)(s.Person(ctx, f.alice.ID, leo.ID))
	if view.CanEdit || len(view.Guardians) != 0 || view.Relation == nil || *view.Relation != "child" {
		t.Fatalf("after handover leo manages himself: %+v", view)
	}
	if groups := must[[]GroupSummary](t)(s.ListGroups(ctx, leo.ID)); len(groups) != 1 {
		t.Fatalf("leo should still be in the group: %+v", groups)
	}
	if _, err := s.UpdatePerson(ctx, f.alice.ID, leo.ID, ProfileUpdate{DisplayName: ptr("Léo")}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("former guardian editing: err = %v", err)
	}
}

func TestGuardiansAndRelations(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	s := f.s

	if _, err := s.UpdatePerson(ctx, f.bob.ID, f.leo.ID, ProfileUpdate{DisplayName: ptr("X")}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-guardian editing: err = %v", err)
	}
	if _, err := s.UpdatePerson(ctx, f.alice.ID, f.bob.ID, ProfileUpdate{DisplayName: ptr("X")}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("editing an adult: err = %v", err)
	}
	p := must[Person](t)(s.AddGuardian(ctx, f.alice.ID, f.leo.ID, f.bob.ID))
	if len(p.Guardians) != 2 {
		t.Fatalf("guardians: %+v", p.Guardians)
	}
	p = must[Person](t)(s.UpdatePerson(ctx, f.bob.ID, f.leo.ID, ProfileUpdate{DisplayName: ptr("Léo")}))
	if p.DisplayName != "Léo" || !p.CanEdit {
		t.Fatalf("co-guardian edit: %+v", p)
	}
	var inv *InvalidError
	if _, err := s.AddGuardian(ctx, f.alice.ID, f.leo.ID, f.mia.ID); !errors.As(err, &inv) {
		t.Fatalf("stranger child as guardian: err = %v", err)
	}

	must[Person](t)(s.SetRelation(ctx, f.bob.ID, f.alice.ID, "parent"))
	if r := must[Person](t)(s.Person(ctx, f.alice.ID, f.bob.ID)).Relation; r == nil || *r != "child" {
		t.Fatalf("mirrored relation should be child, got %v", r)
	}
	if _, err := s.SetRelation(ctx, f.bob.ID, f.dave.ID, "friend"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("relation with a stranger: err = %v", err)
	}
	if err := s.ClearRelation(ctx, f.alice.ID, f.bob.ID); err != nil {
		t.Fatal(err)
	}
	if r := must[Person](t)(s.Person(ctx, f.bob.ID, f.alice.ID)).Relation; r != nil {
		t.Fatalf("relation should be cleared both ways, got %v", *r)
	}
}

func TestGroupRules(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	s := f.s
	var inv *InvalidError
	var cerr *ConflictError

	if _, err := s.CreateGroup(ctx, f.alice.ID, "Mixed", []string{f.dave.ID}); !errors.As(err, &inv) {
		t.Fatalf("adding a stranger: err = %v", err)
	}
	if _, err := s.AddGroupMember(ctx, f.grandkids.ID, f.leo.ID, f.bob.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin adding: err = %v", err)
	}
	if _, err := s.AddGroupMember(ctx, f.grandkids.ID, f.gina.ID, f.mia.ID); !errors.As(err, &cerr) || cerr.Code != "already_member" {
		t.Fatalf("duplicate member: err = %v", err)
	}
	if _, err := s.Group(ctx, f.grandkids.ID, f.alice.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-member reading group: err = %v", err)
	}
	if err := s.RemoveGroupMember(ctx, f.grandkids.ID, f.gina.ID, f.gina.ID); !errors.As(err, &cerr) || cerr.Code != "last_admin" {
		t.Fatalf("last admin leaving: err = %v", err)
	}

	// The group is an audience target; deleting it removes it from audiences.
	group := []Principal{{Type: PrincipalGroup, ID: f.grandkids.ID}}
	must[User](t)(s.UpdateProfile(ctx, f.gina.ID, ProfileUpdate{Birthdate: ptr("1950-12-24"), SetBirthdate: true, BirthdateAudience: &group}))
	if err := s.DeleteGroup(ctx, f.grandkids.ID, f.gina.ID); err != nil {
		t.Fatal(err)
	}
	if me := must[Me](t)(s.Me(ctx, f.gina.ID)); len(me.BirthdateAudience) != 0 {
		t.Fatalf("deleted group still in audience: %+v", me.BirthdateAudience)
	}
}
