package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zoyhar/FamilyHub/server/internal/recur"
)

const (
	MutationCreateCalendar    = "createCalendar"
	MutationUpdateCalendar    = "updateCalendar"
	MutationDeleteCalendar    = "deleteCalendar"
	MutationCreateEvent       = "createEvent"
	MutationUpdateEvent       = "updateEvent"
	MutationDeleteEvent       = "deleteEvent"
	MutationExcludeOccurrence = "excludeOccurrence"

	objectCalendar = "calendar"
	objectEvent    = "event"

	maxCalendarName  = 60
	maxEventTitle    = 200
	maxEventNotes    = 5000
	maxEventLocation = 300
	maxParticipants  = 50
)

var colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Calendar is a calendar as one viewer may see it, with the events that changed since the device's copy.
type Calendar struct {
	ID           string
	Name         string
	Color        string
	OwnerID      string
	Audience     []Principal
	Version      int64
	CanManage    bool
	CanAddEvents bool
	Full         bool
	Events       []Event
	EventIDs     []string
}

type Event struct {
	ID             string
	CalendarID     string
	Title          string
	Notes          string
	Location       string
	Start          string
	End            string
	AllDay         bool
	TimeZone       string
	RRule          *string
	Exdates        []string
	RecurrenceOf   *string
	RecurrenceID   *string
	Participants   []string
	CustomAudience bool
	Audience       []Principal
	CreatedBy      string
	UpdatedAt      time.Time
	CanDelete      bool
	CanShare       bool
	Place          *Place
	Comments       []Comment
	Photos         []Photo
	// Alarms are the viewer's own, on the event or its series.
	Alarms []int
}

// Place is where an event happens, as found by the address search.
type Place struct {
	ID      string  `json:"id"`
	Address string  `json:"address"`
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
}

func placeJSON(p *Place) (sql.NullString, error) {
	if p == nil {
		return sql.NullString{}, nil
	}
	if !(strings.HasPrefix(p.ID, "google:") || strings.HasPrefix(p.ID, "osm:")) || len(p.ID) > 300 {
		return sql.NullString{}, invalid("place.id must come from the address search")
	}
	if strings.TrimSpace(p.Address) == "" || utf8.RuneCountInString(p.Address) > maxEventLocation {
		return sql.NullString{}, invalid("place.address is required and at most 300 characters")
	}
	if p.Lat < -90 || p.Lat > 90 || p.Lng < -180 || p.Lng > 180 {
		return sql.NullString{}, invalid("place has an impossible position")
	}
	b, err := json.Marshal(p)
	return sql.NullString{String: string(b), Valid: true}, err
}

// inAudienceSQL is true when ?1 is in the audience of the given object.
func inAudienceSQL(objectType, idExpr string) string {
	return `EXISTS (SELECT 1 FROM audience_entries a WHERE a.object_type = '` + objectType + `' AND a.object_id = ` + idExpr + ` AND (
		(a.principal_type = 'user' AND a.principal_id = ?1)
		OR (a.principal_type = 'household' AND a.principal_id IN (SELECT household_id FROM memberships WHERE user_id = ?1))
		OR (a.principal_type = 'group' AND a.principal_id IN (SELECT group_id FROM group_members WHERE user_id = ?1))))`
}

// calendarMemberSQL: ?1 may add events to calendar c.
var calendarMemberSQL = `(c.owner_id = ?1 OR ` + inAudienceSQL(objectCalendar, "c.id") + `)`

// eventVisibleSQL: ?1 may see event e of calendar c; m is e's series (e itself unless e is a changed
// occurrence, which is visible exactly when its series is). Visible to its creator while they have the calendar, its owner,
// its participants and their guardians, and its audience: the calendar's, or its own when custom.
var eventVisibleSQL = `((m.created_by = ?1 AND ` + calendarMemberSQL + `) OR c.owner_id = ?1
	OR EXISTS (SELECT 1 FROM event_participants p WHERE p.event_id IN (m.id, e.id)
		AND (p.user_id = ?1 OR p.user_id IN (SELECT child_id FROM guardians WHERE guardian_id = ?1)))
	OR (m.custom_audience = 0 AND ` + inAudienceSQL(objectCalendar, "c.id") + `)
	OR (m.custom_audience = 1 AND ` + inAudienceSQL(objectEvent, "m.id") + `))`

const eventFromSQL = ` FROM events e JOIN events m ON m.id = COALESCE(e.recurrence_of, e.id) JOIN calendars c ON c.id = e.calendar_id `

// hasVisibleEventSQL: calendar c, from the enclosing query, holds an event ?1 may see.
var hasVisibleEventSQL = `EXISTS (SELECT 1 FROM events e JOIN events m ON m.id = COALESCE(e.recurrence_of, e.id)
	WHERE e.calendar_id = c.id AND ` + eventVisibleSQL + `)`

type calendarAccess struct {
	owner     string
	canManage bool
	canAdd    bool
}

func accessToCalendar(ctx context.Context, q querier, viewer, calendarID string) (calendarAccess, error) {
	var a calendarAccess
	var member, visible bool
	err := q.QueryRowContext(ctx, `SELECT c.owner_id, `+calendarMemberSQL+`, `+hasVisibleEventSQL+`
		FROM calendars c WHERE c.id = ?2`, viewer, calendarID).Scan(&a.owner, &member, &visible)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !member && !visible) {
		return calendarAccess{}, ErrNotFound
	}
	if err != nil {
		return calendarAccess{}, err
	}
	a.canManage = a.owner == viewer
	a.canAdd = member
	return a, nil
}

// eventRow is what rights checks need to know about an event the viewer can see.
type eventRow struct {
	id, calendarID, masterID string
	isOverride               bool
	createdBy, masterBy      string
	calendarOwner            string
	start, end, timeZone     string
	allDay                   bool
	rrule                    sql.NullString
	exdates                  []string
}

func loadEvent(ctx context.Context, q querier, viewer, eventID string) (eventRow, error) {
	var (
		r         eventRow
		createdBy sql.NullString
		masterBy  sql.NullString
		exdates   string
	)
	err := q.QueryRowContext(ctx, `SELECT e.id, e.calendar_id, m.id, e.recurrence_of IS NOT NULL, e.created_by, m.created_by,
		c.owner_id, e.start_at, e.end_at, e.time_zone, e.all_day, e.rrule, e.exdates`+eventFromSQL+`
		WHERE e.id = ?2 AND `+eventVisibleSQL, viewer, eventID).
		Scan(&r.id, &r.calendarID, &r.masterID, &r.isOverride, &createdBy, &masterBy, &r.calendarOwner,
			&r.start, &r.end, &r.timeZone, &r.allDay, &r.rrule, &exdates)
	if errors.Is(err, sql.ErrNoRows) {
		return eventRow{}, ErrNotFound
	}
	if err != nil {
		return eventRow{}, err
	}
	r.createdBy, r.masterBy = createdBy.String, masterBy.String
	if err := json.Unmarshal([]byte(exdates), &r.exdates); err != nil {
		return eventRow{}, err
	}
	return r, nil
}

// canDelete: removing is for whoever created the event or its series, and the calendar's owner.
func (r eventRow) canDelete(viewer string) bool {
	return r.createdBy == viewer || r.masterBy == viewer || r.calendarOwner == viewer
}

// canShare: who sees an event, and which calendar holds it, is the series creator's call.
func (r eventRow) canShare(viewer string) bool {
	return !r.isOverride && r.masterBy == viewer
}

// touchCalendar stamps an event change on its calendar so devices fetch it.
func touchCalendar(ctx context.Context, tx *sql.Tx, calendarID string, version int64) error {
	_, err := tx.ExecContext(ctx, `UPDATE calendars SET version = ? WHERE id = ?`, version, calendarID)
	return err
}

// --- Calendars -------------------------------------------------------------------------------

func (s *Store) createCalendar(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	if m.Title == nil || m.Color == nil {
		return invalid("name and color are required")
	}
	name, err := cleanText(*m.Title, maxCalendarName, "name")
	if err != nil {
		return err
	}
	if !colorPattern.MatchString(*m.Color) {
		return invalid("color must be #rrggbb")
	}
	if taken, err := exists(ctx, tx, `SELECT 1 FROM calendars WHERE id = ?`, m.TargetID); err != nil {
		return err
	} else if taken {
		return conflict("already_exists", "a calendar with this id already exists")
	}
	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	now := s.now().Format(timeLayout)
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO calendars (id, owner_id, name, color, version, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.TargetID, actor, name, strings.ToLower(*m.Color), v, now, now); err != nil {
		return err
	}
	if m.Audience == nil {
		return invalid("audience is required; empty keeps the calendar personal")
	}
	return s.setAudience(ctx, tx, actor, objectCalendar, m.TargetID, *m.Audience)
}

func (s *Store) updateCalendar(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	a, err := accessToCalendar(ctx, tx, actor, m.TargetID)
	if err != nil {
		return err
	}
	if !a.canManage {
		return ErrForbidden
	}
	if m.Title != nil {
		name, err := cleanText(*m.Title, maxCalendarName, "name")
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE calendars SET name = ? WHERE id = ?`, name, m.TargetID); err != nil {
			return err
		}
	}
	if m.Color != nil {
		if !colorPattern.MatchString(*m.Color) {
			return invalid("color must be #rrggbb")
		}
		if _, err := tx.ExecContext(ctx, `UPDATE calendars SET color = ? WHERE id = ?`, strings.ToLower(*m.Color), m.TargetID); err != nil {
			return err
		}
	}
	if m.Audience != nil {
		if err := s.setAudience(ctx, tx, actor, objectCalendar, m.TargetID, *m.Audience); err != nil {
			return err
		}
	}
	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE calendars SET version = ?, updated_at = ? WHERE id = ?`,
		v, s.now().Format(timeLayout), m.TargetID); err != nil || m.Audience == nil {
		return err
	}
	// Devices that already knew the calendar get the events they may now see.
	_, err = tx.ExecContext(ctx, `UPDATE events SET version = ? WHERE calendar_id = ?`, v, m.TargetID)
	return err
}

func (s *Store) deleteCalendar(ctx context.Context, tx *sql.Tx, actor, calendarID string) error {
	a, err := accessToCalendar(ctx, tx, actor, calendarID)
	if err != nil {
		return err
	}
	if !a.canManage {
		return ErrForbidden
	}
	withAlarms, err := refs(ctx, tx, `SELECT DISTINCT e.id, '' FROM events e JOIN event_alarms a ON a.event_id = e.id WHERE e.calendar_id = ?`, calendarID)
	if err != nil {
		return err
	}
	cancelled := make([]cancellation, 0, len(withAlarms))
	for _, e := range withAlarms {
		c, err := s.beforeCancelling(ctx, tx, actor, e.ID)
		if err != nil {
			return err
		}
		cancelled = append(cancelled, c)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM calendars WHERE id = ?`, calendarID); err != nil {
		return err
	}
	for _, c := range cancelled {
		if err := s.queueCancelled(ctx, tx, actor, c, false); err != nil {
			return err
		}
	}
	return nil
}

// --- Events ----------------------------------------------------------------------------------

// eventTimes is the timing of an event, validated as a whole.
type eventTimes struct {
	start, end, zone string
	allDay           bool
	rrule            *string
}

func (t eventTimes) check() (time.Time, error) {
	if !recur.ValidZone(t.zone) {
		return time.Time{}, invalid("timeZone must be an IANA time zone")
	}
	start, err := recur.ParseWall(t.start, t.allDay)
	if err != nil {
		return time.Time{}, invalid("start must be YYYY-MM-DDTHH:MM, or YYYY-MM-DD for all-day events")
	}
	end, err := recur.ParseWall(t.end, t.allDay)
	if err != nil {
		return time.Time{}, invalid("end must have the same format as start")
	}
	if end.Before(start) {
		return time.Time{}, invalid("an event can't end before it starts")
	}
	if start.Year() < minYear || end.Year() > maxYear {
		return time.Time{}, invalid("events are between the years 1900 and 2200")
	}
	if t.rrule != nil {
		rule, err := recur.Parse(*t.rrule, start)
		if err != nil {
			return time.Time{}, invalid("rrule: " + err.Error())
		}
		if _, ok := rule.After(start); !ok {
			return time.Time{}, invalid("rrule: it never happens")
		}
	}
	return start, nil
}

func textField(v *string, max int, what string, required bool) (string, error) {
	if v == nil {
		if required {
			return "", invalid(what + " is required")
		}
		return "", nil
	}
	if required {
		return cleanText(*v, max, what)
	}
	text := strings.TrimSpace(*v)
	if utf8.RuneCountInString(text) > max {
		return "", invalid(what + " is too long")
	}
	return text, nil
}

// previous are the people already on the event, or on the series it comes from: they stay welcome when they no longer
// share a household or group with actor, who may not even see them in the form.
func (s *Store) setParticipants(ctx context.Context, tx *sql.Tx, actor, eventID string, people, previous []string) error {
	if len(people) > maxParticipants {
		return invalid("an event is for at most 50 people")
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM event_participants WHERE event_id = ?`, eventID); err != nil {
		return err
	}
	for _, p := range people {
		if known, err := exists(ctx, tx, `SELECT 1 FROM users WHERE id = ?`, p); err != nil {
			return err
		} else if !known {
			continue // deleted since this device last heard
		}
		ok, err := isContact(ctx, tx, actor, p)
		if err != nil {
			return err
		}
		if !ok && !slices.Contains(previous, p) {
			return invalid("participants must share a household or group with you")
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO event_participants (event_id, user_id) VALUES (?, ?)`, eventID, p); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) createEvent(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	if taken, err := exists(ctx, tx, `SELECT 1 FROM events WHERE id = ?`, m.TargetID); err != nil {
		return err
	} else if taken {
		return conflict("already_exists", "an event with this id already exists")
	}
	title, err := textField(m.Title, maxEventTitle, "title", true)
	if err != nil {
		return err
	}
	notes, err := textField(m.Notes, maxEventNotes, "notes", false)
	if err != nil {
		return err
	}
	location, err := textField(m.Location, maxEventLocation, "location", false)
	if err != nil {
		return err
	}
	if m.Start == nil || m.End == nil || m.TimeZone == nil {
		return invalid("start, end and timeZone are required")
	}
	t := eventTimes{start: *m.Start, end: *m.End, zone: *m.TimeZone, allDay: m.AllDay != nil && *m.AllDay}
	if m.SetRRule {
		t.rrule = m.RRule
	}

	calendarID := m.CalendarID
	var recurrenceOf, recurrenceID sql.NullString
	custom := m.CustomAudience != nil && *m.CustomAudience
	if m.RecurrenceOf != "" {
		// A changed occurrence takes its calendar and visibility from its series.
		series, err := loadEvent(ctx, tx, actor, m.RecurrenceOf)
		if err != nil {
			return err
		}
		if series.isOverride || !series.rrule.Valid {
			return invalid("recurrenceOf must be a repeating event")
		}
		if t.rrule != nil {
			return invalid("a single occurrence doesn't repeat")
		}
		if err := occursIn(series, m.RecurrenceID); err != nil {
			return err
		}
		taken, err := exists(ctx, tx, `SELECT 1 FROM events WHERE recurrence_of = ? AND recurrence_id = ?`, series.id, m.RecurrenceID)
		if err != nil {
			return err
		}
		if taken {
			return conflict("already_exists", "this occurrence was already changed")
		}
		calendarID, custom = series.calendarID, false
		recurrenceOf = sql.NullString{String: series.id, Valid: true}
		recurrenceID = sql.NullString{String: m.RecurrenceID, Valid: true}
	} else {
		a, err := accessToCalendar(ctx, tx, actor, calendarID)
		if err != nil {
			return err
		}
		if !a.canAdd {
			return ErrForbidden
		}
	}
	if _, err := t.check(); err != nil {
		return err
	}
	place, err := placeJSON(m.Place)
	if err != nil {
		return err
	}
	if full, err := hasMany(ctx, tx, maxCalendarEvents, `SELECT 1 FROM events WHERE calendar_id = ?`, calendarID); err != nil {
		return err
	} else if full {
		return conflict("too_many", "this calendar is full")
	}

	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	now := s.now().Format(timeLayout)
	if _, err := tx.ExecContext(ctx, `INSERT INTO events (id, calendar_id, title, notes, location, place, start_at, end_at, all_day,
		time_zone, rrule, recurrence_of, recurrence_id, custom_audience, created_by, version, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.TargetID, calendarID, title, notes, location, place, t.start, t.end, t.allDay, t.zone, nullString(t.rrule),
		recurrenceOf, recurrenceID, custom, actor, v, now, now); err != nil {
		return err
	}
	// Who took part before: only the others are told they were added.
	before := m.ContinuesEvent
	if recurrenceOf.Valid {
		before = recurrenceOf.String
	}
	if m.ContinuesEvent != "" {
		if err := s.continueAlarms(ctx, tx, actor, m.ContinuesEvent, m.TargetID); err != nil {
			return err
		}
		if err := forgetCut(ctx, tx, actor, m.ContinuesEvent); err != nil {
			return err
		}
		if err := s.moveOccurrences(ctx, tx, m.ContinuesEvent, m.TargetID, t.start[:len(time.DateOnly)], t, v); err != nil {
			return err
		}
	} else if m.Alarms != nil && !recurrenceOf.Valid {
		if err := s.writeAlarms(ctx, tx, actor, m.TargetID, *m.Alarms); err != nil {
			return err
		}
	}
	if m.Participants != nil {
		previous, err := participantsOf(ctx, tx, before)
		if err != nil {
			return err
		}
		if err := s.setParticipants(ctx, tx, actor, m.TargetID, *m.Participants, previous); err != nil {
			return err
		}
		if err := s.queueAdded(ctx, tx, actor, m.TargetID, previous); err != nil {
			return err
		}
	}
	if recurrenceOf.Valid || m.ContinuesEvent != "" {
		if err := s.queueChangedPart(ctx, tx, actor, m); err != nil {
			return err
		}
	}
	if custom {
		var audience, inherited []Principal
		if m.ContinuesEvent != "" {
			if inherited, err = audienceOf(ctx, tx, objectEvent, m.ContinuesEvent); err != nil {
				return err
			}
		}
		if m.Audience != nil {
			audience = *m.Audience
		}
		if err := s.setAudience(ctx, tx, actor, objectEvent, m.TargetID, audience, inherited...); err != nil {
			return err
		}
	}
	return touchCalendar(ctx, tx, calendarID, v)
}

// occursIn checks that wall is an occurrence of the series that hasn't been removed.
func occursIn(series eventRow, wall string) error {
	start, err := recur.ParseWall(series.start, series.allDay)
	if err != nil {
		return err
	}
	rule, err := recur.Parse(series.rrule.String, start)
	if err != nil {
		return invalid("the rule of this series isn't supported any more")
	}
	at, err := recur.ParseWall(wall, series.allDay)
	if err != nil || !rule.Occurs(at) || slices.Contains(series.exdates, wall) {
		return invalid("recurrenceId is not an occurrence of the series")
	}
	return nil
}

func (s *Store) updateEvent(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	e, err := loadEvent(ctx, tx, actor, m.TargetID)
	if err != nil {
		return err
	}
	before, err := lookOf(ctx, tx, e.id)
	if err != nil {
		return err
	}
	var cancelled cancellation
	if m.SetRRule && e.rrule.Valid {
		if cancelled, err = s.beforeCancelling(ctx, tx, actor, e.id); err != nil {
			return err
		}
	}
	sets, args := []string{}, []any{}
	set := func(col string, v any) { sets, args = append(sets, col+" = ?"), append(args, v) }

	for _, f := range []struct {
		v        *string
		col      string
		max      int
		required bool
	}{{m.Title, "title", maxEventTitle, true}, {m.Notes, "notes", maxEventNotes, false}, {m.Location, "location", maxEventLocation, false}} {
		if f.v == nil {
			continue
		}
		v, err := textField(f.v, f.max, f.col, f.required)
		if err != nil {
			return err
		}
		set(f.col, v)
	}

	if m.ClearPlace {
		set("place", nil)
	} else if m.Place != nil {
		place, err := placeJSON(m.Place)
		if err != nil {
			return err
		}
		set("place", place)
	}

	t := eventTimes{start: e.start, end: e.end, zone: e.timeZone, allDay: e.allDay}
	if e.rrule.Valid {
		t.rrule = &e.rrule.String
	}
	timing := false
	if m.Start != nil {
		t.start, timing = *m.Start, true
	}
	if m.End != nil {
		t.end = *m.End
	}
	if m.TimeZone != nil {
		t.zone = *m.TimeZone
	}
	if m.AllDay != nil {
		t.allDay, timing = *m.AllDay, timing || *m.AllDay != e.allDay
	}
	if m.SetRRule {
		if e.isOverride && m.RRule != nil {
			return invalid("a single occurrence doesn't repeat")
		}
		t.rrule, timing = m.RRule, true
	}
	if m.Start != nil || m.End != nil || m.TimeZone != nil || m.AllDay != nil || m.SetRRule {
		if _, err := t.check(); err != nil {
			return err
		}
		set("start_at", t.start)
		set("end_at", t.end)
		set("time_zone", t.zone)
		set("all_day", t.allDay)
		set("rrule", nullString(t.rrule))
	}

	calendarID := e.calendarID
	if m.CalendarID != "" && m.CalendarID != e.calendarID {
		if !e.canShare(actor) {
			return ErrForbidden
		}
		a, err := accessToCalendar(ctx, tx, actor, m.CalendarID)
		if err != nil {
			return err
		}
		if !a.canAdd {
			return ErrForbidden
		}
		calendarID = m.CalendarID
		set("calendar_id", calendarID)
	}
	if m.CustomAudience != nil || m.Audience != nil {
		if !e.canShare(actor) {
			return ErrForbidden
		}
		if m.CustomAudience != nil {
			set("custom_audience", *m.CustomAudience)
		}
		if m.Audience != nil {
			if err := s.setAudience(ctx, tx, actor, objectEvent, e.id, *m.Audience); err != nil {
				return err
			}
		}
	}
	if m.Participants != nil {
		previous, err := participantsOf(ctx, tx, e.id)
		if err != nil {
			return err
		}
		if err := s.setParticipants(ctx, tx, actor, e.id, *m.Participants, previous); err != nil {
			return err
		}
		if err := s.queueAdded(ctx, tx, actor, e.id, previous); err != nil {
			return err
		}
	}
	if t.allDay != e.allDay && !e.isOverride {
		if err := s.convertAlarms(ctx, tx, e.id, t.allDay); err != nil {
			return err
		}
	}

	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	set("version", v)
	set("updated_at", s.now().Format(timeLayout))
	args = append(args, e.id)
	if _, err := tx.ExecContext(ctx, `UPDATE events SET `+strings.Join(sets, ", ")+` WHERE id = ?`, args...); err != nil {
		return err
	}
	if m.Participants != nil || m.Audience != nil || m.CustomAudience != nil {
		// Who may see a series may see its changed occurrences.
		if _, err := tx.ExecContext(ctx, `UPDATE events SET version = ? WHERE recurrence_of = ?`, v, e.id); err != nil {
			return err
		}
	}
	if err := s.queueChanged(ctx, tx, actor, e.id, e.masterID, before); err != nil {
		return err
	}
	if calendarID != e.calendarID {
		if _, err := tx.ExecContext(ctx, `UPDATE events SET calendar_id = ?, version = ? WHERE recurrence_of = ?`, calendarID, v, e.id); err != nil {
			return err
		}
		if err := touchCalendar(ctx, tx, e.calendarID, v); err != nil {
			return err
		}
	}
	if timing && !e.isOverride {
		if err := s.moveOccurrences(ctx, tx, e.id, e.id, "", t, v); err != nil {
			return err
		}
		if err := pruneOccurrences(ctx, tx, e.id, t); err != nil {
			return err
		}
	}
	// Ending a series sooner cancels its last dates; other times are a change, announced above.
	if after, err := lookOf(ctx, tx, e.id); err != nil {
		return err
	} else if after.sameTime(before) {
		if err := s.queueCancelled(ctx, tx, actor, cancelled, true); err != nil {
			return err
		}
	}
	return touchCalendar(ctx, tx, calendarID, v)
}

// moveOccurrences makes what belongs to single dates of a series (removed dates, changed occurrences, comments and
// photos) follow it when its time of day changes, or to another series that takes over from a date on. What has no
// place in the new series is left for pruneOccurrences.
func (s *Store) moveOccurrences(ctx context.Context, tx *sql.Tx, from, to, since string, t eventTimes, version int64) error {
	if t.rrule == nil {
		return nil
	}
	start, err := recur.ParseWall(t.start, t.allDay)
	if err != nil {
		return err
	}
	rule, err := recur.Parse(*t.rrule, start)
	if err != nil {
		return err
	}
	// The same date at the new time; false when it is before since or not a date of the new series.
	moved := func(wall string) (string, bool) {
		date := wall[:len(time.DateOnly)]
		if date < since {
			return "", false
		}
		if !t.allDay {
			date += t.start[len(time.DateOnly):]
		}
		at, err := recur.ParseWall(date, t.allDay)
		return date, err == nil && rule.Occurs(at)
	}

	var list string
	if err := tx.QueryRowContext(ctx, `SELECT exdates FROM events WHERE id = ?`, from).Scan(&list); err != nil {
		return err
	}
	var old []string
	if err := json.Unmarshal([]byte(list), &old); err != nil {
		return err
	}
	exdates := []string{}
	for _, d := range old {
		// One beyond the end of the same series stays, in case that end moves again.
		if wall, ok := moved(d); ok || (from == to && wall != "") {
			exdates = append(exdates, wall)
		}
	}
	b, err := json.Marshal(exdates)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET exdates = ? WHERE id = ?`, string(b), to); err != nil {
		return err
	}

	changed, err := refs(ctx, tx, `SELECT id, recurrence_id FROM events WHERE recurrence_of = ?`, from)
	if err != nil {
		return err
	}
	for _, o := range changed {
		wall, ok := moved(o.Name)
		if !ok || (from == to && wall == o.Name) {
			continue
		}
		look, err := lookOf(ctx, tx, o.ID)
		if err != nil {
			return err
		}
		// One that kept the usual time keeps following it.
		if look.Start == o.Name && look.AllDay == t.allDay {
			if look, err = look.movedTo(wall); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE events SET recurrence_of = ?, recurrence_id = ?, start_at = ?, end_at = ?,
			calendar_id = (SELECT calendar_id FROM events WHERE id = ?1), version = ? WHERE id = ?`,
			to, wall, look.Start, look.End, version, o.ID); err != nil {
			return err
		}
	}

	keys, err := occurrenceFeedbackKeys(ctx, tx, from)
	if err != nil {
		return err
	}
	for _, k := range keys {
		_, at, _ := strings.Cut(k, "/")
		wall, ok := moved(at)
		if !ok {
			continue
		}
		for _, table := range []string{"comments", "photos"} {
			if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET object_id = ? WHERE object_type = 'event' AND object_id = ?`,
				eventObjectID(to, wall), k); err != nil {
				return err
			}
		}
	}
	return nil
}

func occurrenceFeedbackKeys(ctx context.Context, tx *sql.Tx, seriesID string) ([]string, error) {
	keys, err := refs(ctx, tx, `SELECT DISTINCT object_id, '' FROM comments WHERE object_type = 'event' AND substr(object_id, 1, length(?1) + 1) = ?1 || '/'
		UNION SELECT DISTINCT object_id, '' FROM photos WHERE object_type = 'event' AND substr(object_id, 1, length(?1) + 1) = ?1 || '/'`, seriesID)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k.ID)
	}
	return out, err
}

// pruneOccurrences drops changed occurrences that are no longer part of a series after its timing changed.
func pruneOccurrences(ctx context.Context, tx *sql.Tx, seriesID string, t eventTimes) error {
	ids, err := refs(ctx, tx, `SELECT id, recurrence_id FROM events WHERE recurrence_of = ?`, seriesID)
	if err != nil {
		return err
	}
	var rule recur.Rule
	if t.rrule != nil {
		start, err := recur.ParseWall(t.start, t.allDay)
		if err != nil {
			return err
		}
		if rule, err = recur.Parse(*t.rrule, start); err != nil {
			return err
		}
	}
	occurs := func(wall string) bool {
		if t.rrule == nil {
			return false
		}
		at, err := recur.ParseWall(wall, t.allDay)
		return err == nil && rule.Occurs(at)
	}
	for _, o := range ids {
		if !occurs(o.Name) {
			if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE id = ?`, o.ID); err != nil {
				return err
			}
		}
	}
	// Comments and photos of occurrences that no longer exist go too.
	keys, err := occurrenceFeedbackKeys(ctx, tx, seriesID)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if _, wall, _ := strings.Cut(k, "/"); !occurs(wall) {
			if err := deleteFeedbackOf(ctx, tx, k); err != nil {
				return err
			}
		}
	}
	return nil
}

// deleteFeedbackOf removes the comments and photos of one event or occurrence.
func deleteFeedbackOf(ctx context.Context, tx *sql.Tx, objectID string) error {
	for _, table := range []string{"comments", "photos"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+table+` WHERE object_type = 'event' AND object_id = ?`, objectID); err != nil {
			return err
		}
	}
	return nil
}

// eventFeedback loads the comments and photos of an event and of all its occurrences.
func eventFeedback(ctx context.Context, tx *sql.Tx, eventID string) ([]Comment, []Photo, error) {
	recurrence := func(objectID string) *string {
		if _, wall, ok := strings.Cut(objectID, "/"); ok {
			return &wall
		}
		return nil
	}
	const match = `object_type = 'event' AND (object_id = ?1 OR substr(object_id, 1, length(?1) + 1) = ?1 || '/')`
	rows, err := tx.QueryContext(ctx, `SELECT id, object_id, author_id, body, created_at, edited_at FROM comments WHERE `+match+` ORDER BY created_at, id`, eventID)
	if err != nil {
		return nil, nil, err
	}
	comments := []Comment{}
	for rows.Next() {
		var (
			c                 Comment
			objectID, created string
			edited            sql.NullString
		)
		if err := rows.Scan(&c.ID, &objectID, &c.AuthorID, &c.Text, &created, &edited); err != nil {
			rows.Close()
			return nil, nil, err
		}
		c.RecurrenceID = recurrence(objectID)
		if c.CreatedAt, err = parseTime(created); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if edited.Valid {
			e, err := parseTime(edited.String)
			if err != nil {
				rows.Close()
				return nil, nil, err
			}
			c.EditedAt = &e
		}
		comments = append(comments, c)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()

	prows, err := tx.QueryContext(ctx, `SELECT id, object_id, uploaded_by, width, height, created_at FROM photos WHERE `+match+` ORDER BY created_at, id`, eventID)
	if err != nil {
		return nil, nil, err
	}
	defer prows.Close()
	photos := []Photo{}
	for prows.Next() {
		var (
			p                 Photo
			objectID, created string
		)
		if err := prows.Scan(&p.ID, &objectID, &p.UploadedBy, &p.Width, &p.Height, &created); err != nil {
			return nil, nil, err
		}
		p.RecurrenceID = recurrence(objectID)
		if p.CreatedAt, err = parseTime(created); err != nil {
			return nil, nil, err
		}
		photos = append(photos, p)
	}
	return comments, photos, prows.Err()
}

func (s *Store) deleteEvent(ctx context.Context, tx *sql.Tx, actor, eventID string) error {
	e, err := loadEvent(ctx, tx, actor, eventID)
	if err != nil {
		return err
	}
	if !e.canDelete(actor) {
		return ErrForbidden
	}
	var cancelled cancellation
	if !e.isOverride { // without its changed occurrence, a series is back to its usual time
		if cancelled, err = s.beforeCancelling(ctx, tx, actor, e.id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE id = ?`, e.id); err != nil {
		return err
	}
	if err := s.queueCancelled(ctx, tx, actor, cancelled, e.rrule.Valid); err != nil {
		return err
	}
	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	return touchCalendar(ctx, tx, e.calendarID, v)
}

// excludeOccurrence removes one occurrence of a series, and its changed version if any.
func (s *Store) excludeOccurrence(ctx context.Context, tx *sql.Tx, actor string, m Mutation) error {
	e, err := loadEvent(ctx, tx, actor, m.TargetID)
	if err != nil {
		return err
	}
	if e.isOverride || !e.rrule.Valid {
		return invalid("only an occurrence of a repeating event can be removed")
	}
	if !e.canDelete(actor) {
		return ErrForbidden
	}
	if err := occursIn(e, m.RecurrenceID); err != nil {
		return err
	}
	cancelled, err := s.beforeCancelling(ctx, tx, actor, e.id)
	if err != nil {
		return err
	}
	exdates, err := json.Marshal(append(e.exdates, m.RecurrenceID))
	if err != nil {
		return err
	}
	v, err := nextVersion(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE events SET exdates = ?, version = ?, updated_at = ? WHERE id = ?`,
		string(exdates), v, s.now().Format(timeLayout), e.id); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE recurrence_of = ? AND recurrence_id = ?`, e.id, m.RecurrenceID); err != nil {
		return err
	}
	if err := s.queueCancelled(ctx, tx, actor, cancelled, false); err != nil {
		return err
	}
	if err := deleteFeedbackOf(ctx, tx, eventObjectID(e.id, m.RecurrenceID)); err != nil {
		return err
	}
	return touchCalendar(ctx, tx, e.calendarID, v)
}

// --- Sync ------------------------------------------------------------------------------------

// syncCalendars returns the visible calendars whose version differs from the device's, and the known
// ones no longer visible. After the viewer's households, groups or wards changed (their epoch), every
// calendar is resent in full, since events may have become visible without changing.
func syncCalendars(ctx context.Context, tx *sql.Tx, viewer string, known []KnownList) ([]Calendar, []string, error) {
	var epoch int64
	err := tx.QueryRowContext(ctx, `SELECT version FROM visibility_epochs WHERE user_id = ?`, viewer).Scan(&epoch)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}

	rows, err := tx.QueryContext(ctx, `SELECT c.id, c.version FROM calendars c WHERE `+calendarMemberSQL+` OR `+hasVisibleEventSQL, viewer)
	if err != nil {
		return nil, nil, err
	}
	visible := map[string]int64{}
	for rows.Next() {
		var id string
		var v int64
		if err := rows.Scan(&id, &v); err != nil {
			rows.Close()
			return nil, nil, err
		}
		visible[id] = max(v, epoch)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()

	knownVersions := map[string]int64{}
	revoked := []string{}
	for _, k := range known {
		knownVersions[k.ID] = k.Version
		if _, ok := visible[k.ID]; !ok {
			revoked = append(revoked, k.ID)
		}
	}
	out := []Calendar{}
	for id, version := range visible {
		kv, isKnown := knownVersions[id]
		if isKnown && kv == version {
			continue
		}
		since := int64(0)
		if isKnown && epoch <= kv {
			since = kv
		}
		cal, err := calendarSnapshot(ctx, tx, viewer, id, since)
		if err != nil {
			return nil, nil, err
		}
		cal.Version = version
		out = append(out, cal)
	}
	return out, revoked, nil
}

func calendarSnapshot(ctx context.Context, tx *sql.Tx, viewer, calendarID string, since int64) (Calendar, error) {
	a, err := accessToCalendar(ctx, tx, viewer, calendarID)
	if err != nil {
		return Calendar{}, err
	}
	c := Calendar{ID: calendarID, CanManage: a.canManage, CanAddEvents: a.canAdd, Full: since == 0,
		Audience: []Principal{}, Events: []Event{}, EventIDs: []string{}}
	if err := tx.QueryRowContext(ctx, `SELECT name, color, owner_id FROM calendars WHERE id = ?`, calendarID).
		Scan(&c.Name, &c.Color, &c.OwnerID); err != nil {
		return Calendar{}, err
	}
	if a.canManage {
		if c.Audience, err = audienceOf(ctx, tx, objectCalendar, calendarID); err != nil {
			return Calendar{}, err
		}
	}

	rows, err := tx.QueryContext(ctx, `SELECT e.id, e.version, e.title, e.notes, e.location, e.start_at, e.end_at, e.all_day,
		e.time_zone, e.rrule, e.exdates, e.recurrence_of, e.recurrence_id, m.custom_audience, COALESCE(e.created_by, ''),
		COALESCE(m.created_by, ''), e.updated_at, e.place`+eventFromSQL+`
		WHERE e.calendar_id = ?2 AND `+eventVisibleSQL+` ORDER BY e.start_at, e.id`, viewer, calendarID)
	if err != nil {
		return Calendar{}, err
	}
	for rows.Next() {
		var (
			e            Event
			version      int64
			rrule, recOf sql.NullString
			recID        sql.NullString
			exdates      string
			seriesBy     string
			updated      string
			place        sql.NullString
		)
		if err := rows.Scan(&e.ID, &version, &e.Title, &e.Notes, &e.Location, &e.Start, &e.End, &e.AllDay, &e.TimeZone,
			&rrule, &exdates, &recOf, &recID, &e.CustomAudience, &e.CreatedBy, &seriesBy, &updated, &place); err != nil {
			rows.Close()
			return Calendar{}, err
		}
		c.EventIDs = append(c.EventIDs, e.ID)
		if version <= since {
			continue
		}
		e.CalendarID = calendarID
		if rrule.Valid {
			e.RRule = &rrule.String
		}
		if recOf.Valid {
			e.RecurrenceOf, e.RecurrenceID = &recOf.String, &recID.String
		}
		if err := json.Unmarshal([]byte(exdates), &e.Exdates); err != nil {
			rows.Close()
			return Calendar{}, err
		}
		if place.Valid {
			e.Place = &Place{}
			if err := json.Unmarshal([]byte(place.String), e.Place); err != nil {
				rows.Close()
				return Calendar{}, err
			}
		}
		if e.UpdatedAt, err = parseTime(updated); err != nil {
			rows.Close()
			return Calendar{}, err
		}
		row := eventRow{createdBy: e.CreatedBy, masterBy: seriesBy, calendarOwner: c.OwnerID, isOverride: recOf.Valid}
		e.CanDelete, e.CanShare = row.canDelete(viewer), row.canShare(viewer)
		c.Events = append(c.Events, e)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return Calendar{}, err
	}
	rows.Close()

	for i := range c.Events {
		e := &c.Events[i]
		ids, err := refs(ctx, tx, `SELECT user_id, '' FROM event_participants WHERE event_id = ? ORDER BY user_id`, e.ID)
		if err != nil {
			return Calendar{}, err
		}
		e.Participants = make([]string, 0, len(ids))
		for _, p := range ids {
			e.Participants = append(e.Participants, p.ID)
		}
		// A changed occurrence's comments and photos travel with its series, under its recurrenceId.
		e.Comments, e.Photos = []Comment{}, []Photo{}
		if e.RecurrenceOf == nil {
			if e.Comments, e.Photos, err = eventFeedback(ctx, tx, e.ID); err != nil {
				return Calendar{}, err
			}
		}
		series := e.ID
		if e.RecurrenceOf != nil {
			series = *e.RecurrenceOf
		}
		if e.Alarms, err = alarmsOf(ctx, tx, viewer, series); err != nil {
			return Calendar{}, err
		}
		e.Audience = []Principal{}
		if e.CanShare && e.CustomAudience {
			if e.Audience, err = audienceOf(ctx, tx, objectEvent, e.ID); err != nil {
				return Calendar{}, err
			}
		}
	}
	return c, nil
}
