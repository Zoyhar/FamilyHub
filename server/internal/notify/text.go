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
	today, tomorrow, allDay   string
	at                        string // date, time
	added, addedBy, about     string
	timeChanged, changedBy    string
	placeChanged, bothChanged string
	assignedBy, due, dueToday string
	cancelled, cancelledOn    string
	birthday, turnsOne, turns string
	lowerDates                bool // dates inside a sentence are written in lower case
	remindTimed, remindDay    string
	remindDone                string
	testTitle, testBody       string
	weekdays, months          []string
	date                      func(t texts, d time.Time) string
}

var catalogue = map[string]texts{
	"en": {
		today: "Today", tomorrow: "Tomorrow", allDay: "all day", at: "%s, %s",
		added: "You're taking part", about: "For %s", addedBy: "added by %s",
		timeChanged: "Time changed", placeChanged: "Place changed", bothChanged: "Time and place changed", changedBy: "by %s",
		cancelled: "Cancelled", cancelledOn: "Cancelled from this date on",
		assignedBy: "Assigned by %s", due: "due %s", dueToday: "Due today",
		birthday: "Birthday", turnsOne: "turns 1", turns: "turns %d",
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
		timeChanged: "Horaire modifié", placeChanged: "Lieu modifié", bothChanged: "Horaire et lieu modifiés", changedBy: "par %s",
		cancelled: "Annulé", cancelledOn: "Annulé à partir de cette date",
		assignedBy: "Confié par %s", due: "échéance %s", dueToday: "À faire aujourd’hui",
		birthday: "Anniversaire", turnsOne: "1 an", turns: "%d ans", lowerDates: true,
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
	switch n.Kind {
	case store.NotifyBirthday:
		return writeBirthday(t, n, now)
	case store.NotifyAssigned, store.NotifyDue:
		return writeTodo(t, n, now)
	}
	msg := message{Title: n.Title, Tag: n.Key, URL: "/calendar/event/" + n.SubjectID}
	if n.Repeats && n.SubjectID == n.SeriesID && n.StartWall != "" {
		msg.URL += "?at=" + strings.ReplaceAll(n.StartWall, ":", "%3A")
	}
	parts := []string{when(t, n, now)}
	if n.Location != "" {
		parts = append(parts, n.Location)
	}
	if n.Kind == store.NotifyCancelled {
		msg.URL = "/calendar"
		lead := []string{t.cancelled}
		if n.Following {
			lead[0] = t.cancelledOn
		}
		if n.Actor != "" {
			lead = append(lead, fmt.Sprintf(t.changedBy, n.Actor))
		}
		parts = append(lead, parts...)
	}
	if n.Kind == store.NotifyChanged {
		lead := []string{t.timeChanged}
		if n.PlaceChanged {
			lead[0] = t.placeChanged
			if n.TimeChanged {
				lead[0] = t.bothChanged
			}
		}
		if n.Actor != "" {
			lead = append(lead, fmt.Sprintf(t.changedBy, n.Actor))
		}
		parts = append(lead, parts...)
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
			msg.Remind = &remind{Label: t.remindTimed, Done: t.remindDone, EventID: n.SubjectID, Minutes: store.DefaultAlarm}
			if n.AllDay {
				msg.Remind.Label, msg.Remind.Minutes = t.remindDay, store.DefaultAllDayAlarm
			}
		}
	}
	msg.Body = strings.Join(parts, " · ")
	return msg
}

func writeBirthday(t texts, n store.Notification, now time.Time) message {
	age := t.turnsOne
	if n.Turns != 1 {
		age = fmt.Sprintf(t.turns, n.Turns)
	}
	return message{Title: n.Title, Tag: n.Key, URL: "/members/people/" + n.SubjectID,
		Body: strings.Join([]string{t.birthday, day(t, n, now), age}, " · ")}
}

func writeTodo(t texts, n store.Notification, now time.Time) message {
	var parts []string
	if n.About != "" {
		parts = append(parts, fmt.Sprintf(t.about, n.About))
	}
	if n.Kind == store.NotifyDue {
		parts = append(parts, t.dueToday)
	} else if n.Actor != "" {
		parts = append(parts, fmt.Sprintf(t.assignedBy, n.Actor))
	}
	parts = append(parts, n.ListTitle)
	if n.Kind == store.NotifyAssigned && n.StartWall != "" {
		due := day(t, n, now)
		if t.lowerDates || due == t.today || due == t.tomorrow {
			due = strings.ToLower(due)
		}
		parts = append(parts, fmt.Sprintf(t.due, due))
	}
	return message{Title: n.Title, Tag: n.Key, URL: "/lists/" + n.ListID, Body: strings.Join(parts, " · ")}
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
		if wall, err := recur.ParseWall(n.EndWall, false); err == nil {
			end, err := recur.Instant(wall, n.EventZone)
			if err == nil && end.After(at) && end.In(loc).YearDay() == start.YearDay() && end.Sub(at) < 24*time.Hour {
				clock += "–" + end.In(loc).Format("15:04")
			}
		}
	}
	return fmt.Sprintf(t.at, relative(t, start, now.In(loc), n.Expires.In(loc)), clock)
}

// day says "Tomorrow" or "Friday, March 26" for a date that belongs to no zone.
func day(t texts, n store.Notification, now time.Time) string {
	date, err := recur.ParseWall(n.StartWall, true)
	if err != nil {
		return ""
	}
	loc, err := time.LoadLocation(n.Zone)
	if err != nil {
		loc = time.UTC
	}
	return relative(t, date, now.In(loc), n.Expires.In(loc))
}

func relative(t texts, start, now, expires time.Time) string {
	day := func(d time.Time) int64 {
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC).Unix() / 86400
	}
	date := t.date(t, start)
	// A phone that is offline may show this until it expires: "tomorrow" must still be true then.
	if today := day(now); today == day(expires) {
		switch day(start) - today {
		case 0:
			date = t.today
		case 1:
			date = t.tomorrow
		}
	}
	return date
}
