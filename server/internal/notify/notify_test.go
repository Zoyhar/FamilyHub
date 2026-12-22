package notify

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/store"
	"github.com/Zoyhar/FamilyHub/server/internal/webpush"
)

func TestTexts(t *testing.T) {
	now := time.Date(2027, 3, 15, 17, 30, 0, 0, time.UTC) // Monday, 18:30 in Brussels
	base := store.Notification{Key: "k", Kind: store.NotifyAlarm, SubjectID: "e", SeriesID: "e", Title: "Judo", Zone: "Europe/Brussels",
		EventZone: "Europe/Brussels", StartWall: "2027-03-15T19:30", Location: "Hall",
		Expires: now.Add(time.Hour)}
	tests := []struct {
		name            string
		change          func(*store.Notification)
		body, url, rmnd string
	}{
		{"alarm", func(*store.Notification) {}, "Today, 19:30 · Hall", "/calendar/event/e", ""},
		{"french", func(n *store.Notification) { n.Locale, n.StartWall = "fr", "2027-03-16T19:30" }, "Demain, 19:30 · Hall", "/calendar/event/e", ""},
		{"deliverable until tomorrow", func(n *store.Notification) { n.StartWall, n.Expires = "2027-03-16T19:30", now.Add(12*time.Hour) },
			"Tuesday, March 16, 19:30 · Hall", "/calendar/event/e", ""},
		{"other zone", func(n *store.Notification) { n.EventZone = "America/New_York" }, "Tomorrow, 00:30 · Hall", "/calendar/event/e", ""},
		{"occurrence", func(n *store.Notification) { n.Repeats, n.StartWall = true, "2027-04-01T08:00" }, "Thursday, April 1, 08:00 · Hall",
			"/calendar/event/e?at=2027-04-01T08%3A00", ""},
		{"changed occurrence", func(n *store.Notification) { n.Repeats, n.SubjectID = true, "o" }, "Today, 19:30 · Hall", "/calendar/event/o", ""},
		{"added, all day", func(n *store.Notification) {
			n.Kind, n.Locale, n.AllDay, n.StartWall, n.Actor, n.Location = store.NotifyAdded, "fr", true, "2027-04-01", "Bob", ""
		}, "Vous participez · ajout de Bob · Jeudi 1er avril, toute la journée", "/calendar/event/e", "Me le rappeler la veille"},
		{"time and place changed", func(n *store.Notification) {
			n.Kind, n.Actor, n.EndWall, n.TimeChanged, n.PlaceChanged = store.NotifyChanged, "Bob", "2027-03-15T21:00", true, true
		}, "Time and place changed · by Bob · Today, 19:30–21:00 · Hall", "/calendar/event/e", ""},
		{"moved past midnight", func(n *store.Notification) {
			n.Kind, n.Locale, n.EndWall, n.TimeChanged = store.NotifyChanged, "fr", "2027-03-16T01:00", true
		}, "Horaire modifié · Aujourd’hui, 19:30 · Hall", "/calendar/event/e", ""},
		{"place removed", func(n *store.Notification) {
			n.Kind, n.Location, n.PlaceChanged = store.NotifyChanged, "", true
		}, "Place changed · Today, 19:30", "/calendar/event/e", ""},
		{"cancelled", func(n *store.Notification) { n.Kind, n.Actor = store.NotifyCancelled, "Bob" },
			"Cancelled · by Bob · Today, 19:30 · Hall", "/calendar", ""},
		{"series cancelled", func(n *store.Notification) {
			n.Kind, n.Locale, n.Actor, n.Following = store.NotifyCancelled, "fr", "Bob", true
		},
			"Annulé à partir de cette date · par Bob · Aujourd’hui, 19:30 · Hall", "/calendar", ""},
		{"to-do assigned", func(n *store.Notification) {
			n.Kind, n.Locale, n.Actor, n.ListID, n.ListTitle, n.StartWall = store.NotifyAssigned, "fr", "Bob", "l", "Maison", "2027-04-01"
		}, "Confié par Bob · Maison · échéance jeudi 1er avril", "/lists/l", ""},
		{"child's to-do, due today", func(n *store.Notification) {
			n.Kind, n.Actor, n.About, n.ListID, n.ListTitle, n.StartWall = store.NotifyAssigned, "Bob", "Leo", "l", "Home", "2027-03-15"
		}, "For Leo · Assigned by Bob · Home · due today", "/lists/l", ""},
		{"to-do without a date", func(n *store.Notification) {
			n.Kind, n.Actor, n.ListID, n.ListTitle, n.StartWall = store.NotifyAssigned, "Bob", "l", "Home", ""
		}, "Assigned by Bob · Home", "/lists/l", ""},
		{"due", func(n *store.Notification) {
			n.Kind, n.ListID, n.ListTitle, n.StartWall = store.NotifyDue, "l", "Home", "2027-03-15"
		}, "Due today · Home", "/lists/l", ""},
		{"birthday", func(n *store.Notification) {
			n.Kind, n.StartWall, n.Turns = store.NotifyBirthday, "2027-03-15", 9
		}, "Birthday · Today · turns 9", "/members/people/e", ""},
		{"birthday next week", func(n *store.Notification) {
			n.Kind, n.Locale, n.StartWall, n.Turns, n.Expires = store.NotifyBirthday, "fr", "2027-03-22", 1, now.Add(6*24*time.Hour)
		}, "Anniversaire · Lundi 22 mars · 1 an", "/members/people/e", ""},
		{"child added, alarm already set", func(n *store.Notification) {
			n.Kind, n.Actor, n.About, n.HasAlarms = store.NotifyAdded, "Bob", "Leo", true
		}, "For Leo · added by Bob · Today, 19:30 · Hall", "/calendar/event/e", ""},
	}
	for _, tc := range tests {
		n := base
		tc.change(&n)
		got := write(n, now)
		label := ""
		if got.Remind != nil {
			label = got.Remind.Label
		}
		if got.Title != "Judo" || got.Body != tc.body || got.URL != tc.url || label != tc.rmnd {
			t.Errorf("%s: %+v remind %q", tc.name, got, label)
		}
	}
}

func TestCataloguesAreComplete(t *testing.T) {
	for locale, c := range catalogue {
		if len(c.weekdays) != 7 || len(c.months) != 12 || c.date == nil || slices.Contains([]string{c.today, c.tomorrow, c.allDay, c.at, c.added,
			c.addedBy, c.about, c.timeChanged, c.placeChanged, c.bothChanged, c.changedBy, c.cancelled, c.cancelledOn, c.assignedBy, c.due, c.dueToday, c.birthday, c.turnsOne, c.turns, c.remindTimed, c.remindDay, c.remindDone, c.testTitle, c.testBody}, "") {
			t.Errorf("%s misses a text", locale)
		}
	}
}

type fakeStore struct {
	due                     []store.Notification
	sent, failed, forgotten []string
}

func (f *fakeStore) QueueAlarms(context.Context) error  { return errors.New("one bad rule") }
func (f *fakeStore) QueueMorning(context.Context) error { return nil }
func (f *fakeStore) DueNotifications(context.Context) ([]store.Notification, error) {
	return f.due, nil
}
func (f *fakeStore) NotificationSent(_ context.Context, k string) error {
	f.sent = append(f.sent, k)
	return nil
}
func (f *fakeStore) NotificationFailed(_ context.Context, k string) error {
	f.failed = append(f.failed, k)
	return nil
}
func (f *fakeStore) PushSubscriptions(context.Context, string) ([]store.PushSubscription, error) {
	return []store.PushSubscription{{Endpoint: "ok"}, {Endpoint: "gone"}}, nil
}
func (f *fakeStore) ForgetPushSubscription(_ context.Context, e string) error {
	f.forgotten = append(f.forgotten, e)
	return nil
}

type fakeSender struct{ payloads [][]byte }

func (*fakeSender) PublicKey() string { return "key" }
func (f *fakeSender) Send(_ context.Context, s webpush.Subscription, p []byte, _ time.Duration) error {
	switch s.Endpoint {
	case "gone":
		return webpush.ErrGone
	case "down":
		return errors.New("503")
	}
	f.payloads = append(f.payloads, p)
	return nil
}

func TestDelivery(t *testing.T) {
	device := func(names ...string) (out []store.PushSubscription) {
		for _, n := range names {
			out = append(out, store.PushSubscription{Endpoint: n})
		}
		return out
	}
	fs := &fakeStore{due: []store.Notification{{Key: "a", Devices: device("ok", "gone")}, {Key: "b", Devices: device("down")}, {Key: "c", Devices: device("down", "ok")}, {Key: "nobody"}}}
	sender := &fakeSender{}
	n := New(fs, sender, slog.New(slog.DiscardHandler))
	if err := n.tick(context.Background()); err == nil {
		t.Error("the queueing error is lost")
	}
	if !slices.Equal(fs.sent, []string{"a", "c", "nobody"}) || !slices.Equal(fs.failed, []string{"b"}) || !slices.Equal(fs.forgotten, []string{"gone"}) {
		t.Fatalf("sent %v failed %v forgotten %v", fs.sent, fs.failed, fs.forgotten)
	}

	fr := "fr"
	count, err := n.Test(context.Background(), "u", &fr)
	var msg message
	if json.Unmarshal(sender.payloads[len(sender.payloads)-1], &msg) != nil || err != nil || count != 1 || msg.Title != "Les notifications fonctionnent" {
		t.Fatalf("test: %d %v %+v", count, err, msg)
	}
}
