package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/id"
)

const (
	applied = "applied:"
	refused = "rejected:invalid_request"
)

func (f *family) wantCode(t *testing.T, name string, who User, want string, m Mutation) {
	t.Helper()
	if got := codes(f.sync(t, who, nil, m)); got[0] != want {
		t.Errorf("%s: %s, want %s", name, got[0], want)
	}
}

// Every text at its limit, one character beyond, blank, and with what phones can type.
func TestTextLimits(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	everyone := Principal{Type: PrincipalHousehold, ID: f.thelen.ID}
	list, item := f.newItem(t, f.alice, ListTodo)
	cal := f.newCalendar(t, f.alice, everyone)
	event := f.newEvent(t, f.alice, cal, at("2027-03-10T10:00", "2027-03-10T11:00"))
	update := func(typ, target string, set func(*Mutation, *string)) func(string) error {
		return func(v string) error {
			if got := codes(f.sync(t, f.alice, nil, mut(typ, target, func(m *Mutation) { set(m, &v) }))); got[0] != applied {
				return errors.New(got[0])
			}
			return nil
		}
	}
	for _, tc := range []struct {
		name  string
		max   int
		blank bool // may be empty
		set   func(v string) error
	}{
		{"display name", 80, false, func(v string) error {
			_, err := f.s.UpdateProfile(ctx, f.alice.ID, ProfileUpdate{DisplayName: &v})
			return err
		}},
		{"household", 60, false, func(v string) error { _, err := f.s.RenameHousehold(ctx, f.thelen.ID, f.alice.ID, v); return err }},
		{"group", 60, false, func(v string) error { _, err := f.s.RenameGroup(ctx, f.grandkids.ID, f.gina.ID, v); return err }},
		{"list title", 80, false, update(MutationUpdateList, list, func(m *Mutation, v *string) { m.Title = v })},
		{"item", 500, false, update(MutationUpdateItem, item, func(m *Mutation, v *string) { m.Text = v })},
		{"calendar name", 60, false, update(MutationUpdateCalendar, cal, func(m *Mutation, v *string) { m.Title = v })},
		{"event title", 200, false, update(MutationUpdateEvent, event, func(m *Mutation, v *string) { m.Title = v })},
		{"notes", 5000, true, update(MutationUpdateEvent, event, func(m *Mutation, v *string) { m.Notes = v })},
		{"location", 300, true, update(MutationUpdateEvent, event, func(m *Mutation, v *string) { m.Location = v })},
		{"comment", 2000, false, func(v string) error {
			return update(MutationAddComment, id.New(), func(m *Mutation, s *string) { m.ItemID, m.Text = item, s })(v)
		}},
	} {
		for _, v := range []struct {
			what, text string
			ok         bool
		}{
			{"at the limit", strings.Repeat("é", tc.max), true},
			{"emoji at the limit", strings.Repeat("🎂", tc.max), true},
			{"one too many", strings.Repeat("é", tc.max+1), false},
			{"huge", strings.Repeat("x", 200_000), false},
			{"empty", "", tc.blank},
			{"blank", " \n\t ", tc.blank},
			{"quotes and markup", `'"; DROP TABLE users; -- <script>`, true},
		} {
			if err := tc.set(v.text); (err == nil) != v.ok {
				t.Errorf("%s, %s: %v", tc.name, v.what, err)
			}
		}
	}
}

func TestDateLimits(t *testing.T) {
	f := newFamily(t)
	cal := f.newCalendar(t, f.alice)
	for _, tc := range []struct {
		start, end string
		allDay     bool
		want       string
	}{
		{"2028-02-29T10:00", "2028-02-29T11:00", false, applied},
		{"2027-12-31T23:00", "2028-01-01T01:00", false, applied},
		{"2027-03-28T02:30", "2027-03-28T02:45", false, applied}, // doesn't exist in Brussels that night
		{"2027-03-10T10:00", "2027-03-10T10:00", false, applied},
		{"1900-01-01", "1900-01-01", true, applied},
		{"2200-12-31", "2200-12-31", true, applied},
		{"2027-02-30T10:00", "2027-03-01T11:00", false, refused},
		{"2027-02-29", "2027-02-29", true, refused},
		{"2027-03-10T25:00", "2027-03-11T11:00", false, refused},
		{"2027-03-10T10:60", "2027-03-11T11:00", false, refused},
		{"2027-03-10T7:05", "2027-03-10T11:00", false, refused},
		{"2027-03-10T10:00:00", "2027-03-10T11:00:00", false, refused},
		{"2027-03-10T10:00Z", "2027-03-10T11:00Z", false, refused},
		{"2027-03-10", "2027-03-10", false, refused},
		{"2027-03-10T10:00", "2027-03-10T11:00", true, refused},
		{"2027-03-10T10:00", "2027-03-10T09:59", false, refused},
		{"1899-12-31", "1900-01-01", true, refused},
		{"0027-03-10", "0027-03-10", true, refused},
		{"2027-03-10", "2201-01-01", true, refused},
		{"12027-03-10", "12027-03-10", true, refused},
		{"", "", false, refused},
	} {
		tc := tc
		f.wantCode(t, fmt.Sprintf("%q to %q", tc.start, tc.end), f.alice, tc.want, mut(MutationCreateEvent, id.New(), inCalendar(cal),
			withTitle("E"), at(tc.start, tc.end), func(m *Mutation) { m.AllDay = &tc.allDay }))
	}

	_, item := f.newItem(t, f.alice, ListTodo)
	for day, want := range map[string]string{"2027-02-28": applied, "1900-01-01": applied, "2200-12-31": applied,
		"2027-02-30": refused, "2027-2-3": refused, "1899-12-31": refused, "9999-01-01": refused, "": refused, "tomorrow": refused} {
		f.wantCode(t, "due "+day, f.alice, want, mut(MutationUpdateItem, item, dueOn(ptr(day))))
	}
	for day, ok := range map[string]bool{"2016-02-29": true, "1900-01-01": true, "2015-02-29": false, "2999-01-01": false, "": false} {
		_, err := f.s.UpdateProfile(context.Background(), f.alice.ID, ProfileUpdate{Birthdate: &day, SetBirthdate: true})
		if (err == nil) != ok {
			t.Errorf("born %q: %v", day, err)
		}
	}
}

func TestRuleLimits(t *testing.T) {
	f := newFamily(t)
	cal := f.newCalendar(t, f.alice)
	for rule, want := range map[string]string{
		"FREQ=DAILY;COUNT=1":                  applied,
		"FREQ=YEARLY;BYMONTH=2;BYMONTHDAY=29": applied,
		"FREQ=DAILY;UNTIL=20270310T235959Z":   applied,
		"FREQ=DAILY;UNTIL=20270309T235959Z":   refused, // never happens
		"FREQ=DAILY;BYMONTH=2;BYMONTHDAY=30":  refused, // same
		"FREQ=DAILY;BYHOUR=1,2,3":             refused,
		"FREQ=DAILY;BYMINUTE=0,1":             refused,
		"FREQ=DAILY;BYSECOND=0,1":             refused,
		"FREQ=HOURLY":                         refused,
		"FREQ=DAILY;COUNT=-1":                 refused,
		"FREQ=DAILY;COUNT=0":                  refused,
		"FREQ=DAILY;INTERVAL=0":               refused,
		"FREQ=DAILY;INTERVAL=x":               refused,
		"FREQ=WEEKLY;BYDAY=XX":                refused,
		"":                                    refused,
		"FREQ=DAILY;BYMONTHDAY=" + strings.Repeat("1,", 200) + "1": refused,
		"FREQ=DAILY\nDTSTART:20270101T000000Z":                     refused,
	} {
		f.wantCode(t, rule, f.alice, want, mut(MutationCreateEvent, id.New(), inCalendar(cal), withTitle("E"),
			at("2027-03-10T10:00", "2027-03-10T11:00"), repeating(rule)))
	}
}

func TestCountLimits(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	cal := f.newCalendar(t, f.alice)
	event := f.newEvent(t, f.alice, cal, at("2027-03-10T10:00", "2027-03-10T11:00"))
	fair := f.newEvent(t, f.alice, cal, at("2027-03-10", "2027-03-10"), allDay)
	list, item := f.newItem(t, f.alice, ListTodo)

	people := []string{}
	for i := range 51 {
		p := id.New()
		people = append(people, p)
		for _, q := range []string{`INSERT INTO users (id, email, display_name, created_at, updated_at) SELECT ?1, ?1, 'P', 'x', 'x' WHERE ?2 <> ''`,
			`INSERT INTO memberships (household_id, user_id, role, created_at) VALUES (?2, ?1, 'member', 'x')`} {
			if _, err := f.s.db.ExecContext(ctx, q, p, f.thelen.ID); err != nil {
				t.Fatal(i, err)
			}
		}
	}
	for _, tc := range []struct {
		name string
		want string
		m    Mutation
	}{
		{"5 alarms", applied, mut(MutationSetAlarms, event, withAlarms(1, 2, 3, 4, 5))},
		{"6 alarms", refused, mut(MutationSetAlarms, event, withAlarms(1, 2, 3, 4, 5, 6))},
		{"4 weeks before", applied, mut(MutationSetAlarms, event, withAlarms(40320))},
		{"a minute more", refused, mut(MutationSetAlarms, event, withAlarms(40321))},
		{"last minute of the day", applied, mut(MutationSetAlarms, fair, withAlarms(-1439))},
		{"the next day", refused, mut(MutationSetAlarms, fair, withAlarms(-1440))},
		{"50 people", applied, mut(MutationUpdateEvent, event, forPeople(people[:50]...))},
		{"51 people", refused, mut(MutationUpdateEvent, event, forPeople(people...))},
		{"the same person twice", applied, mut(MutationUpdateEvent, event, forPeople(f.bob.ID, f.bob.ID))},
		{"long position", applied, mut(MutationUpdateItem, item, withPos(strings.Repeat("z", 1000)))},
		{"too long position", refused, mut(MutationUpdateItem, item, withPos(strings.Repeat("z", 1001)))},
		{"empty position", refused, mut(MutationUpdateItem, item, withPos(""))},
		{"id of 8", applied, mut(MutationCreateItem, "abcdefg8", inList(list), withText("x"), withPos("a"))},
		{"id of 7", refused, mut(MutationCreateItem, "abcdefg", inList(list), withText("x"), withPos("a"))},
		{"id of 64", applied, mut(MutationCreateItem, strings.Repeat("a", 64), inList(list), withText("x"), withPos("a"))},
		{"id of 65", refused, mut(MutationCreateItem, strings.Repeat("a", 65), inList(list), withText("x"), withPos("a"))},
		{"id with a path", refused, mut(MutationCreateItem, "../../etc/passwd", inList(list), withText("x"), withPos("a"))},
		{"unknown kind", refused, mut(MutationCreateList, id.New(), ofKind("secret"), withTitle("x"))},
		{"unknown mutation", refused, mut("dropEverything", id.New())},
	} {
		f.wantCode(t, tc.name, f.alice, tc.want, tc.m)
	}

	if _, err := f.s.db.ExecContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 2000)
		INSERT INTO list_items (id, list_id, text, position, created_at, updated_at) SELECT 'filler' || i, ?, 'x', 'a', '2027-01-01T00:00:00.000Z', '2027-01-01T00:00:00.000Z' FROM n`, list); err != nil {
		t.Fatal(err)
	}
	f.wantCode(t, "a full list", f.alice, "rejected:too_many", mut(MutationCreateItem, id.New(), inList(list), withText("x"), withPos("a")))
}

func TestDevicesPerPerson(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	for i := range 12 {
		f.clock(t, fmt.Sprintf("2027-03-01T12:%02d", i))
		if err := f.s.SavePushSubscription(ctx, f.alice.ID, PushSubscription{Endpoint: fmt.Sprint("https://push/", i), P256dh: "k", Auth: "a"}, "Europe/Brussels"); err != nil {
			t.Fatal(err)
		}
	}
	devices := must[[]PushSubscription](t)(f.s.PushSubscriptions(ctx, f.alice.ID))
	if len(devices) != 10 || devices[0].Endpoint != "https://push/2" || devices[9].Endpoint != "https://push/11" {
		t.Errorf("%d devices: %+v", len(devices), devices)
	}
}

// Someone from another household can do nothing with ids they came to know, and isn't told they exist.
func TestOutsiderIsRefused(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	list, item := f.newItem(t, f.alice, ListTodo)
	wishes := id.New()
	wish := id.New()
	f.syncApplied(t, f.alice, mut(MutationCreateList, wishes, ofKind(ListGift), withTitle("W")), mut(MutationCreateItem, wish, inList(wishes), withText("x"), withPos("a")))
	cal := f.newCalendar(t, f.alice, Principal{Type: PrincipalHousehold, ID: f.thelen.ID})
	event := f.newEvent(t, f.alice, cal, at("2027-03-10T10:00", "2027-03-10T11:00"), repeating("FREQ=WEEKLY"))
	comment := id.New()
	photo := f.addPhoto(t, f.alice, item)
	f.syncApplied(t, f.alice, mut(MutationAddComment, comment, onItem(item), withText("hello")))
	carols := f.newCalendar(t, f.carol)
	start := at("2027-03-17T10:00", "2027-03-17T11:00")

	tried := map[string]bool{}
	for _, m := range []Mutation{
		mut(MutationUpdateList, list, withTitle("x")), mut(MutationDeleteList, list),
		mut(MutationCreateItem, id.New(), inList(list), withText("x"), withPos("a")),
		mut(MutationUpdateItem, item, withText("x")), mut(MutationDeleteItem, item),
		mut(MutationReserveItem, wish), mut(MutationUnreserveItem, wish),
		mut(MutationAddComment, id.New(), onItem(item), withText("x")), mut(MutationEditComment, comment, withText("x")),
		mut(MutationDeleteComment, comment), mut(MutationDeletePhoto, photo),
		mut(MutationUpdateCalendar, cal, withTitle("x")), mut(MutationDeleteCalendar, cal),
		mut(MutationCreateEvent, id.New(), inCalendar(cal), withTitle("x"), start),
		mut(MutationCreateEvent, id.New(), occurrence(event, "2027-03-17T10:00"), withTitle("x"), start),
		mut(MutationCreateEvent, id.New(), inCalendar(carols), withTitle("x"), start, func(m *Mutation) { m.ContinuesEvent = event }),
		mut(MutationUpdateEvent, event, withTitle("x")), mut(MutationDeleteEvent, event),
		mut(MutationExcludeOccurrence, event, func(m *Mutation) { m.RecurrenceID = "2027-03-17T10:00" }),
		mut(MutationSetAlarms, event, withAlarms(5)),
	} {
		tried[m.Type] = true
		f.wantCode(t, m.Type, f.carol, "rejected:not_found", m)
	}
	for _, typ := range []string{MutationCreateList, MutationCreateCalendar} {
		tried[typ] = true // anyone may
	}
	if len(tried) != 20 {
		t.Errorf("%d kinds of changes tried: add the new ones above", len(tried))
	}
	if err := f.s.CanSeePhoto(ctx, f.carol.ID, photo); !errors.Is(err, ErrNotFound) {
		t.Errorf("photo: %v", err)
	}
}

func TestPlainMemberIsRefused(t *testing.T) {
	f := newFamily(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		do   func(actor string) error
	}{
		{"rename the household", func(a string) error { _, err := f.s.RenameHousehold(ctx, f.thelen.ID, a, "x"); return err }},
		{"make oneself admin", func(a string) error {
			_, err := f.s.SetMemberRole(ctx, f.thelen.ID, a, f.bob.ID, RoleAdmin)
			return err
		}},
		{"remove someone", func(a string) error { return f.s.RemoveMember(ctx, f.thelen.ID, a, f.gina.ID) }},
		{"add a child", func(a string) error { _, err := f.s.CreateManagedProfile(ctx, f.thelen.ID, a, "Kid", nil); return err }},
		{"invite", func(a string) error {
			_, err := f.s.CreateInvitation(ctx, f.thelen.ID, a, "new@example.com", RoleMember, "")
			return err
		}},
	} {
		if err := tc.do(f.bob.ID); !errors.Is(err, ErrForbidden) {
			t.Errorf("member, %s: %v", tc.name, err)
		}
		if err := tc.do(f.dave.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("outsider, %s: %v", tc.name, err)
		}
	}
	if _, err := f.s.AddGuardian(ctx, f.bob.ID, f.leo.ID, f.bob.ID); err == nil {
		t.Error("made himself a guardian")
	}
}
