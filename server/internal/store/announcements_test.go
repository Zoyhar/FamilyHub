package store

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

// told runs the scheduler and sums up what goes out as "kind who title [detail]", sorted.
func (f *family) told(t *testing.T, at string) []string {
	t.Helper()
	names := map[string]string{f.alice.ID: "alice", f.bob.ID: "bob", f.carol.ID: "carol", f.dave.ID: "dave", f.gina.ID: "gina"}
	out := []string{}
	for _, n := range f.ring(t, at) {
		v := fmt.Sprintf("%s %s %s", n.Kind, names[n.UserID], n.Title)
		switch n.Kind {
		case NotifyChanged:
			v += fmt.Sprintf(" %s–%s time:%t place:%t", n.StartWall, n.EndWall, n.TimeChanged, n.PlaceChanged)
		case NotifyCancelled:
			v += " " + n.StartWall
			if n.Following {
				v += " and later"
			}
		case NotifyBirthday:
			v += fmt.Sprintf(" %s %d", n.StartWall, n.Turns)
		case NotifyAssigned, NotifyDue:
			if n.StartWall != "" {
				v += " " + n.StartWall
			}
			if n.About != "" {
				v += " for " + n.About
			}
		}
		out = append(out, v)
	}
	slices.Sort(out)
	return out
}

func (f *family) wantTold(t *testing.T, at string, want ...string) {
	t.Helper()
	if got := f.told(t, at); !slices.Equal(got, want) && len(got)+len(want) > 0 {
		t.Errorf("at %s:\n got %q\nwant %q", at, got, want)
	}
}

func atPlace(v string) func(*Mutation) { return func(m *Mutation) { m.Location = &v } }

func TestChangedEvents(t *testing.T) {
	f := newFamily(t)
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob, f.gina)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	choir := f.newEvent(t, f.alice, cal, withTitle("Choir"), at("2027-03-20T15:00", "2027-03-20T16:00"), atPlace("Hall"), withAlarms(60))
	f.syncApplied(t, f.bob, mut(MutationSetAlarms, choir, withAlarms(30)))
	edit := func(who User, target string, opts ...func(*Mutation)) {
		t.Helper()
		f.syncApplied(t, who, mut(MutationUpdateEvent, target, opts...))
	}

	// Neither other fields nor saving the same values count; who made the change isn't told, nor who has no reminder.
	edit(f.alice, choir, withTitle("Choir!"), at("2027-03-20T15:00", "2027-03-20T16:00"), atPlace("Hall"))
	f.wantTold(t, "2027-03-01T12:05")
	edit(f.alice, choir, at("2027-03-20T17:00", "2027-03-20T18:30"))
	edit(f.alice, choir, atPlace("Church"))
	f.wantTold(t, "2027-03-01T12:07", "changed bob Choir! 2027-03-20T17:00–2027-03-20T18:30 time:true place:true")
	f.wantTold(t, "2027-03-01T12:10")

	// Put back before anyone heard of it.
	edit(f.gina, choir, atPlace("School"))
	edit(f.gina, choir, atPlace("Church"))
	f.wantTold(t, "2027-03-01T12:15")
	edit(f.gina, choir, atPlace("School"))
	f.wantTold(t, "2027-03-01T12:20", "changed alice Choir! 2027-03-20T17:00–2027-03-20T18:30 time:false place:true",
		"changed bob Choir! 2027-03-20T17:00–2027-03-20T18:30 time:false place:true")

	// Not at night, not once it is over, not when switched off.
	f.clock(t, "2027-03-01T23:00")
	edit(f.alice, choir, at("2027-03-20T18:00", "2027-03-20T19:00"))
	f.wantTold(t, "2027-03-01T23:30")
	f.wantTold(t, "2027-03-02T07:00", "changed bob Choir! 2027-03-20T18:00–2027-03-20T19:00 time:true place:false")
	edit(f.alice, choir, at("2027-02-20T18:00", "2027-02-20T19:00"))
	f.wantTold(t, "2027-03-02T07:05")
	must[NotificationSettings](t)(f.s.UpdateNotificationSettings(context.Background(), f.bob.ID, NotificationSettings{Morning: "09:00"}))
	edit(f.alice, choir, at("2027-03-21T18:00", "2027-03-21T19:00"))
	f.wantTold(t, "2027-03-02T07:10")
}

func TestChangedSeries(t *testing.T) {
	f := newFamily(t)
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	judo := f.newEvent(t, f.alice, cal, withTitle("Judo"), at("2027-03-16T18:30", "2027-03-16T19:30"), repeating("FREQ=WEEKLY"), atPlace("Hall"))
	f.syncApplied(t, f.bob, mut(MutationSetAlarms, judo, withAlarms(30)))

	// One date: only a new time or place is news.
	f.syncApplied(t, f.alice,
		mut(MutationCreateEvent, id.New(), occurrence(judo, "2027-03-23T18:30"), withTitle("Judo exam"), at("2027-03-23T18:30", "2027-03-23T19:30"), atPlace("Hall")),
		mut(MutationCreateEvent, id.New(), occurrence(judo, "2027-03-30T18:30"), withTitle("Judo cup"), at("2027-03-31T14:00", "2027-03-31T17:00"), atPlace("Hall")))
	f.wantTold(t, "2027-03-01T12:02", "changed bob Judo cup 2027-03-31T14:00–2027-03-31T17:00 time:true place:false")

	// From a date on: the first half ends, which isn't news by itself.
	split := func(from User, series, until, wall, end, place string) string {
		t.Helper()
		next := id.New()
		f.syncApplied(t, from, mut(MutationUpdateEvent, series, repeating("FREQ=WEEKLY;UNTIL="+until)),
			mut(MutationCreateEvent, next, inCalendar(cal), withTitle("Judo"), at(wall, end), repeating("FREQ=WEEKLY"), atPlace(place),
				func(m *Mutation) { m.ContinuesEvent = series }))
		return next
	}
	second := split(f.alice, judo, "20270412T182900Z", "2027-04-13T18:30", "2027-04-13T19:30", "Hall")
	f.wantTold(t, "2027-03-01T12:10")
	third := split(f.alice, second, "20270426T182900Z", "2027-04-27T18:30", "2027-04-27T19:30", "Gym")
	f.wantTold(t, "2027-03-01T12:20", "changed bob Judo 2027-04-27T18:30–2027-04-27T19:30 time:false place:true")
	split(f.alice, third, "20270510T182900Z", "2027-05-12T18:30", "2027-05-12T19:30", "Gym") // Wednesdays
	f.wantTold(t, "2027-03-01T12:30", "changed bob Judo 2027-05-12T18:30–2027-05-12T19:30 time:true place:false")
}

func TestCancelledEvents(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob, f.gina)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	// Bob has a reminder on all of them, Gina on none.
	event := func(title, start, end string, opts ...func(*Mutation)) string {
		t.Helper()
		v := f.newEvent(t, f.alice, cal, append([]func(*Mutation){at(start, end), withTitle(title), withAlarms(60)}, opts...)...)
		f.syncApplied(t, f.bob, mut(MutationSetAlarms, v, withAlarms(5)))
		return v
	}
	remove := func(target string) { t.Helper(); f.syncApplied(t, f.alice, mut(MutationDeleteEvent, target)) }

	soon := event("Soon", "2027-03-08T11:00", "2027-03-08T12:00")
	late := event("Late", "2027-03-08T13:00", "2027-03-08T14:00")
	past := event("Past", "2027-03-01T10:00", "2027-03-01T13:00")
	fair := event("Fair", "2027-03-01", "2027-03-01", allDay)
	for _, e := range []string{soon, late, past, fair} {
		remove(e)
	}
	f.wantTold(t, "2027-03-01T12:02", "cancelled bob Fair 2027-03-01", "cancelled bob Soon 2027-03-08T11:00")

	// A series: some dates, one that had moved, the rest, all of it.
	until := func(series, v string) {
		t.Helper()
		f.syncApplied(t, f.alice, mut(MutationUpdateEvent, series, repeating("FREQ=DAILY;UNTIL="+v)))
	}
	skip := func(series, wall string) {
		t.Helper()
		f.syncApplied(t, f.alice, mut(MutationExcludeOccurrence, series, func(m *Mutation) { m.RecurrenceID = wall }))
	}
	judo := event("Judo", "2027-03-02T18:00", "2027-03-02T19:00", repeating("FREQ=DAILY"))
	f.syncApplied(t, f.bob, mut(MutationCreateEvent, id.New(), occurrence(judo, "2027-03-04T18:00"), withTitle("Judo cup"), at("2027-03-05T14:00", "2027-03-05T15:00")))
	f.wantTold(t, "2027-03-01T12:05", "changed alice Judo cup 2027-03-05T14:00–2027-03-05T15:00 time:true place:false")
	skip(judo, "2027-03-03T18:00")
	skip(judo, "2027-03-04T18:00")
	skip(judo, "2027-03-20T18:00")
	f.wantTold(t, "2027-03-01T12:10", "cancelled bob Judo 2027-03-03T18:00", "cancelled bob Judo cup 2027-03-05T14:00")
	until(judo, "20270320T170000Z")
	f.wantTold(t, "2027-03-01T12:15")
	until(judo, "20270305T180000Z")
	f.wantTold(t, "2027-03-01T12:20", "cancelled bob Judo 2027-03-06T18:00 and later")
	until(judo, "20270304T170000Z")
	until(judo, "20270305T180000Z") // changed her mind
	f.wantTold(t, "2027-03-01T12:25")

	// Continued by another series: a change at most.
	swim := event("Swim", "2027-03-02T08:00", "2027-03-02T09:00", repeating("FREQ=DAILY"))
	until(swim, "20270303T080000Z")
	f.syncApplied(t, f.alice, mut(MutationCreateEvent, id.New(), inCalendar(cal), withTitle("Swim"), at("2027-03-04T08:00", "2027-03-04T09:00"),
		repeating("FREQ=DAILY"), func(m *Mutation) { m.ContinuesEvent = swim }))
	f.wantTold(t, "2027-03-01T12:30")

	// With its calendar; and nothing for who no longer has access.
	f.syncApplied(t, f.bob, mut(MutationSetAlarms, judo, withAlarms()))
	f.syncApplied(t, f.alice, mut(MutationDeleteCalendar, cal))
	f.wantTold(t, "2027-03-01T12:35", "cancelled bob Swim 2027-03-02T08:00", "cancelled bob Swim 2027-03-04T08:00")
	cal = f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	party := event("Party", "2027-03-02T20:00", "2027-03-02T21:00")
	if err := f.s.RemoveMember(ctx, f.thelen.ID, f.alice.ID, f.bob.ID); err != nil {
		t.Fatal(err)
	}
	remove(party)
	f.wantTold(t, "2027-03-01T12:40")
}

func TestTodoNotifications(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob, f.gina, f.carol)
	list := id.New()
	f.syncApplied(t, f.bob, mut(MutationCreateList, list, ofKind(ListTodo), withTitle("Home"), sharedWith(Principal{Type: PrincipalHousehold, ID: f.thelen.ID})))
	item := func(who User, text string, opts ...func(*Mutation)) string {
		t.Helper()
		v := id.New()
		f.syncApplied(t, who, mut(MutationCreateItem, v, append([]func(*Mutation){inList(list), withText(text), withPos("a0")}, opts...)...))
		return v
	}

	// To oneself is silent; a child's goes to who looks after them; nothing leaks to who can't see the list.
	item(f.bob, "Mine", assignedTo(&f.bob.ID))
	bins := item(f.bob, "Bins", assignedTo(&f.alice.ID), dueOn(ptr("2027-03-04")))
	item(f.bob, "Tidy up", assignedTo(&f.leo.ID), dueOn(ptr("2027-03-04")))
	item(f.gina, "Hidden", assignedTo(&f.carol.ID))
	ticked := item(f.bob, "Ticked", assignedTo(&f.alice.ID))
	f.syncApplied(t, f.bob, mut(MutationUpdateItem, ticked, withChecked(true)))
	f.wantTold(t, "2027-03-01T12:02", "assigned alice Bins 2027-03-04", "assigned alice Tidy up 2027-03-04 for Leo")

	// The same person again is no news; someone else is, unless it is taken back at once.
	f.syncApplied(t, f.bob, mut(MutationUpdateItem, bins, assignedTo(&f.alice.ID)))
	f.wantTold(t, "2027-03-01T12:10")
	f.syncApplied(t, f.bob, mut(MutationUpdateItem, bins, assignedTo(&f.gina.ID)))
	f.syncApplied(t, f.bob, mut(MutationUpdateItem, bins, assignedTo(&f.alice.ID)))
	f.wantTold(t, "2027-03-01T12:20", "assigned alice Bins 2027-03-04")

	// The day it is due: once, at nine. Unassigned ones remind nobody.
	item(f.gina, "Nobody", dueOn(ptr("2027-03-04")))
	item(f.gina, "Call", assignedTo(&f.gina.ID), dueOn(ptr("2027-03-04")))
	item(f.gina, "Later", assignedTo(&f.gina.ID), dueOn(ptr("2027-03-05")))
	item(f.bob, "Done", assignedTo(&f.bob.ID), dueOn(ptr("2027-03-04")), withChecked(true))
	f.wantTold(t, "2027-03-04T08:59")
	f.wantTold(t, "2027-03-04T09:00", "due alice Bins 2027-03-04", "due alice Tidy up 2027-03-04 for Leo", "due gina Call 2027-03-04")
	item(f.gina, "Right now", assignedTo(&f.gina.ID), dueOn(ptr("2027-03-04")))
	f.wantTold(t, "2027-03-04T09:10")

	must[NotificationSettings](t)(f.s.UpdateNotificationSettings(ctx, f.gina.ID, NotificationSettings{Todos: false, Morning: "09:00"}))
	f.wantTold(t, "2027-03-05T09:00")
}

func TestBirthdayNotifications(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	f.device(t, f.alice, f.bob, f.carol, f.gina)
	settings := func(u User, n NotificationSettings) {
		t.Helper()
		must[NotificationSettings](t)(f.s.UpdateNotificationSettings(ctx, u.ID, n))
	}

	// Leo, born 2018-05-02, is shared with the Thelens only: Carol isn't one of them.
	f.wantTold(t, "2027-04-25T08:59")
	f.wantTold(t, "2027-04-25T09:00", "birthday alice Leo 2027-05-02 9", "birthday bob Leo 2027-05-02 9", "birthday gina Leo 2027-05-02 9")
	f.wantTold(t, "2027-04-25T09:01")
	settings(f.bob, NotificationSettings{Birthdays: false, Morning: "09:00"})
	settings(f.gina, NotificationSettings{Birthdays: true, Morning: "07:30"})
	f.wantTold(t, "2027-05-02T07:30", "birthday gina Leo 2027-05-02 9")
	f.wantTold(t, "2027-05-02T11:30", "birthday alice Leo 2027-05-02 9") // the server was off
	f.wantTold(t, "2028-04-25T09:00", "birthday alice Leo 2028-05-02 10")

	// Too late in the day to be of use.
	f.wantTold(t, "2028-05-02T12:30")
}

func TestTurns(t *testing.T) {
	for _, tc := range []struct {
		born, day string
		want      int
	}{
		{"2018-05-02", "2027-05-02", 9}, {"2018-05-02", "2027-05-03", 0}, {"2018-05-02", "2018-05-02", 0},
		{"2016-02-29", "2028-02-29", 12}, {"2016-02-29", "2027-02-28", 11}, {"2016-02-29", "2028-02-28", 0}, {"2016-02-29", "2027-03-01", 0},
	} {
		if got := turns(tc.born, tc.day); got != tc.want {
			t.Errorf("born %s, on %s: %d, want %d", tc.born, tc.day, got, tc.want)
		}
	}
}

func TestNotificationSettingsRules(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	if n := must[NotificationSettings](t)(f.s.NotificationSettings(ctx, f.alice.ID)); !n.Changed || !n.Todos || !n.Birthdays || n.BirthdayDays != 7 || n.Morning != "09:00" {
		t.Errorf("defaults: %+v", n)
	}
	want := NotificationSettings{Changed: true, BirthdayDays: 14, Morning: "08:15", TimeZone: "Europe/Brussels"}
	if got := must[NotificationSettings](t)(f.s.UpdateNotificationSettings(ctx, f.alice.ID, want)); got != want {
		t.Errorf("stored %+v", got)
	}
	for _, bad := range []NotificationSettings{{}, {Morning: "9:00"}, {Morning: "25:00"}, {Morning: "09:00", BirthdayDays: 31}, {Morning: "09:00", BirthdayDays: -1}} {
		if _, err := f.s.UpdateNotificationSettings(ctx, f.alice.ID, bad); rejectionCode(err) != "invalid_request" {
			t.Errorf("%+v: %v", bad, err)
		}
	}
}
