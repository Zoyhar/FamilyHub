package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Zoyhar/FamilyHub/server/internal/recur"
)

const (
	NotifyChanged   = "changed"
	NotifyCancelled = "cancelled"
	NotifyAssigned  = "assigned"
	NotifyDue       = "due"
	NotifyBirthday  = "birthday"

	// A cancelled event is news when it would have started this soon.
	cancelNotice = 7 * 24 * time.Hour

	// Birthdays and to-dos of the day still go out this long after the chosen time, e.g. if the server was off.
	morningGrace    = 3 * time.Hour
	maxBirthdayDays = 30
	dateLayout      = "2006-01-02"
)

// announcement is news caused by actor. Until it is sent, more news under the same key only postpones it.
type announcement struct {
	kind, to, subject, actor, about string
	previous                        []byte
	start                           string    // tells cancelled dates of a series apart
	useless                         time.Time // when it expires, if sooner than usual
}

func (s *Store) announce(ctx context.Context, tx *sql.Tx, a announcement) error {
	key := strings.Join([]string{a.kind, a.to, a.subject, a.about}, "|")
	if a.start != "" {
		key += "|" + a.start
	}
	now := s.now()
	expires := now.Add(announceExpiry)
	if !a.useless.IsZero() && a.useless.Before(expires) {
		expires = a.useless
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO notifications (dedupe, user_id, kind, subject_id, actor_id, about_id, previous, start_at, due_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (dedupe) DO UPDATE SET actor_id = excluded.actor_id,
		previous = CASE WHEN done_at IS NULL THEN previous ELSE excluded.previous END,
		due_at = excluded.due_at, expires_at = excluded.expires_at, attempts = 0, done_at = NULL`,
		key, a.to, a.kind, a.subject, a.actor, a.about, sql.NullString{String: string(a.previous), Valid: a.previous != nil},
		sql.NullString{String: a.start, Valid: a.start != ""}, now.Add(announceDelay).Format(timeLayout), expires.UTC().Format(timeLayout))
	return err
}

// announceTo tells person, or the guardians of a child profile, unless they are the actor.
func (s *Store) announceTo(ctx context.Context, tx *sql.Tx, person string, a announcement) error {
	tell, err := refs(ctx, tx, `SELECT id, '' FROM users WHERE id = ?1 AND kind = 'full'
		UNION SELECT g.guardian_id, '' FROM guardians g JOIN users u ON u.id = g.child_id WHERE g.child_id = ?1 AND u.kind = 'managed'`, person)
	if err != nil {
		return err
	}
	a.about = person
	for _, to := range tell {
		if to.ID == a.actor {
			continue
		}
		a.to = to.ID
		if err := s.announce(ctx, tx, a); err != nil {
			return err
		}
	}
	return nil
}

func displayName(ctx context.Context, q querier, id string) (v string, err error) {
	err = q.QueryRowContext(ctx, `SELECT COALESCE((SELECT display_name FROM users WHERE id = ?), '')`, id).Scan(&v)
	return v, err
}

// --- Time or place changed ---------------------------------------------------------------------------

// eventLook is what people with a reminder on an event want to know has changed.
type eventLook struct {
	Start, End, Zone string
	AllDay           bool
	Rule             string // without its end: a series cut short keeps its times
	Location         string
}

func lookOf(ctx context.Context, q querier, eventID string) (eventLook, error) {
	var l eventLook
	err := q.QueryRowContext(ctx, `SELECT start_at, end_at, time_zone, all_day, COALESCE(rrule, ''), location FROM events WHERE id = ?`, eventID).
		Scan(&l.Start, &l.End, &l.Zone, &l.AllDay, &l.Rule, &l.Location)
	if errors.Is(err, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	parts := slices.DeleteFunc(strings.Split(l.Rule, ";"), func(p string) bool {
		return strings.HasPrefix(p, "UNTIL=") || strings.HasPrefix(p, "COUNT=")
	})
	l.Rule = strings.Join(parts, ";")
	return l, err
}

func (l eventLook) sameTime(o eventLook) bool {
	return l.Start == o.Start && l.End == o.End && l.AllDay == o.AllDay && l.Rule == o.Rule && (l.AllDay || l.Zone == o.Zone)
}

// movedTo is the same event starting at wall, as its other occurrences do.
func (l eventLook) movedTo(wall string) (eventLook, error) {
	start, err := recur.ParseWall(l.Start, l.AllDay)
	if err != nil {
		return l, err
	}
	end, err := recur.ParseWall(l.End, l.AllDay)
	if err != nil {
		return l, err
	}
	at, err := recur.ParseWall(wall, l.AllDay)
	if err != nil {
		return l, err
	}
	l.Start, l.End = wall, recur.FormatWall(at.Add(end.Sub(start)), l.AllDay)
	return l, nil
}

// repeatsAt reports whether a series, had it no end, would have an occurrence at wall.
func (l eventLook) repeatsAt(wall string) bool {
	start, err := recur.ParseWall(l.Start, l.AllDay)
	if err != nil || l.Rule == "" {
		return false
	}
	rule, err := recur.Parse(l.Rule, start)
	if err != nil {
		return false
	}
	at, err := recur.ParseWall(wall, l.AllDay)
	return err == nil && rule.Occurs(at)
}

// queueChanged tells everyone but actor with a reminder on the series that eventID no longer is when or where it was.
func (s *Store) queueChanged(ctx context.Context, tx *sql.Tx, actor, eventID, seriesID string, before eventLook) error {
	after, err := lookOf(ctx, tx, eventID)
	if err != nil {
		return err
	}
	if after.sameTime(before) && after.Location == before.Location {
		return nil
	}
	previous, err := json.Marshal(before)
	if err != nil {
		return err
	}
	users, err := refs(ctx, tx, `SELECT DISTINCT user_id, '' FROM event_alarms WHERE event_id = ? AND user_id <> ?`, seriesID, actor)
	if err != nil {
		return err
	}
	for _, u := range users {
		if err := s.announce(ctx, tx, announcement{kind: NotifyChanged, to: u.ID, subject: eventID, actor: actor, previous: previous}); err != nil {
			return err
		}
	}
	return nil
}

// queueChangedPart does the same for a changed occurrence of a series, or for the new second half of one.
func (s *Store) queueChangedPart(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	from, seriesID := m.RecurrenceOf, m.RecurrenceOf
	if from == "" {
		from, seriesID = m.ContinuesEvent, m.TargetID
	}
	before, err := lookOf(ctx, tx, from)
	if err != nil {
		return err
	}
	if m.RecurrenceOf != "" {
		if before, err = before.movedTo(m.RecurrenceID); err != nil {
			return err
		}
		before.Rule = ""
	} else if before.repeatsAt(*m.Start) {
		if before, err = before.movedTo(*m.Start); err != nil {
			return err
		}
	}
	return s.queueChanged(ctx, tx, actor, m.TargetID, seriesID, before)
}

// describeChange compares the event with what it was; false when it is back to that.
func describeChange(ctx context.Context, q querier, n *Notification, next eventStart, previous string) (bool, error) {
	var before eventLook
	if err := json.Unmarshal([]byte(previous), &before); err != nil {
		return false, fmt.Errorf("previous event: %w", err)
	}
	now, err := lookOf(ctx, q, n.SubjectID)
	if err != nil {
		return false, err
	}
	n.TimeChanged, n.PlaceChanged = !now.sameTime(before), now.Location != before.Location
	occurrence, err := lookOf(ctx, q, next.row)
	if err != nil {
		return false, err
	}
	if occurrence, err = occurrence.movedTo(next.wall); err != nil {
		return false, err
	}
	n.EndWall = occurrence.End
	return n.HasAlarms && (n.TimeChanged || n.PlaceChanged), nil
}

// --- Cancelled ---------------------------------------------------------------------------------------

// cancelledDate describes an occurrence that no longer exists when the notification is written.
type cancelledDate struct {
	Row, Title, Location, Start, Zone string
	AllDay                            bool
	Following                         bool // the later ones are cancelled too

	over time.Time
}

// soonDates lists what remains of an event in the coming week, in order.
func (s *Store) soonDates(ctx context.Context, tx *sql.Tx, seriesID string) ([]cancelledDate, error) {
	events, err := alarmEvents(ctx, tx, seriesID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	// An all-day event started at midnight still counts on the day itself, which lasts up to 25 hours.
	starts := startsBetween(events, now.Add(-25*time.Hour), now.Add(cancelNotice))
	slices.SortFunc(starts, func(a, b eventStart) int { return a.at.Compare(b.at) })
	var out []cancelledDate
	for _, o := range starts {
		if !o.over.After(now) {
			continue
		}
		d := cancelledDate{Row: o.row, Start: o.wall, over: o.over}
		if err := tx.QueryRowContext(ctx, `SELECT title, location, time_zone, all_day FROM events WHERE id = ?`, o.row).
			Scan(&d.Title, &d.Location, &d.Zone, &d.AllDay); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

// cancellation holds what is needed to announce that dates of an event are gone: afterwards it is too late to ask.
type cancellation struct {
	series string
	dates  []cancelledDate
	tell   []string
}

func (s *Store) beforeCancelling(ctx context.Context, tx *sql.Tx, actor, seriesID string) (cancellation, error) {
	c := cancellation{series: seriesID}
	var err error
	if c.dates, err = s.soonDates(ctx, tx, seriesID); err != nil || len(c.dates) == 0 {
		return c, err
	}
	users, err := refs(ctx, tx, `SELECT DISTINCT user_id, '' FROM event_alarms WHERE event_id = ? AND user_id <> ?`, seriesID, actor)
	if err != nil {
		return c, err
	}
	for _, u := range users {
		// Reminders outlive access to the event, for someone who left the household.
		if _, err := loadEvent(ctx, tx, u.ID, seriesID); errors.Is(err, ErrNotFound) {
			continue
		} else if err != nil {
			return c, err
		}
		c.tell = append(c.tell, u.ID)
	}
	return c, nil
}

// queueCancelled announces the first date of c that is gone.
func (s *Store) queueCancelled(ctx context.Context, tx *sql.Tx, actor string, c cancellation, following bool) error {
	if len(c.tell) == 0 {
		return nil
	}
	left, err := s.soonDates(ctx, tx, c.series)
	if err != nil {
		return err
	}
	for _, d := range c.dates {
		if d.in(left) {
			continue
		}
		d.Following = following
		previous, err := json.Marshal(d)
		if err != nil {
			return err
		}
		for _, u := range c.tell {
			if err := s.announce(ctx, tx, announcement{kind: NotifyCancelled, to: u, subject: c.series, actor: actor,
				previous: previous, start: d.Start, useless: d.over}); err != nil {
				return err
			}
		}
		return nil
	}
	return nil
}

// forgetCut takes back the news that a series ends: its later dates go on in the one that continues it.
func forgetCut(ctx context.Context, tx *sql.Tx, actor, seriesID string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM notifications WHERE kind = 'cancelled' AND subject_id = ? AND actor_id = ?
		AND done_at IS NULL AND json_extract(previous, '$.Following')`, seriesID, actor)
	return err
}

func (d cancelledDate) in(dates []cancelledDate) bool {
	return slices.ContainsFunc(dates, func(o cancelledDate) bool { return o.Row == d.Row && o.Start == d.Start })
}

// describeCancelled is false when the date exists again.
func (s *Store) describeCancelled(ctx context.Context, tx *sql.Tx, n *Notification, actor, previous string) (bool, error) {
	var d cancelledDate
	if err := json.Unmarshal([]byte(previous), &d); err != nil {
		return false, fmt.Errorf("cancelled event: %w", err)
	}
	left, err := s.soonDates(ctx, tx, n.SubjectID)
	if err != nil || d.in(left) {
		return false, err
	}
	n.Title, n.Location, n.StartWall, n.EventZone, n.AllDay, n.Following = d.Title, d.Location, d.Start, d.Zone, d.AllDay, d.Following
	n.Actor, err = displayName(ctx, tx, actor)
	return true, err
}

// --- To-dos and birthdays ----------------------------------------------------------------------------

// QueueMorning queues, once a day at the time each person chose, birthdays and the to-dos due that day.
func (s *Store) QueueMorning(ctx context.Context) error {
	now := s.now()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		users, err := refs(ctx, tx, `SELECT id, '' FROM users WHERE kind = 'full'`)
		if err != nil {
			return err
		}
		for _, u := range users {
			settings, err := notificationSettings(ctx, tx, u.ID)
			if err != nil {
				return err
			}
			loc, err := time.LoadLocation(settings.TimeZone)
			if err != nil {
				return err
			}
			clock, err := time.Parse(clockLayout, settings.Morning)
			if err != nil {
				return err
			}
			y, m, d := now.In(loc).Date()
			morning := time.Date(y, m, d, clock.Hour(), clock.Minute(), 0, 0, loc)
			if now.Before(morning) || !now.Before(morning.Add(morningGrace)) {
				continue
			}
			if settings.Todos {
				if err := queueDue(ctx, tx, u.ID, morning); err != nil {
					return err
				}
			}
			if settings.Birthdays {
				if err := queueBirthdays(ctx, tx, u.ID, morning, settings.BirthdayDays); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func queueDaily(ctx context.Context, tx *sql.Tx, key []string, kind, user, subject, about, day string, due, expires time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO notifications (dedupe, user_id, kind, subject_id, about_id, start_at, due_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, strings.Join(key, "|"), user, kind, subject, about, day,
		due.UTC().Format(timeLayout), expires.UTC().Format(timeLayout))
	return err
}

// endOfDay is the last second of the local day, so that "today" is true for as long as it can be shown.
func endOfDay(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location()).Add(-time.Second)
}

// queueDue covers to-dos assigned to user or a child they look after.
// One made or changed after that morning is no news to whoever is at it right now.
func queueDue(ctx context.Context, tx *sql.Tx, user string, morning time.Time) error {
	day := morning.Format(dateLayout)
	items, err := refs(ctx, tx, `SELECT i.id, i.assignee_id FROM list_items i JOIN lists l ON l.id = i.list_id
		WHERE l.kind = 'todo' AND i.due_date = ?2 AND i.checked = 0 AND i.updated_at < ?3 AND (i.assignee_id = ?1
			OR i.assignee_id IN (SELECT g.child_id FROM guardians g JOIN users u ON u.id = g.child_id WHERE g.guardian_id = ?1 AND u.kind = 'managed'))`,
		user, day, morning.UTC().Format(timeLayout))
	if err != nil {
		return err
	}
	for _, i := range items {
		key := []string{NotifyDue, user, i.ID, day}
		if err := queueDaily(ctx, tx, key, NotifyDue, user, i.ID, i.Name, day, morning, endOfDay(morning)); err != nil {
			return err
		}
	}
	return nil
}

// birthdateVisibleSQL: ?1 knows person u and may see their birthdate.
var birthdateVisibleSQL = `u.birthdate IS NOT NULL AND u.id <> ?1 AND u.id IN (` + contactsSQL + `)
	AND (EXISTS (SELECT 1 FROM guardians g WHERE g.child_id = u.id AND g.guardian_id = ?1) OR ` + inAudienceSQL(objectBirthdate, "u.id") + `)`

func queueBirthdays(ctx context.Context, tx *sql.Tx, user string, morning time.Time, daysBefore int) error {
	people, err := refs(ctx, tx, `SELECT u.id, u.birthdate FROM users u WHERE `+birthdateVisibleSQL, user)
	if err != nil {
		return err
	}
	for _, days := range slices.Compact([]int{0, daysBefore}) {
		birthday := time.Date(morning.Year(), morning.Month(), morning.Day()+days, 0, 0, 0, 0, morning.Location())
		expires := birthday
		if days == 0 {
			expires = endOfDay(morning)
		}
		day := birthday.Format(dateLayout)
		for _, p := range people {
			if turns(p.Name, day) <= 0 {
				continue
			}
			key := []string{NotifyBirthday, user, p.ID, day, fmt.Sprint(days)}
			if err := queueDaily(ctx, tx, key, NotifyBirthday, user, p.ID, p.ID, day, morning, expires); err != nil {
				return err
			}
		}
	}
	return nil
}

// turns returns the age reached on day, or 0 when it isn't the birthday. February 29 falls on the 28th in other years.
func turns(birthdate, day string) int {
	born, err := time.Parse(dateLayout, birthdate)
	if err != nil {
		return 0
	}
	on, err := time.Parse(dateLayout, day)
	if err != nil {
		return 0
	}
	celebrated := time.Date(on.Year(), born.Month(), born.Day(), 0, 0, 0, 0, time.UTC)
	if celebrated.Month() != born.Month() {
		celebrated = celebrated.AddDate(0, 0, -1)
	}
	if !celebrated.Equal(on) {
		return 0
	}
	return on.Year() - born.Year()
}

func describeBirthday(ctx context.Context, tx *sql.Tx, n *Notification) (bool, error) {
	var birthdate string
	err := tx.QueryRowContext(ctx, `SELECT u.display_name, u.birthdate FROM users u WHERE u.id = ?2 AND `+birthdateVisibleSQL, n.UserID, n.SubjectID).
		Scan(&n.Title, &birthdate)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	n.AllDay, n.Turns = true, turns(birthdate, n.StartWall)
	return n.Turns > 0, err
}

// describeTodo fills in a to-do as it is now; false when it is ticked, gone, hidden or someone else's by now.
func describeTodo(ctx context.Context, tx *sql.Tx, n *Notification, actor, about string) (bool, error) {
	var (
		checked  bool
		due      sql.NullString
		assignee sql.NullString
	)
	err := tx.QueryRowContext(ctx, `SELECT i.text, i.checked, i.due_date, i.assignee_id, l.id, l.title
		FROM list_items i JOIN lists l ON l.id = i.list_id WHERE i.id = ? AND l.kind = 'todo'`, n.SubjectID).
		Scan(&n.Title, &checked, &due, &assignee, &n.ListID, &n.ListTitle)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if checked || assignee.String != about || (n.Kind == NotifyDue && due.String != n.StartWall) {
		return false, nil
	}
	if _, err := accessToList(ctx, tx, n.UserID, n.ListID); errors.Is(err, ErrNotFound) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	n.AllDay, n.StartWall = true, due.String
	if n.Actor, err = displayName(ctx, tx, actor); err != nil {
		return false, err
	}
	if about != n.UserID {
		n.About, err = displayName(ctx, tx, about)
	}
	return true, err
}
