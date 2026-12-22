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
	MutationSetAlarms = "setAlarms"

	NotifyAlarm = "alarm"
	NotifyAdded = "added"

	// Alarms, in minutes before the start; an all-day event starts at midnight.
	DefaultAlarm       = 60
	DefaultAllDayAlarm = 6 * 60 // the evening before, at 18:00

	maxAlarms        = 5
	maxAlarmMinutes  = 4 * 7 * 24 * 60
	minAllDayMinutes = -(24*60 - 1) // still on the day itself

	// An alarm missed by more than this, e.g. while the server was off, is no longer useful.
	alarmGrace = 15 * time.Minute
	// A phone that was offline still gets an alarm until this long before the next one takes over.
	alarmHandover = 30 * time.Minute
	// Edits made in quick succession reach people in one notification.
	announceDelay  = time.Minute
	announceExpiry = 24 * time.Hour

	maxRetryDelay         = 15 * time.Minute
	maxDevices            = 10 // per person
	notificationRetention = 60 * 24 * time.Hour
	clockLayout           = "15:04"
)

// --- Server identity and devices -----------------------------------------------------------------

// ServerKey returns the secret stored under name, storing the one create makes the first time.
func (s *Store) ServerKey(ctx context.Context, name string, create func() (string, error)) (string, error) {
	var value string
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT value FROM server_keys WHERE name = ?`, name).Scan(&value)
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if value, err = create(); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO server_keys (name, value) VALUES (?, ?)`, name, value)
		return err
	})
	return value, err
}

// PushSubscription is one browser or installed app that shows a user's notifications.
type PushSubscription struct {
	Endpoint, P256dh, Auth string
}

// SavePushSubscription adds a device, or moves it to actor when someone else used it before.
func (s *Store) SavePushSubscription(ctx context.Context, actor string, p PushSubscription, timeZone string) error {
	if !recur.ValidZone(timeZone) {
		return invalid("timeZone must be an IANA time zone")
	}
	return s.inTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO push_subscriptions (endpoint, user_id, p256dh, auth, created_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (endpoint) DO UPDATE SET user_id = excluded.user_id, p256dh = excluded.p256dh, auth = excluded.auth,
			created_at = excluded.created_at`,
			p.Endpoint, actor, p.P256dh, p.Auth, s.now().Format(timeLayout)); err != nil {
			return err
		}
		// Apps report at every start: the least recent ones are browsers nobody uses any more.
		if _, err := tx.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE user_id = ?1 AND endpoint <> ?2 AND endpoint NOT IN
			(SELECT endpoint FROM push_subscriptions WHERE user_id = ?1 ORDER BY created_at DESC, endpoint = ?2 DESC LIMIT ?3)`,
			actor, p.Endpoint, maxDevices); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO notification_settings (user_id, time_zone) VALUES (?, ?)
			ON CONFLICT (user_id) DO UPDATE SET time_zone = excluded.time_zone`, actor, timeZone)
		return err
	})
}

func (s *Store) RemovePushSubscription(ctx context.Context, actor, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE endpoint = ? AND user_id = ?`, endpoint, actor)
	return err
}

// ForgetPushSubscription drops a device its push service no longer knows.
func (s *Store) ForgetPushSubscription(ctx context.Context, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE endpoint = ?`, endpoint)
	return err
}

func (s *Store) PushSubscriptions(ctx context.Context, user string) ([]PushSubscription, error) {
	return pushSubscriptions(ctx, s.db, user)
}

func pushSubscriptions(ctx context.Context, q querier, user string) ([]PushSubscription, error) {
	rows, err := q.QueryContext(ctx, `SELECT endpoint, p256dh, auth FROM push_subscriptions WHERE user_id = ? ORDER BY created_at`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PushSubscription{}
	for rows.Next() {
		var p PushSubscription
		if err := rows.Scan(&p.Endpoint, &p.P256dh, &p.Auth); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// --- Settings --------------------------------------------------------------------------------------

type NotificationSettings struct {
	Added, Changed, Todos, Birthdays bool
	BirthdayDays                     int    // an early reminder this many days before, 0 for none
	Morning                          string // "HH:MM" in TimeZone, for birthdays and to-dos due that day
	// QuietFrom and QuietTo are "HH:MM" in TimeZone, both nil for no quiet hours.
	QuietFrom, QuietTo *string
	TimeZone           string // set by the user's devices
}

func (s *Store) NotificationSettings(ctx context.Context, user string) (NotificationSettings, error) {
	return notificationSettings(ctx, s.db, user)
}

func notificationSettings(ctx context.Context, q querier, user string) (NotificationSettings, error) {
	from, to := "22:00", "07:00"
	n := NotificationSettings{Added: true, Changed: true, Todos: true, Birthdays: true, BirthdayDays: 7, Morning: "09:00",
		QuietFrom: &from, QuietTo: &to, TimeZone: "Europe/Brussels"}
	err := q.QueryRowContext(ctx, `SELECT added, changed, todos, birthdays, birthday_days, morning, quiet_from, quiet_to, time_zone
		FROM notification_settings WHERE user_id = ?`, user).
		Scan(&n.Added, &n.Changed, &n.Todos, &n.Birthdays, &n.BirthdayDays, &n.Morning, &n.QuietFrom, &n.QuietTo, &n.TimeZone)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return n, err
}

func validClock(v string) bool {
	_, err := time.Parse(clockLayout, v)
	return err == nil && len(v) == len(clockLayout)
}

func (s *Store) UpdateNotificationSettings(ctx context.Context, actor string, n NotificationSettings) (NotificationSettings, error) {
	if !validClock(n.Morning) {
		return NotificationSettings{}, invalid("morningAt must be HH:MM")
	}
	if n.BirthdayDays < 0 || n.BirthdayDays > maxBirthdayDays {
		return NotificationSettings{}, invalid("birthdayDaysBefore must be 0 to 30")
	}
	if (n.QuietFrom == nil) != (n.QuietTo == nil) {
		return NotificationSettings{}, invalid("quietFrom and quietTo go together")
	}
	if n.QuietFrom != nil {
		for _, v := range []string{*n.QuietFrom, *n.QuietTo} {
			if !validClock(v) {
				return NotificationSettings{}, invalid("quiet hours must be HH:MM")
			}
		}
		if *n.QuietFrom == *n.QuietTo {
			return NotificationSettings{}, invalid("quiet hours must start and end at different times")
		}
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO notification_settings
		(user_id, added, changed, todos, birthdays, birthday_days, morning, quiet_from, quiet_to) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (user_id) DO UPDATE SET added = excluded.added, changed = excluded.changed, todos = excluded.todos,
		birthdays = excluded.birthdays, birthday_days = excluded.birthday_days, morning = excluded.morning,
		quiet_from = excluded.quiet_from, quiet_to = excluded.quiet_to`,
		actor, n.Added, n.Changed, n.Todos, n.Birthdays, n.BirthdayDays, n.Morning, n.QuietFrom, n.QuietTo); err != nil {
		return NotificationSettings{}, err
	}
	return s.NotificationSettings(ctx, actor)
}

func (n NotificationSettings) wants(kind string) bool {
	switch kind {
	case NotifyAdded:
		return n.Added
	case NotifyChanged, NotifyCancelled:
		return n.Changed
	case NotifyAssigned, NotifyDue:
		return n.Todos
	case NotifyBirthday:
		return n.Birthdays
	}
	return true
}

// quietUntil returns when the quiet hours holding at end, or false outside them.
func (n NotificationSettings) quietUntil(at time.Time) (time.Time, bool) {
	loc, err := time.LoadLocation(n.TimeZone)
	if err != nil || n.QuietFrom == nil || n.QuietTo == nil {
		return time.Time{}, false
	}
	local := at.In(loc)
	clock := local.Format(clockLayout)
	from, to := *n.QuietFrom, *n.QuietTo
	overnight := from > to
	quiet := (clock >= from && clock < to) || (overnight && (clock >= from || clock < to))
	end, err := time.Parse(clockLayout, to)
	if !quiet || err != nil {
		return time.Time{}, false
	}
	day := local.Day()
	if overnight && clock >= from {
		day++
	}
	return time.Date(local.Year(), local.Month(), day, end.Hour(), end.Minute(), 0, 0, loc), true
}

// --- Alarms ----------------------------------------------------------------------------------------

func alarmsOf(ctx context.Context, q querier, user, seriesID string) ([]int, error) {
	rows, err := q.QueryContext(ctx, `SELECT minutes FROM event_alarms WHERE event_id = ? AND user_id = ? ORDER BY minutes`, seriesID, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []int{}
	for rows.Next() {
		var m int
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// setAlarms replaces actor's own alarms on an event they see; on a changed occurrence, those of its series.
func (s *Store) setAlarms(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	e, err := loadEvent(ctx, tx, actor, m.TargetID)
	if err != nil {
		return err
	}
	if m.Alarms == nil {
		return invalid("alarms is required; empty removes them")
	}
	if err := s.writeAlarms(ctx, tx, actor, e.masterID, *m.Alarms); err != nil {
		return err
	}
	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET version = ?1 WHERE id = ?2 OR recurrence_of = ?2`, v, e.masterID); err != nil {
		return err
	}
	return touchCalendar(ctx, tx, e.calendarID, v)
}

func (s *Store) writeAlarms(ctx context.Context, tx *sql.Tx, user, seriesID string, minutes []int) error {
	var allDay bool
	if err := tx.QueryRowContext(ctx, `SELECT all_day FROM events WHERE id = ?`, seriesID).Scan(&allDay); err != nil {
		return err
	}
	lowest := 0
	if allDay {
		lowest = minAllDayMinutes
	}
	wanted := slices.Compact(slices.Sorted(slices.Values(minutes)))
	if len(wanted) > maxAlarms {
		return invalid("an event has at most 5 alarms")
	}
	if len(wanted) > 0 && (wanted[0] < lowest || wanted[len(wanted)-1] > maxAlarmMinutes) {
		return invalid("an alarm rings at most 4 weeks before the event, and not after it starts")
	}
	current, err := alarmsOf(ctx, tx, user, seriesID)
	if err != nil {
		return err
	}
	for _, m := range current {
		if !slices.Contains(wanted, m) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM event_alarms WHERE event_id = ? AND user_id = ? AND minutes = ?`, seriesID, user, m); err != nil {
				return err
			}
		}
	}
	for _, m := range wanted {
		// Alarms that stay keep their creation time: a new one doesn't ring for a moment already past.
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO event_alarms (event_id, user_id, minutes, created_at) VALUES (?, ?, ?, ?)`,
			seriesID, user, m, s.now().Format(timeLayout)); err != nil {
			return err
		}
	}
	return nil
}

// convertAlarms gives everyone with alarms the default one when an event becomes all-day or stops being so:
// "9:00 on the day" or "10 minutes before" would mean something else.
func (s *Store) convertAlarms(ctx context.Context, tx *sql.Tx, seriesID string, allDay bool) error {
	minutes := DefaultAlarm
	if allDay {
		minutes = DefaultAllDayAlarm
	}
	users, err := refs(ctx, tx, `SELECT DISTINCT user_id, '' FROM event_alarms WHERE event_id = ?`, seriesID)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM event_alarms WHERE event_id = ?`, seriesID); err != nil {
		return err
	}
	for _, u := range users {
		if _, err := tx.ExecContext(ctx, `INSERT INTO event_alarms (event_id, user_id, minutes, created_at) VALUES (?, ?, ?, ?)`,
			seriesID, u.ID, minutes, s.now().Format(timeLayout)); err != nil {
			return err
		}
	}
	return nil
}

// continueAlarms copies everyone's alarms to the second half of a split series.
func (s *Store) continueAlarms(ctx context.Context, tx *sql.Tx, actor, from, to string) error {
	e, err := loadEvent(ctx, tx, actor, from)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO event_alarms (event_id, user_id, minutes, created_at)
		SELECT ?, user_id, minutes, created_at FROM event_alarms WHERE event_id = ?`, to, e.masterID); err != nil {
		return err
	}
	var allDay bool
	if err := tx.QueryRowContext(ctx, `SELECT all_day FROM events WHERE id = ?`, to).Scan(&allDay); err != nil {
		return err
	}
	if allDay != e.allDay {
		return s.convertAlarms(ctx, tx, to, allDay)
	}
	return nil
}

// alarmEvent is what computing alarm times needs to know about a series or one-off event.
type alarmEvent struct {
	row     string // the event to show: the series, or a changed occurrence of it
	start   string
	zone    string
	allDay  bool
	rrule   sql.NullString
	exdates []string
}

// QueueAlarms queues every alarm that became due in the last few minutes; already queued ones stay as they are.
func (s *Store) QueueAlarms(ctx context.Context) error {
	now := s.now()
	return s.inTx(ctx, func(tx *sql.Tx) error {
		type alarm struct {
			series, user string
			minutes      int
			created      string
		}
		rows, err := tx.QueryContext(ctx, `SELECT event_id, user_id, minutes, created_at FROM event_alarms ORDER BY event_id`)
		if err != nil {
			return err
		}
		var alarms []alarm
		for rows.Next() {
			var a alarm
			if err := rows.Scan(&a.series, &a.user, &a.minutes, &a.created); err != nil {
				rows.Close()
				return err
			}
			alarms = append(alarms, a)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// The same person's next alarm on the same event, if any.
		following := func(a alarm) (int, bool) {
			next, found := 0, false
			for _, b := range alarms {
				if b.series == a.series && b.user == a.user && b.minutes < a.minutes && (!found || b.minutes > next) {
					next, found = b.minutes, true
				}
			}
			return next, found
		}

		events := map[string][]alarmEvent{}
		for _, a := range alarms {
			group, ok := events[a.series]
			if !ok {
				if group, err = alarmEvents(ctx, tx, a.series); err != nil {
					return err
				}
				events[a.series] = group
			}
			created, err := parseTime(a.created)
			if err != nil {
				return err
			}
			before := time.Duration(a.minutes) * time.Minute
			for _, o := range startsBetween(group, now.Add(before-alarmGrace), now.Add(before)) {
				due := o.at.Add(-before)
				if due.Before(created) {
					continue
				}
				expires := o.over
				if next, ok := following(a); ok {
					expires = alarmExpiry(due, o.at.Add(-time.Duration(next)*time.Minute))
				}
				if !expires.After(due) {
					expires = due.Add(alarmHandover) // "when it starts"
				}
				key := strings.Join([]string{NotifyAlarm, a.user, o.row, o.wall, fmt.Sprint(a.minutes)}, "|")
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO notifications (dedupe, user_id, kind, subject_id, start_at, due_at, expires_at)
					VALUES (?, ?, ?, ?, ?, ?, ?)`, key, a.user, NotifyAlarm, o.row, o.wall, due.UTC().Format(timeLayout),
					expires.UTC().Format(timeLayout)); err != nil {
					return err
				}
			}
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM notifications WHERE due_at < ?`, now.Add(-notificationRetention).Format(timeLayout))
		return err
	})
}

// alarmExpiry leaves some quiet between an alarm delivered late and the next one, unless they are close together.
func alarmExpiry(due, next time.Time) time.Time {
	if t := next.Add(-alarmHandover); t.After(due) {
		return t
	}
	return next
}

// alarmEvents loads an event and, when it repeats, its changed occurrences. The latter are left out of the series.
func alarmEvents(ctx context.Context, q querier, seriesID string) ([]alarmEvent, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, start_at, time_zone, all_day, rrule, exdates, recurrence_id FROM events
		WHERE id = ?1 OR recurrence_of = ?1 ORDER BY recurrence_of IS NOT NULL`, seriesID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []alarmEvent
	for rows.Next() {
		var (
			e       alarmEvent
			exdates string
			changed sql.NullString
		)
		if err := rows.Scan(&e.row, &e.start, &e.zone, &e.allDay, &e.rrule, &exdates, &changed); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(exdates), &e.exdates); err != nil {
			return nil, err
		}
		if changed.Valid && len(out) > 0 {
			out[0].exdates = append(out[0].exdates, changed.String)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

type eventStart struct {
	row, wall string
	at        time.Time
	over      time.Time // when an alarm stops being useful: at the start, or at the end of an all-day event's first day
}

// startsBetween lists the starts within (from, to] of an event's occurrences.
func startsBetween(events []alarmEvent, from, to time.Time) []eventStart {
	var out []eventStart
	for _, e := range events {
		consider := func(wall time.Time) {
			at, err := recur.Instant(wall, e.zone)
			if err == nil && at.After(from) && !at.After(to) {
				over := at
				if e.allDay {
					if over, err = recur.Instant(wall.AddDate(0, 0, 1), e.zone); err != nil {
						return
					}
				}
				out = append(out, eventStart{e.row, recur.FormatWall(wall, e.allDay), at, over})
			}
		}
		start, err := recur.ParseWall(e.start, e.allDay)
		if err != nil {
			continue // checked when it was stored
		}
		if !e.rrule.Valid {
			consider(start)
			continue
		}
		rule, err := recur.Parse(e.rrule.String, start)
		if err != nil {
			continue
		}
		// Wall-clock bounds, widened by more than any zone's offset.
		for _, wall := range rule.Between(from.Add(-24*time.Hour), to.Add(24*time.Hour)) {
			if !slices.Contains(e.exdates, recur.FormatWall(wall, e.allDay)) {
				consider(wall)
			}
		}
	}
	return out
}

// nextStart is the first start after now of an event; its wall is "" when the event is over.
// An all-day event counts until its first day ends.
func nextStart(events []alarmEvent, now time.Time) eventStart {
	var best eventStart
	for _, e := range events {
		ahead := func(wall time.Time) (time.Time, bool) {
			at, err := recur.Instant(wall, e.zone)
			if err != nil {
				return at, false
			}
			over := at
			if e.allDay {
				if over, err = recur.Instant(wall.AddDate(0, 0, 1), e.zone); err != nil {
					return at, false
				}
			}
			return at, over.After(now)
		}
		start, err := recur.ParseWall(e.start, e.allDay)
		if err != nil {
			continue
		}
		candidates := []time.Time{start}
		if e.rrule.Valid {
			candidates = nil
			rule, err := recur.Parse(e.rrule.String, start)
			if err != nil {
				continue
			}
			// Exceptions are skipped one by one; a rule whose remaining dates are all removed gives up.
			wall, ok := rule.After(now.Add(-48 * time.Hour))
			for i := 0; ok && i < 100; i++ {
				if _, ok := ahead(wall); ok && !slices.Contains(e.exdates, recur.FormatWall(wall, e.allDay)) {
					candidates = append(candidates, wall)
					break
				}
				wall, ok = rule.After(wall.Add(time.Minute))
			}
		}
		for _, wall := range candidates {
			if at, ok := ahead(wall); ok && (best.wall == "" || at.Before(best.at)) {
				best = eventStart{row: e.row, wall: recur.FormatWall(wall, e.allDay), at: at}
			}
		}
	}
	return best
}

// --- "Added to an event" -----------------------------------------------------------------------------

func participantsOf(ctx context.Context, q querier, eventID string) ([]string, error) {
	rows, err := refs(ctx, q, `SELECT user_id, '' FROM event_participants WHERE event_id = ?`, eventID)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out, nil
}

// queueAdded tells people newly taking part in an event, or the guardians of children who are, except actor.
func (s *Store) queueAdded(ctx context.Context, tx *sql.Tx, actor, eventID string, previous []string) error {
	current, err := participantsOf(ctx, tx, eventID)
	if err != nil {
		return err
	}
	for _, p := range current {
		if slices.Contains(previous, p) {
			continue
		}
		// Added, removed and added again: one more notification, unless the first still waits.
		if err := s.announceTo(ctx, tx, p, announcement{kind: NotifyAdded, subject: eventID, actor: actor}); err != nil {
			return err
		}
	}
	return nil
}

// --- Sending -----------------------------------------------------------------------------------------

// Notification is one message ready to be written and sent to all of a user's devices.
type Notification struct {
	Key     string
	Kind    string
	UserID  string
	Locale  string // "" when the user follows their device
	Zone    string // the user's
	Expires time.Time
	Devices []PushSubscription

	SubjectID string // an event, a list item or a person
	Title     string // of the event, the to-do's text or the person's name
	StartWall string // of the occurrence concerned, in EventZone; or the day of the to-do or birthday, "" if none
	AllDay    bool
	Actor     string // display name of who did it
	About     string // display name of the child concerned, "" for the user themselves

	// Events
	SeriesID                  string
	Location                  string
	EndWall                   string // set when TimeChanged or PlaceChanged
	EventZone                 string
	Repeats                   bool
	HasAlarms                 bool
	TimeChanged, PlaceChanged bool
	Following                 bool // cancelled together with the later dates

	ListID, ListTitle string // to-dos
	Turns             int    // birthdays: the age reached
}

// DueNotifications returns what must be sent now. What no longer matters is dropped: its subject is gone, over or
// hidden from the user, or the kind is switched off. Quiet hours postpone news about what others did.
// Devices may be empty: the caller reports that nobody could be reached.
func (s *Store) DueNotifications(ctx context.Context) ([]Notification, error) {
	now := s.now()
	var out []Notification
	err := s.inTx(ctx, func(tx *sql.Tx) error {
		out = nil
		type row struct {
			n                             Notification
			start, actor, about, previous sql.NullString
			expires                       string
		}
		rows, err := tx.QueryContext(ctx, `SELECT dedupe, user_id, kind, subject_id, start_at, actor_id, about_id, previous, expires_at FROM notifications
			WHERE done_at IS NULL AND due_at <= ? ORDER BY due_at LIMIT 200`, now.Format(timeLayout))
		if err != nil {
			return err
		}
		var due []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.n.Key, &r.n.UserID, &r.n.Kind, &r.n.SubjectID, &r.start, &r.actor, &r.about, &r.previous, &r.expires); err != nil {
				rows.Close()
				return err
			}
			due = append(due, r)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		for _, r := range due {
			n := r.n
			if n.Expires, err = parseTime(r.expires); err != nil {
				return err
			}
			settings, err := notificationSettings(ctx, tx, n.UserID)
			if err != nil {
				return err
			}
			n.Zone = settings.TimeZone
			if n.Devices, err = pushSubscriptions(ctx, tx, n.UserID); err != nil {
				return err
			}
			drop := !now.Before(n.Expires) || !settings.wants(n.Kind)
			// People choose when alarms and the news of the day come, even at night.
			if !drop && n.Kind != NotifyAlarm && n.Kind != NotifyDue && n.Kind != NotifyBirthday {
				if until, quiet := settings.quietUntil(now); quiet {
					if _, err := tx.ExecContext(ctx, `UPDATE notifications SET due_at = ? WHERE dedupe = ?`,
						until.UTC().Format(timeLayout), n.Key); err != nil {
						return err
					}
					continue
				}
			}
			if !drop {
				if err := tx.QueryRowContext(ctx, `SELECT COALESCE(locale, '') FROM users WHERE id = ?`, n.UserID).Scan(&n.Locale); err != nil {
					return err
				}
				n.StartWall = r.start.String
				var ok bool
				switch n.Kind {
				case NotifyCancelled:
					ok, err = s.describeCancelled(ctx, tx, &n, r.actor.String, r.previous.String)
				case NotifyBirthday:
					ok, err = describeBirthday(ctx, tx, &n)
				case NotifyAssigned, NotifyDue:
					ok, err = describeTodo(ctx, tx, &n, r.actor.String, r.about.String)
				default:
					ok, err = describeEvent(ctx, tx, &n, now, r.actor.String, r.about.String, r.previous.String)
				}
				if err != nil {
					return err
				}
				drop = !ok
			}
			if drop {
				if err := finish(ctx, tx, n.Key, now); err != nil {
					return err
				}
				continue
			}
			out = append(out, n)
		}
		return nil
	})
	return out, err
}

// describeEvent fills in the event as the user sees it now; false when there is nothing left to tell.
func describeEvent(ctx context.Context, tx *sql.Tx, n *Notification, now time.Time, actor, about, previous string) (bool, error) {
	var rrule sql.NullString
	err := tx.QueryRowContext(ctx, `SELECT m.id, e.title, e.location, e.time_zone, e.all_day, m.rrule,
		EXISTS (SELECT 1 FROM event_alarms a WHERE a.event_id = m.id AND a.user_id = ?1)`+
		eventFromSQL+`WHERE e.id = ?2 AND `+eventVisibleSQL, n.UserID, n.SubjectID).
		Scan(&n.SeriesID, &n.Title, &n.Location, &n.EventZone, &n.AllDay, &rrule, &n.HasAlarms)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	n.Repeats = rrule.Valid
	if n.Kind == NotifyAlarm {
		return true, nil
	}

	events, err := alarmEvents(ctx, tx, n.SubjectID)
	if err != nil {
		return false, err
	}
	next := nextStart(events, now)
	if n.StartWall = next.wall; next.wall == "" {
		return false, nil
	}
	if n.Actor, err = displayName(ctx, tx, actor); err != nil {
		return false, err
	}
	if n.Kind == NotifyChanged {
		return describeChange(ctx, tx, n, next, previous)
	}
	taking, err := participantsOf(ctx, tx, n.SubjectID)
	if err != nil || !slices.Contains(taking, about) {
		return false, err // removed again meanwhile
	}
	if about != n.UserID {
		n.About, err = displayName(ctx, tx, about)
	}
	return true, err
}

func finish(ctx context.Context, tx *sql.Tx, key string, now time.Time) error {
	_, err := tx.ExecContext(ctx, `UPDATE notifications SET done_at = ? WHERE dedupe = ?`, now.Format(timeLayout), key)
	return err
}

// NotificationSent closes a notification that reached at least one device.
func (s *Store) NotificationSent(ctx context.Context, key string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error { return finish(ctx, tx, key, s.now()) })
}

// NotificationFailed plans another try, a little later each time, for as long as the notification is of use.
func (s *Store) NotificationFailed(ctx context.Context, key string) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		var attempts int
		if err := tx.QueryRowContext(ctx, `UPDATE notifications SET attempts = attempts + 1 WHERE dedupe = ? RETURNING attempts`, key).
			Scan(&attempts); err != nil {
			return err
		}
		delay := min(time.Duration(1<<min(attempts, 10))*30*time.Second, maxRetryDelay)
		_, err := tx.ExecContext(ctx, `UPDATE notifications SET due_at = ? WHERE dedupe = ?`,
			s.now().Add(delay).Format(timeLayout), key)
		return err
	})
}
