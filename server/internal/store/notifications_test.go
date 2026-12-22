package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

func withAlarms(minutes ...int) func(*Mutation) { return func(m *Mutation) { m.Alarms = &minutes } }
func allDay(m *Mutation)                        { v := true; m.AllDay = &v }

// clock sets the time the store lives at, given in Brussels.
func (f *family) clock(t *testing.T, v string) {
	t.Helper()
	loc := must[*time.Location](t)(time.LoadLocation("Europe/Brussels"))
	now := must[time.Time](t)(time.ParseInLocation("2006-01-02T15:04", v, loc)).UTC()
	f.s.now = func() time.Time { return now }
}

func (f *family) device(t *testing.T, users ...User) {
	t.Helper()
	for _, u := range users {
		if err := f.s.SavePushSubscription(context.Background(), u.ID, PushSubscription{Endpoint: "https://push/" + u.ID, P256dh: "k", Auth: "a"}, "Europe/Brussels"); err != nil {
			t.Fatal(err)
		}
	}
}

// ring runs the scheduler at a moment and returns what goes out, marking it sent.
func (f *family) ring(t *testing.T, at string) []Notification {
	t.Helper()
	ctx := context.Background()
	f.clock(t, at)
	if err := f.s.QueueAlarms(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.s.QueueMorning(ctx); err != nil {
		t.Fatal(err)
	}
	out := must[[]Notification](t)(f.s.DueNotifications(ctx))
	for _, n := range out {
		if err := f.s.NotificationSent(ctx, n.Key); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func (f *family) wantRing(t *testing.T, at string, starts ...string) {
	t.Helper()
	got := []string{}
	for _, n := range f.ring(t, at) {
		got = append(got, n.StartWall)
	}
	if !slices.Equal(got, starts) && len(got)+len(starts) > 0 {
		t.Errorf("at %s: rang for %v, want %v", at, got, starts)
	}
}

// A weekly 18:30 keeps ringing at 17:30 local time across the change to summer time, skips what was
// removed and follows what was moved.
func TestAlarmsOfASeries(t *testing.T) {
	f := newFamily(t)
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	judo := f.newEvent(t, f.alice, cal, at("2027-03-16T18:30", "2027-03-16T19:30"), repeating("FREQ=WEEKLY;BYDAY=TU"), withAlarms(60))
	f.syncApplied(t, f.alice, mut(MutationExcludeOccurrence, judo, func(m *Mutation) { m.RecurrenceID = "2027-04-06T18:30" }))
	f.syncApplied(t, f.bob, mut(MutationCreateEvent, id.New(), occurrence(judo, "2027-04-13T18:30"), withTitle("Judo"), at("2027-04-14T10:00", "2027-04-14T11:00")))

	f.wantRing(t, "2027-03-16T17:29")
	f.wantRing(t, "2027-03-16T17:30", "2027-03-16T18:30")
	f.wantRing(t, "2027-03-16T17:31") // once only
	f.wantRing(t, "2027-03-30T17:30", "2027-03-30T18:30")
	f.wantRing(t, "2027-04-06T17:30")
	f.wantRing(t, "2027-04-13T17:30")
	f.wantRing(t, "2027-04-14T09:05", "2027-04-14T10:00") // the server was off for five minutes
	f.wantRing(t, "2027-04-20T18:00")                     // off for half an hour: too late to be useful
}

func TestAlarmRules(t *testing.T) {
	f := newFamily(t)
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob, f.carol)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	dentist := f.newEvent(t, f.alice, cal, at("2027-03-10T10:00", "2027-03-10T11:00"), withAlarms(60))
	fair := f.newEvent(t, f.alice, cal, at("2027-03-20", "2027-03-20"), allDay, withAlarms(360, -540))

	mine := func(u User, event string) []int {
		for _, e := range findCalendar(f.calendars(t, u), cal).Events {
			if e.ID == event {
				return e.Alarms
			}
		}
		t.Fatal("not visible")
		return nil
	}
	if a, b := mine(f.alice, dentist), mine(f.bob, dentist); !slices.Equal(a, []int{60}) || len(b) != 0 {
		t.Fatalf("alarms are personal: %v %v", a, b)
	}

	tests := []struct {
		name string
		who  User
		m    Mutation
		want string
	}{
		{"own alarm", f.bob, mut(MutationSetAlarms, dentist, withAlarms(10, 10)), "applied:"},
		{"after a timed event starts", f.bob, mut(MutationSetAlarms, dentist, withAlarms(-5)), "rejected:invalid_request"},
		{"five weeks before", f.bob, mut(MutationSetAlarms, dentist, withAlarms(5*7*24*60)), "rejected:invalid_request"},
		{"six of them", f.bob, mut(MutationSetAlarms, dentist, withAlarms(1, 2, 3, 4, 5, 6)), "rejected:invalid_request"},
		{"the day after an all-day event", f.bob, mut(MutationSetAlarms, fair, withAlarms(-24*60)), "rejected:invalid_request"},
		{"missing", f.bob, mut(MutationSetAlarms, dentist), "rejected:invalid_request"},
		{"outsider", f.carol, mut(MutationSetAlarms, dentist, withAlarms(10)), "rejected:not_found"},
	}
	for _, tc := range tests {
		if got := codes(f.sync(t, tc.who, nil, tc.m)); got[0] != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got[0], tc.want)
		}
	}

	// An alarm for a moment already past doesn't ring at once.
	f.clock(t, "2027-03-10T09:05")
	f.syncApplied(t, f.bob, mut(MutationSetAlarms, dentist, withAlarms(10, 60)))
	f.wantRing(t, "2027-03-10T09:06", "2027-03-10T10:00") // alice's own, 9:00
	f.wantRing(t, "2027-03-10T09:50", "2027-03-10T10:00") // bob's

	// Evening before at 18:00, and 9:00 on the day.
	f.wantRing(t, "2027-03-19T18:00", "2027-03-20")
	f.wantRing(t, "2027-03-20T09:00", "2027-03-20")

	// Becoming a timed event resets alarms that would mean something else.
	timed := false
	f.syncApplied(t, f.bob, mut(MutationUpdateEvent, fair, at("2027-03-27T14:00", "2027-03-27T15:00"), func(m *Mutation) { m.AllDay = &timed }))
	if got := mine(f.alice, fair); !slices.Equal(got, []int{60}) {
		t.Errorf("after becoming timed: %v", got)
	}

	// Alarms ring during quiet hours, but not for someone who left the household.
	early := f.newEvent(t, f.alice, cal, at("2027-04-01T06:30", "2027-04-01T07:00"), withAlarms(60))
	f.syncApplied(t, f.bob, mut(MutationSetAlarms, early, withAlarms(60)))
	if err := f.s.RemoveMember(context.Background(), f.thelen.ID, f.alice.ID, f.bob.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.ring(t, "2027-04-01T05:30"); len(got) != 1 || got[0].UserID != f.alice.ID {
		t.Errorf("early alarm: %+v", got)
	}
}

// Splitting a series keeps everyone's alarms and doesn't announce people who were already there.
func TestSplitSeriesKeepsAlarms(t *testing.T) {
	f := newFamily(t)
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	judo := f.newEvent(t, f.alice, cal, at("2027-03-16T18:30", "2027-03-16T19:30"), repeating("FREQ=WEEKLY"), forPeople(f.bob.ID))
	f.syncApplied(t, f.bob, mut(MutationSetAlarms, judo, withAlarms(30)))
	if got := f.ring(t, "2027-03-01T12:02"); len(got) != 1 || got[0].Kind != NotifyAdded {
		t.Fatalf("bob was added: %+v", got)
	}
	f.syncApplied(t, f.alice,
		mut(MutationUpdateEvent, judo, repeating("FREQ=WEEKLY;UNTIL=20270329T182900Z")),
		mut(MutationCreateEvent, id.New(), inCalendar(cal), withTitle("Judo"), at("2027-03-30T17:00", "2027-03-30T18:00"),
			repeating("FREQ=WEEKLY"), forPeople(f.bob.ID), func(m *Mutation) { m.ContinuesEvent = judo }))
	f.wantRing(t, "2027-03-01T12:10", "2027-03-30T17:00") // half past six became five
	f.wantRing(t, "2027-03-30T16:30", "2027-03-30T17:00")
}

func TestAddedToAnEvent(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice, f.bob, f.gina)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})

	// Bob adds himself (silent), Alice, and Leo, whose guardian is Alice.
	party := f.newEvent(t, f.bob, cal, at("2027-03-20T15:00", "2027-03-20T18:00"), forPeople(f.bob.ID, f.alice.ID, f.leo.ID))
	if got := f.ring(t, "2027-03-01T12:00"); len(got) != 0 {
		t.Fatalf("too early: %+v", got)
	}
	got := f.ring(t, "2027-03-01T12:01")
	about := map[string]string{}
	for _, n := range got {
		if n.UserID != f.alice.ID || n.Kind != NotifyAdded || n.StartWall != "2027-03-20T15:00" || n.Actor != f.bob.DisplayName || n.HasAlarms {
			t.Errorf("%+v", n)
		}
		about[n.About] = n.Key
	}
	if len(got) != 2 || about[""] == "" || about[f.leo.DisplayName] == "" {
		t.Fatalf("alice hears about herself and Leo: %v", about)
	}

	// Editing something else announces nobody again; at night, the news waits until morning.
	f.clock(t, "2027-03-01T23:00")
	f.syncApplied(t, f.bob, mut(MutationUpdateEvent, party, withTitle("Party"), forPeople(f.bob.ID, f.alice.ID, f.leo.ID, f.gina.ID)))
	f.wantRing(t, "2027-03-01T23:05")
	f.wantRing(t, "2027-03-02T06:59")
	if got := f.ring(t, "2027-03-02T07:00"); len(got) != 1 || got[0].UserID != f.gina.ID || got[0].Title != "Party" {
		t.Fatalf("in the morning: %+v", got)
	}

	// Nothing about a removed event, one already over, or for who switched it off.
	gone := f.newEvent(t, f.bob, cal, at("2027-03-21T15:00", "2027-03-21T18:00"), forPeople(f.alice.ID))
	f.syncApplied(t, f.bob, mut(MutationDeleteEvent, gone))
	f.newEvent(t, f.bob, cal, at("2027-02-01T15:00", "2027-02-01T18:00"), forPeople(f.alice.ID))
	f.wantRing(t, "2027-03-02T09:00")
	must[NotificationSettings](t)(f.s.UpdateNotificationSettings(ctx, f.alice.ID, NotificationSettings{Added: false, Morning: "09:00"}))
	f.newEvent(t, f.bob, cal, at("2027-03-22T15:00", "2027-03-22T18:00"), forPeople(f.alice.ID))
	f.wantRing(t, "2027-03-02T10:00")
}

func TestFailedNotificationsAreRetriedWhileUseful(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	f.clock(t, "2027-03-01T12:00")
	f.device(t, f.alice)
	cal := f.newCalendar(t, f.bob, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	f.newEvent(t, f.bob, cal, at("2027-03-20T15:00", "2027-03-20T18:00"), forPeople(f.alice.ID))
	tries := 0
	for minute := range 26 * 60 {
		now := time.Date(2027, 3, 1, 11, 1+minute, 0, 0, time.UTC)
		f.s.now = func() time.Time { return now }
		for _, n := range must[[]Notification](t)(f.s.DueNotifications(ctx)) {
			tries++
			if err := f.s.NotificationFailed(ctx, n.Key); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Often at first, then four times an hour, for the day it stays of use; quiet hours aside.
	if tries < 55 || tries > 70 {
		t.Fatalf("%d tries", tries)
	}
}

func TestQuietHours(t *testing.T) {
	str := func(v string) *string { return &v }
	utc := func(h, m int) time.Time { return time.Date(2027, 1, 10, h, m, 0, 0, time.UTC) } // Brussels is UTC+1
	night := NotificationSettings{TimeZone: "Europe/Brussels", QuietFrom: str("22:00"), QuietTo: str("07:00")}
	nap := NotificationSettings{TimeZone: "Europe/Brussels", QuietFrom: str("13:00"), QuietTo: str("14:30")}
	for _, tc := range []struct {
		name  string
		s     NotificationSettings
		at    time.Time
		until string
	}{
		{"evening", night, utc(21, 0), "2027-01-11T07:00"},
		{"before dawn", night, utc(2, 0), "2027-01-10T07:00"},
		{"end", night, utc(6, 0), ""},
		{"day", night, utc(12, 0), ""},
		{"nap", nap, utc(12, 10), "2027-01-10T14:30"},
		{"after the nap", nap, utc(13, 30), ""},
		{"none", NotificationSettings{TimeZone: "Europe/Brussels"}, utc(2, 0), ""},
	} {
		until, quiet := tc.s.quietUntil(tc.at)
		got := ""
		if quiet {
			got = until.Format("2006-01-02T15:04")
		}
		if got != tc.until {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.until)
		}
	}
}

func TestDevicesAndServerKey(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	phone := PushSubscription{Endpoint: "https://push/phone", P256dh: "k", Auth: "a"}
	for _, u := range []User{f.alice, f.alice, f.bob} { // the phone changes hands
		if err := f.s.SavePushSubscription(ctx, u.ID, phone, "Europe/Paris"); err != nil {
			t.Fatal(err)
		}
	}
	count := func(u User) int { return len(must[[]PushSubscription](t)(f.s.PushSubscriptions(ctx, u.ID))) }
	if count(f.alice) != 0 || count(f.bob) != 1 {
		t.Fatalf("alice %d, bob %d", count(f.alice), count(f.bob))
	}
	if err := f.s.RemovePushSubscription(ctx, f.alice.ID, phone.Endpoint); err != nil || count(f.bob) != 1 {
		t.Fatalf("someone else's device was removed: %v", err)
	}
	if err := f.s.SavePushSubscription(ctx, f.alice.ID, phone, "Mars"); err == nil {
		t.Error("unknown zone accepted")
	}

	made := 0
	create := func() (string, error) { made++; return "secret", nil }
	for range 2 {
		if k := must[string](t)(f.s.ServerKey(ctx, "push", create)); k != "secret" || made != 1 {
			t.Fatalf("key %q made %d times", k, made)
		}
	}
}

// A reminder waits for a phone that is offline until shortly before the next one, or until the event starts.
func TestHowLongAlarmsWait(t *testing.T) {
	f := newFamily(t)
	f.device(t, f.alice, f.bob)
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	tests := []struct {
		name       string
		alarms     []int
		allDay     bool
		at, expiry string
	}{
		{"a later one follows", []int{1440, 60}, false, "2027-03-09T10:00", "2027-03-10T08:30"},
		{"the last one", []int{1440, 60}, false, "2027-03-10T09:00", "2027-03-10T10:00"},
		{"two close together", []int{30, 10}, false, "2027-03-10T09:30", "2027-03-10T09:50"},
		{"when it starts", []int{0}, false, "2027-03-10T10:00", "2027-03-10T10:30"},
		{"all-day, evening before", []int{360}, true, "2027-03-09T18:00", "2027-03-11T00:00"},
		{"all-day, both", []int{360, -540}, true, "2027-03-09T18:00", "2027-03-10T08:30"},
		{"all-day, on the day", []int{360, -540}, true, "2027-03-10T09:00", "2027-03-11T00:00"},
	}
	for _, tc := range tests {
		f.clock(t, "2027-03-01T12:00")
		opts := []func(*Mutation){at("2027-03-10T10:00", "2027-03-10T11:00"), withAlarms(tc.alarms...)}
		if tc.allDay {
			opts = []func(*Mutation){at("2027-03-10", "2027-03-10"), allDay, withAlarms(tc.alarms...)}
		}
		event := f.newEvent(t, f.alice, cal, opts...)
		f.syncApplied(t, f.bob, mut(MutationSetAlarms, event, withAlarms(5))) // someone else's don't count
		got := f.ring(t, tc.at)
		loc := must[*time.Location](t)(time.LoadLocation("Europe/Brussels"))
		if len(got) != 1 || got[0].Expires.In(loc).Format("2006-01-02T15:04") != tc.expiry {
			t.Errorf("%s: %+v, want until %s", tc.name, got, tc.expiry)
		}
		f.syncApplied(t, f.bob, mut(MutationSetAlarms, event, withAlarms())) // or he hears it is cancelled
		f.syncApplied(t, f.alice, mut(MutationDeleteEvent, event))
	}
}
