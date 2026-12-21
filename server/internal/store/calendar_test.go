package store

import (
	"context"
	"slices"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

func withColor(c string) func(*Mutation)   { return func(m *Mutation) { m.Color = &c } }
func inCalendar(id string) func(*Mutation) { return func(m *Mutation) { m.CalendarID = id } }
func at(start, end string) func(*Mutation) {
	return func(m *Mutation) {
		zone := "Europe/Brussels"
		m.Start, m.End, m.TimeZone = &start, &end, &zone
	}
}
func repeating(rule string) func(*Mutation) {
	return func(m *Mutation) { m.RRule, m.SetRRule = &rule, true }
}
func forPeople(ids ...string) func(*Mutation) { return func(m *Mutation) { m.Participants = &ids } }
func visibleTo(p ...Principal) func(*Mutation) {
	return func(m *Mutation) {
		custom := true
		m.CustomAudience, m.Audience = &custom, &p
	}
}
func occurrence(series, recurrenceID string) func(*Mutation) {
	return func(m *Mutation) { m.RecurrenceOf, m.RecurrenceID = series, recurrenceID }
}

func (f *family) calendars(t *testing.T, u User, known ...KnownList) SyncResult {
	t.Helper()
	res, err := f.s.Sync(context.Background(), u.ID, SyncInput{Calendars: known})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func findCalendar(res SyncResult, id string) *Calendar {
	for i := range res.Calendars {
		if res.Calendars[i].ID == id {
			return &res.Calendars[i]
		}
	}
	return nil
}

func knownCalendars(res SyncResult) []KnownList {
	out := []KnownList{}
	for _, c := range res.Calendars {
		out = append(out, KnownList{ID: c.ID, Version: c.Version})
	}
	return out
}

func (f *family) newCalendar(t *testing.T, u User, audience ...Principal) string {
	t.Helper()
	calID := id.New()
	f.syncApplied(t, u, mut(MutationCreateCalendar, calID, withTitle("Agenda"), withColor("#3B82F6"), sharedWith(audience...)))
	return calID
}

func (f *family) newEvent(t *testing.T, u User, calID string, opts ...func(*Mutation)) string {
	t.Helper()
	eventID := id.New()
	all := append([]func(*Mutation){inCalendar(calID), withTitle("Event"), at("2027-01-10T10:00", "2027-01-10T11:00")}, opts...)
	f.syncApplied(t, u, mut(MutationCreateEvent, eventID, all...))
	return eventID
}

func eventIDs(c *Calendar) []string {
	if c == nil {
		return nil
	}
	ids := slices.Clone(c.EventIDs)
	slices.Sort(ids)
	return ids
}

func sorted(ids ...string) []string {
	slices.Sort(ids)
	return ids
}

func TestCalendarVisibility(t *testing.T) {
	f := newFamily(t)
	family := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	shared := f.newEvent(t, f.alice, family)
	private := f.newEvent(t, f.alice, family, visibleTo())

	personal := f.newCalendar(t, f.alice)
	forBob := f.newEvent(t, f.alice, personal, forPeople(f.bob.ID))
	forGina := f.newEvent(t, f.alice, personal, visibleTo(Principal{Type: PrincipalUser, ID: f.gina.ID}))
	f.newEvent(t, f.alice, personal)

	ginas := f.newCalendar(t, f.gina)
	leosEvent := f.newEvent(t, f.gina, ginas, forPeople(f.leo.ID))

	tests := []struct {
		who  User
		cal  string
		want []string // nil: calendar not visible
		add  bool
	}{
		{f.alice, family, sorted(shared, private), true},
		{f.bob, family, []string{shared}, true},
		{f.gina, family, []string{shared}, true},
		{f.carol, family, nil, false},
		{f.bob, personal, []string{forBob}, false},
		{f.gina, personal, []string{forGina}, false},
		{f.dave, personal, nil, false},
		{f.alice, ginas, []string{leosEvent}, false}, // guardian of a participant
		{f.bob, ginas, nil, false},
	}
	for _, tc := range tests {
		c := findCalendar(f.calendars(t, tc.who), tc.cal)
		if got := eventIDs(c); !slices.Equal(got, tc.want) {
			t.Errorf("%s in %s: events %v, want %v", tc.who.Email, tc.cal, got, tc.want)
			continue
		}
		if c != nil && c.CanAddEvents != tc.add {
			t.Errorf("%s in %s: canAddEvents %v", tc.who.Email, tc.cal, c.CanAddEvents)
		}
	}
}

func TestCalendarRights(t *testing.T) {
	f := newFamily(t)
	family := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	personal := f.newCalendar(t, f.alice)
	event := f.newEvent(t, f.alice, family)
	f.newEvent(t, f.alice, personal, forPeople(f.bob.ID))

	tests := []struct {
		name string
		who  User
		m    Mutation
		want string
	}{
		{"member edits", f.bob, mut(MutationUpdateEvent, event, withTitle("Changed"), at("2027-01-10T14:00", "2027-01-10T15:00")), "applied:"},
		{"member can't delete", f.bob, mut(MutationDeleteEvent, event), "rejected:forbidden"},
		{"member can't reshare", f.bob, mut(MutationUpdateEvent, event, visibleTo()), "rejected:forbidden"},
		{"member can't move", f.bob, mut(MutationUpdateEvent, event, inCalendar(personal)), "rejected:forbidden"},
		{"dates need allDay", f.gina, mut(MutationCreateEvent, id.New(), inCalendar(family), withTitle("Gina"), at("2027-02-01", "2027-02-01")), "rejected:invalid_request"},
		{"outsider", f.carol, mut(MutationCreateEvent, id.New(), inCalendar(family), withTitle("X"), at("2027-01-10T10:00", "2027-01-10T11:00")), "rejected:not_found"},
		{"participant can't add", f.bob, mut(MutationCreateEvent, id.New(), inCalendar(personal), withTitle("X"), at("2027-01-10T10:00", "2027-01-10T11:00")), "rejected:forbidden"},
		{"member can't rename calendar", f.bob, mut(MutationUpdateCalendar, family, withTitle("Mine")), "rejected:forbidden"},
		{"ends before it starts", f.alice, mut(MutationUpdateEvent, event, at("2027-01-10T14:00", "2027-01-10T13:00")), "rejected:invalid_request"},
		{"unknown zone", f.alice, mut(MutationCreateEvent, id.New(), inCalendar(family), withTitle("X"), func(m *Mutation) {
			s, e, z := "2027-01-10T10:00", "2027-01-10T11:00", "Mars/Olympus"
			m.Start, m.End, m.TimeZone = &s, &e, &z
		}), "rejected:invalid_request"},
		{"hourly", f.alice, mut(MutationUpdateEvent, event, repeating("FREQ=HOURLY")), "rejected:invalid_request"},
		{"stranger as participant", f.alice, mut(MutationUpdateEvent, event, forPeople(f.carol.ID)), "rejected:invalid_request"},
		{"bad color", f.alice, mut(MutationCreateCalendar, id.New(), withTitle("X"), withColor("blue"), sharedWith()), "rejected:invalid_request"},
		{"owner deletes", f.alice, mut(MutationDeleteEvent, event), "applied:"},
	}
	for _, tc := range tests {
		if got := codes(f.sync(t, tc.who, nil, tc.m)); got[0] != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got[0], tc.want)
		}
	}

	// An all-day event needs dates, not times: Gina's attempt above used dates without allDay.
	allDay := true
	f.syncApplied(t, f.gina, mut(MutationCreateEvent, id.New(), inCalendar(family), withTitle("Congé"),
		at("2027-02-01", "2027-02-03"), func(m *Mutation) { m.AllDay = &allDay }))

	known := knownCalendars(f.calendars(t, f.bob))
	f.syncApplied(t, f.alice, mut(MutationDeleteCalendar, family))
	if res := f.calendars(t, f.bob, known...); !slices.Contains(res.RevokedCalendars, family) {
		t.Fatalf("deleted calendar should be revoked: %v", res.RevokedCalendars)
	}
}

func TestRepeatingEventExceptions(t *testing.T) {
	f := newFamily(t)
	family := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	series := f.newEvent(t, f.alice, family, at("2027-03-16T18:30", "2027-03-16T19:30"), repeating("FREQ=WEEKLY;BYDAY=TU"))
	moved := id.New()

	tests := []struct {
		name string
		who  User
		m    Mutation
		want string
	}{
		{"change one occurrence", f.bob, mut(MutationCreateEvent, moved, occurrence(series, "2027-03-23T18:30"), withTitle("Later"), at("2027-03-23T19:00", "2027-03-23T20:00")), "applied:"},
		{"twice", f.bob, mut(MutationCreateEvent, id.New(), occurrence(series, "2027-03-23T18:30"), withTitle("Again"), at("2027-03-23T19:00", "2027-03-23T20:00")), "rejected:already_exists"},
		{"not an occurrence", f.bob, mut(MutationCreateEvent, id.New(), occurrence(series, "2027-03-24T18:30"), withTitle("X"), at("2027-03-24T19:00", "2027-03-24T20:00")), "rejected:invalid_request"},
		{"member can't remove one", f.bob, mut(MutationExcludeOccurrence, series, func(m *Mutation) { m.RecurrenceID = "2027-03-30T18:30" }), "rejected:forbidden"},
		{"creator removes one", f.alice, mut(MutationExcludeOccurrence, series, func(m *Mutation) { m.RecurrenceID = "2027-03-30T18:30" }), "applied:"},
		{"removed can't be changed", f.bob, mut(MutationCreateEvent, id.New(), occurrence(series, "2027-03-30T18:30"), withTitle("X"), at("2027-03-30T19:00", "2027-03-30T20:00")), "rejected:invalid_request"},
		{"an occurrence doesn't repeat", f.bob, mut(MutationUpdateEvent, moved, repeating("FREQ=DAILY")), "rejected:invalid_request"},
	}
	for _, tc := range tests {
		if got := codes(f.sync(t, tc.who, nil, tc.m)); got[0] != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got[0], tc.want)
		}
	}

	c := findCalendar(f.calendars(t, f.alice), family)
	for _, e := range c.Events {
		switch e.ID {
		case series:
			if !slices.Equal(e.Exdates, []string{"2027-03-30T18:30"}) || e.RRule == nil {
				t.Errorf("series: %+v", e)
			}
		case moved:
			if e.RecurrenceOf == nil || *e.RecurrenceOf != series || e.CanShare {
				t.Errorf("occurrence: %+v", e)
			}
		}
	}

	// Moving the series to Wednesdays: the changed Tuesday no longer exists.
	f.syncApplied(t, f.alice, mut(MutationUpdateEvent, series, at("2027-03-17T18:30", "2027-03-17T19:30"), repeating("FREQ=WEEKLY;BYDAY=WE")))
	if got := eventIDs(findCalendar(f.calendars(t, f.alice), family)); !slices.Equal(got, []string{series}) {
		t.Fatalf("after moving the series: %v", got)
	}
	keep := id.New()
	f.syncApplied(t, f.bob, mut(MutationCreateEvent, keep, occurrence(series, "2027-03-24T18:30"), withTitle("Wed"), at("2027-03-24T20:00", "2027-03-24T21:00")))
	f.syncApplied(t, f.alice, mut(MutationDeleteEvent, series))
	if got := eventIDs(findCalendar(f.calendars(t, f.alice), family)); len(got) != 0 {
		t.Fatalf("deleting a series deletes its changed occurrences: %v", got)
	}
}

func TestCalendarDeltaSync(t *testing.T) {
	f := newFamily(t)
	family := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	a, b, gone := f.newEvent(t, f.alice, family), f.newEvent(t, f.alice, family), f.newEvent(t, f.alice, family)

	first := f.calendars(t, f.alice)
	if c := findCalendar(first, family); !c.Full || len(c.Events) != 3 {
		t.Fatalf("first sync is full: %+v", c)
	}
	known := knownCalendars(first)
	if res := f.calendars(t, f.alice, known...); len(res.Calendars) != 0 {
		t.Fatalf("nothing changed: %+v", res.Calendars)
	}

	f.syncApplied(t, f.bob, mut(MutationUpdateEvent, b, withTitle("Renamed")))
	f.syncApplied(t, f.alice, mut(MutationDeleteEvent, gone))
	c := findCalendar(f.calendars(t, f.alice, known...), family)
	if c == nil || c.Full || len(c.Events) != 1 || c.Events[0].ID != b || c.Events[0].Title != "Renamed" {
		t.Fatalf("only the renamed event: %+v", c)
	}
	if got := eventIDs(c); !slices.Equal(got, sorted(a, b)) {
		t.Fatalf("eventIds drop the deleted event: %v", got)
	}
}

// Losing a household hides events without changing their calendar: the next sync resends it in full.
func TestLeavingAHouseholdHidesItsEvents(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	personal := f.newCalendar(t, f.alice)
	forBob := f.newEvent(t, f.alice, personal, forPeople(f.bob.ID))
	forThelen := f.newEvent(t, f.alice, personal, visibleTo(Principal{Type: PrincipalHousehold, ID: f.thelen.ID}))

	before := f.calendars(t, f.bob)
	if got := eventIDs(findCalendar(before, personal)); !slices.Equal(got, sorted(forBob, forThelen)) {
		t.Fatalf("bob sees both: %v", got)
	}
	if err := f.s.RemoveMember(ctx, f.thelen.ID, f.bob.ID, f.alice.ID); err != nil {
		t.Fatal(err)
	}
	after := f.calendars(t, f.bob, knownCalendars(before)...)
	c := findCalendar(after, personal)
	if c == nil || !c.Full || !slices.Equal(c.EventIDs, []string{forBob}) {
		t.Fatalf("bob keeps only his own event: %+v", c)
	}
	if res := f.calendars(t, f.bob, knownCalendars(after)...); len(res.Calendars) != 0 {
		t.Fatalf("and then nothing more: %+v", res.Calendars)
	}
}
