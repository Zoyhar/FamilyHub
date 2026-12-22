package store

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

func continuing(series string) func(*Mutation) {
	return func(m *Mutation) { m.ContinuesEvent = series }
}

// A shared weekly event of Alice's calendar, as "this and following" from March 30 sends it.
func split(series, next, start, end string, opts ...func(*Mutation)) []Mutation {
	return []Mutation{mut(MutationUpdateEvent, series, repeating("FREQ=WEEKLY;UNTIL=20270329T235959Z")),
		mut(MutationCreateEvent, next, append([]func(*Mutation){withTitle("Judo"), at(start, end), repeating("FREQ=WEEKLY"), continuing(series)}, opts...)...)}
}

// Cutting a series and refusing its continuation would delete the later dates for everyone.
func TestSplitIsAllOrNothing(t *testing.T) {
	f := newFamily(t)
	cal := f.newCalendar(t, f.alice) // private: Bob only takes part
	judo := f.newEvent(t, f.alice, cal, at("2027-03-16T18:30", "2027-03-16T19:30"), repeating("FREQ=WEEKLY"), forPeople(f.bob.ID, f.gina.ID))
	rule := func() string { return *findCalendar(f.calendars(t, f.alice), cal).Events[0].RRule }

	parts := split(judo, id.New(), "2027-03-30T18:30", "2027-03-30T19:30", inCalendar(cal))
	for range 2 { // and the same again when the phone repeats itself
		if got := codes(f.sync(t, f.bob, nil, parts...)); !slices.Equal(got, []string{"rejected:forbidden", "rejected:forbidden"}) {
			t.Fatalf("%v", got)
		}
	}
	if rule() != "FREQ=WEEKLY" {
		t.Fatalf("the series was cut: %s", rule())
	}

	// Gina leaves: she stays on the event, and doesn't get in the way.
	if err := f.s.RemoveMember(context.Background(), f.thelen.ID, f.alice.ID, f.gina.ID); err != nil {
		t.Fatal(err)
	}
	f.syncApplied(t, f.alice, split(judo, id.New(), "2027-03-30T18:30", "2027-03-30T19:30", inCalendar(cal), forPeople(f.bob.ID, f.gina.ID))...)
	f.syncApplied(t, f.alice, mut(MutationUpdateEvent, judo, forPeople(f.gina.ID, f.leo.ID)))
	f.wantCode(t, "a stranger", f.alice, refused, mut(MutationUpdateEvent, judo, forPeople(f.dave.ID)))
	if n := len(findCalendar(f.calendars(t, f.alice), cal).Events); n != 2 {
		t.Errorf("%d events", n)
	}
}

// What belongs to single dates follows a series to its new time, and to the series that continues it.
func TestDatesFollowTheirSeries(t *testing.T) {
	f := newFamily(t)
	f.clock(t, "2027-03-01T12:00")
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	judo := f.newEvent(t, f.alice, cal, at("2027-03-16T18:30", "2027-03-16T19:30"), repeating("FREQ=WEEKLY"), withAlarms(0))
	f.device(t, f.alice)
	exclude := func(series, wall string) Mutation {
		return mut(MutationExcludeOccurrence, series, func(m *Mutation) { m.RecurrenceID = wall })
	}
	cup, usual := id.New(), id.New()
	f.syncApplied(t, f.alice, exclude(judo, "2027-03-23T18:30"), exclude(judo, "2027-04-13T18:30"),
		mut(MutationCreateEvent, cup, occurrence(judo, "2027-04-20T18:30"), withTitle("Cup"), at("2027-04-21T14:00", "2027-04-21T17:00")),
		mut(MutationCreateEvent, usual, occurrence(judo, "2027-04-27T18:30"), withTitle("Exam"), at("2027-04-27T18:30", "2027-04-27T19:30")),
		mut(MutationAddComment, id.New(), onEvent(judo, "2027-03-16T18:30"), withText("first")),
		mut(MutationAddComment, id.New(), onEvent(judo, "2027-04-06T18:30"), withText("later")))

	next := id.New()
	f.syncApplied(t, f.alice, mut(MutationUpdateEvent, judo, at("2027-03-16T18:45", "2027-03-16T19:45")))
	f.syncApplied(t, f.alice, split(judo, next, "2027-03-30T19:00", "2027-03-30T20:00", inCalendar(cal))...)

	byID := map[string]Event{}
	for _, e := range findCalendar(f.calendars(t, f.alice), cal).Events {
		byID[e.ID] = e
	}
	first, second := byID[judo], byID[next]
	if !slices.Contains(first.Exdates, "2027-03-23T18:45") || len(first.Comments) != 1 || *first.Comments[0].RecurrenceID != "2027-03-16T18:45" {
		t.Errorf("first half: %+v", first)
	}
	if !slices.Equal(second.Exdates, []string{"2027-04-13T19:00"}) || len(second.Comments) != 1 || *second.Comments[0].RecurrenceID != "2027-04-06T19:00" {
		t.Errorf("second half: %+v", second)
	}
	if e := byID[cup]; e.RecurrenceOf == nil || *e.RecurrenceOf != next || *e.RecurrenceID != "2027-04-20T19:00" || e.Start != "2027-04-21T14:00" {
		t.Errorf("moved date: %+v", e)
	}
	if e := byID[usual]; e.RecurrenceOf == nil || *e.RecurrenceID != "2027-04-27T19:00" || e.Start != "2027-04-27T19:00" || e.End != "2027-04-27T20:00" {
		t.Errorf("date at the usual time: %+v", e)
	}
	f.wantRing(t, "2027-03-16T18:45", "2027-03-16T18:45")
	f.wantRing(t, "2027-03-23T18:45")
	f.wantRing(t, "2027-04-06T19:00", "2027-04-06T19:00")
	f.wantRing(t, "2027-04-13T19:00")
	f.wantRing(t, "2027-04-20T19:00")
	f.wantRing(t, "2027-04-21T14:00", "2027-04-21T14:00")
}

// A phone that knew a calendar gets what is shared with it later.
func TestSharingReachesDevicesThatKnowTheCalendar(t *testing.T) {
	f := newFamily(t)
	cal := f.newCalendar(t, f.alice)
	f.newEvent(t, f.alice, cal, withTitle("Bob's"), at("2027-03-10T10:00", "2027-03-10T11:00"), forPeople(f.bob.ID))
	f.newEvent(t, f.alice, cal, withTitle("Other"), at("2027-03-11T10:00", "2027-03-11T11:00"))
	series := f.newEvent(t, f.alice, cal, withTitle("Series"), at("2027-03-16T18:30", "2027-03-16T19:30"), repeating("FREQ=WEEKLY"))
	f.syncApplied(t, f.alice, mut(MutationCreateEvent, id.New(), occurrence(series, "2027-03-23T18:30"), withTitle("Moved"), at("2027-03-24T10:00", "2027-03-24T11:00")))
	known := knownCalendars(f.calendars(t, f.bob))
	got := func(change Mutation) int {
		t.Helper()
		f.syncApplied(t, f.alice, change)
		res := f.calendars(t, f.bob, known...)
		known = knownCalendars(res)
		return len(findCalendar(res, cal).Events)
	}
	if n := got(mut(MutationUpdateEvent, series, forPeople(f.bob.ID))); n != 2 {
		t.Errorf("added to a series: got %d events, want it and its changed date", n)
	}
	if n := got(mut(MutationUpdateCalendar, cal, sharedWith(Principal{Type: PrincipalHousehold, ID: f.thelen.ID}))); n != 4 {
		t.Errorf("calendar shared: got %d events, want 4", n)
	}
}

// Having left a group must not block every later save of what was shared with it.
func TestSavingAfterLeavingAGroup(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	group := must[Group](t)(f.s.CreateGroup(ctx, f.gina.ID, "Friends", []string{f.bob.ID}))
	audience := []Principal{{Type: PrincipalGroup, ID: group.ID}, {Type: PrincipalHousehold, ID: f.thelen.ID}}
	cal := f.newCalendar(t, f.bob, audience...)
	list := id.New()
	f.syncApplied(t, f.bob, mut(MutationCreateList, list, ofKind(ListTodo), withTitle("L"), sharedWith(audience...)))
	birth := ProfileUpdate{Birthdate: ptr("1980-01-02"), SetBirthdate: true, BirthdateAudience: &audience}
	must[User](t)(f.s.UpdateProfile(ctx, f.bob.ID, birth))
	if err := f.s.RemoveGroupMember(ctx, group.ID, f.bob.ID, f.bob.ID); err != nil {
		t.Fatal(err)
	}
	save := func() {
		t.Helper()
		f.syncApplied(t, f.bob, mut(MutationUpdateCalendar, cal, withTitle("New"), sharedWith(audience...)), mut(MutationUpdateList, list, withTitle("New"), sharedWith(audience...)))
		must[User](t)(f.s.UpdateProfile(ctx, f.bob.ID, birth))
	}
	save()
	if err := f.s.DeleteGroup(ctx, group.ID, f.gina.ID); err != nil {
		t.Fatal(err)
	}
	save()
	f.wantCode(t, "newly, with a group he isn't in", f.bob, refused,
		mut(MutationUpdateCalendar, cal, sharedWith(Principal{Type: PrincipalGroup, ID: f.grandkids.ID})))
}

// No answer may tell the recipient of a gift list that a wish is reserved.
func TestRecipientCannotProbeReservations(t *testing.T) {
	f := newFamily(t)
	list := id.New()
	free, taken := id.New(), id.New()
	f.syncApplied(t, f.alice, mut(MutationCreateList, list, ofKind(ListGift), withTitle("W")),
		mut(MutationCreateItem, free, inList(list), withText("free"), withPos("a")), mut(MutationCreateItem, taken, inList(list), withText("taken"), withPos("b")))
	f.syncApplied(t, f.bob, mut(MutationReserveItem, taken))
	for range MaxItemPhotos {
		f.addPhoto(t, f.bob, taken)
	}
	for _, typ := range []string{MutationReserveItem, MutationUnreserveItem} {
		a, b := codes(f.sync(t, f.alice, nil, mut(typ, free))), codes(f.sync(t, f.alice, nil, mut(typ, taken)))
		if a[0] != b[0] {
			t.Errorf("%s: %s for a free wish, %s for a reserved one", typ, a[0], b[0])
		}
	}
	f.addPhoto(t, f.alice, taken) // though givers added as many as fit
	f.syncApplied(t, f.alice, mut(MutationDeleteItem, free), mut(MutationDeleteItem, taken))
	for _, m := range []func(string) Mutation{
		func(i string) Mutation { return mut(MutationUpdateItem, i, withText("x")) },
		func(i string) Mutation { return mut(MutationDeleteItem, i) },
	} {
		a, b := codes(f.sync(t, f.alice, nil, m(free))), codes(f.sync(t, f.alice, nil, m(taken)))
		if a[0] != "rejected:not_found" || b[0] != a[0] {
			t.Errorf("after deleting: %s for a free wish, %s for a reserved one", a[0], b[0])
		}
	}
}

func TestChildOfferedToTwoAddresses(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	for _, email := range []string{"typo@example.com", "leo@example.com"} {
		must[Invitation](t)(f.s.CreateInvitation(ctx, f.thelen.ID, f.alice.ID, email, RoleMember, f.leo.ID))
	}
	if u := must[User](t)(f.s.SignIn(ctx, "leo@example.com")); u.ID != f.leo.ID {
		t.Fatalf("%+v", u)
	}
	if _, err := f.s.SignIn(ctx, "typo@example.com"); !errors.Is(err, ErrNotInvited) {
		t.Errorf("the other address: %v", err)
	}
	must[Invitation](t)(f.s.CreateInvitation(ctx, f.thelen.ID, f.alice.ID, "typo@example.com", RoleMember, ""))
	must[User](t)(f.s.SignIn(ctx, "typo@example.com"))
}

func TestNewGuardianMayEditWishes(t *testing.T) {
	f := newFamily(t)
	list := id.New()
	f.syncApplied(t, f.alice, mut(MutationCreateList, list, ofKind(ListGift), withTitle("W"), forRecipient(f.leo.ID)))
	known := knownFrom(f.sync(t, f.bob, nil))
	must[Person](t)(f.s.AddGuardian(context.Background(), f.alice.ID, f.leo.ID, f.bob.ID))
	if l := findList(f.sync(t, f.bob, known), list); l == nil || !l.CanEditItems {
		t.Errorf("his phone still has %+v", l)
	}
}

// An all-day event has started at midnight, yet a change that morning still matters.
func TestChangesToTodaysAllDayEvent(t *testing.T) {
	f := newFamily(t)
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob, f.gina)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	trip := f.newEvent(t, f.alice, cal, withTitle("Trip"), at("2027-03-10", "2027-03-10"), allDay)
	f.syncApplied(t, f.bob, mut(MutationSetAlarms, trip, withAlarms(360)))
	f.clock(t, "2027-03-10T08:00")
	f.syncApplied(t, f.alice, mut(MutationUpdateEvent, trip, atPlace("Station"), forPeople(f.gina.ID)))
	f.wantTold(t, "2027-03-10T08:02", "added gina Trip", "changed bob Trip 2027-03-10–2027-03-10 time:false place:true")
}
