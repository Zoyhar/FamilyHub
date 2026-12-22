package notify

import (
	"fmt"
	"strings"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/recur"
	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

// texts are the few sentences phones show; everything else is translated in the web app.
type texts struct {
	today, tomorrow, allDay string
	at                      string // date, time
	added, addedBy, about   string
	remindTimed, remindDay  string
	remindDone              string
	testTitle, testBody     string
	weekdays, months        []string
	date                    func(t texts, d time.Time) string
}

var catalogue = map[string]texts{
	"en": {
		today: "Today", tomorrow: "Tomorrow", allDay: "all day", at: "%s, %s",
		added: "You're taking part", about: "For %s", addedBy: "added by %s",
		remindTimed: "Remind me 1 h before", remindDay: "Remind me the evening before",
		remindDone: "Reminder set",
		testTitle:  "Notifications work", testBody: "This device will show your FamilyHub reminders.",
		weekdays: []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
		months: []string{"January", "February", "March", "April", "May", "June", "July", "August", "September",
			"October", "November", "December"},
		date: func(t texts, d time.Time) string {
			return fmt.Sprintf("%s, %s %d", t.weekdays[d.Weekday()], t.months[d.Month()-1], d.Day())
		},
	},
	"fr": {
		today: "Aujourd’hui", tomorrow: "Demain", allDay: "toute la journée", at: "%s, %s",
		added: "Vous participez", about: "Pour %s", addedBy: "ajout de %s",
		remindTimed: "Me le rappeler 1 h avant", remindDay: "Me le rappeler la veille",
		remindDone: "Rappel ajouté",
		testTitle:  "Les notifications fonctionnent", testBody: "Cet appareil affichera vos rappels FamilyHub.",
		weekdays: []string{"Dimanche", "Lundi", "Mardi", "Mercredi", "Jeudi", "Vendredi", "Samedi"},
		months: []string{"janvier", "février", "mars", "avril", "mai", "juin", "juillet", "août", "septembre",
			"octobre", "novembre", "décembre"},
		date: func(t texts, d time.Time) string {
			day := fmt.Sprint(d.Day())
			if d.Day() == 1 {
				day = "1er"
			}
			return fmt.Sprintf("%s %s %s", t.weekdays[d.Weekday()], day, t.months[d.Month()-1])
		},
	},
}

func textsFor(locale string) texts {
	if t, ok := catalogue[locale]; ok {
		return t
	}
	return catalogue["en"]
}

// message is what the service worker receives; see web/src/service-worker.
type message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	// Tag makes a newer notification about the same thing replace the older one.
	Tag    string  `json:"tag"`
	Remind *remind `json:"remind,omitempty"`
}

// remind offers setting the default alarm straight from the notification, where the phone allows buttons.
type remind struct {
	Label   string `json:"label"`
	Done    string `json:"done"` // shown once it is set
	EventID string `json:"eventId"`
	Minutes int    `json:"minutes"`
}

func write(n store.Notification, now time.Time) message {
	t := textsFor(n.Locale)
	msg := message{Title: n.Title, Tag: n.Key, URL: "/calendar/event/" + n.EventID}
	if n.Repeats && n.EventID == n.SeriesID && n.StartWall != "" {
		msg.URL += "?at=" + strings.ReplaceAll(n.StartWall, ":", "%3A")
	}
	parts := []string{when(t, n, now)}
	if n.Location != "" {
		parts = append(parts, n.Location)
	}
	if n.Kind == store.NotifyAdded {
		who := t.added
		if n.About != "" {
			who = fmt.Sprintf(t.about, n.About)
		}
		lead := []string{who}
		if n.Actor != "" {
			lead = append(lead, fmt.Sprintf(t.addedBy, n.Actor))
		}
		parts = append(lead, parts...)
		if !n.HasAlarms {
			msg.Remind = &remind{Label: t.remindTimed, Done: t.remindDone, EventID: n.EventID, Minutes: store.DefaultAlarm}
			if n.AllDay {
				msg.Remind.Label, msg.Remind.Minutes = t.remindDay, store.DefaultAllDayAlarm
			}
		}
	}
	msg.Body = strings.Join(parts, " · ")
	return msg
}

// when says "Tomorrow, 18:30" in the user's own time zone; all-day dates belong to no zone.
func when(t texts, n store.Notification, now time.Time) string {
	wall, err := recur.ParseWall(n.StartWall, n.AllDay)
	if err != nil {
		return ""
	}
	loc, err := time.LoadLocation(n.Zone)
	if err != nil {
		loc = time.UTC
	}
	start, clock := wall, t.allDay
	if !n.AllDay {
		at, err := recur.Instant(wall, n.EventZone)
		if err != nil {
			return ""
		}
		start = at.In(loc)
		clock = start.Format("15:04")
	}
	day := func(d time.Time) int64 {
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400
	}
	date := t.date(t, start)
	// A phone that is offline may show this until it expires: "tomorrow" must still be true then.
	if today := day(now.In(loc)); today == day(n.Expires.In(loc)) {
		switch day(start) - today {
		case 0:
			date = t.today
		case 1:
			date = t.tomorrow
		}
	}
	return fmt.Sprintf(t.at, date, clock)
}
