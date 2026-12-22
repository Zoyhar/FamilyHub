// Package recur parses event times and expands RFC 5545 recurrence rules.
//
// Times are "floating" wall-clock values ("2026-03-29T18:00", or "2026-03-29" for all-day events)
// that belong to the event's time zone. Rules are expanded on those wall-clock values, held in UTC
// only as a neutral container, so a weekly 18:00 stays at 18:00 across daylight saving changes;
// converting to an instant happens last, with the event's zone.
package recur

import (
	"errors"
	"fmt"
	"strings"
	"time"
	_ "time/tzdata" // the image may have no zoneinfo; events need Europe/Brussels and friends

	"github.com/teambition/rrule-go"
)

const (
	wallLayout = "2006-01-02T15:04"
	dateLayout = "2006-01-02"

	maxRuleLength = 300
	maxRuleYears  = 200
)

var ErrInvalid = errors.New("invalid recurrence")

// ParseWall parses a wall-clock start or end: a date for all-day events, a date and minute otherwise.
func ParseWall(v string, allDay bool) (time.Time, error) {
	layout := wallLayout
	if allDay {
		layout = dateLayout
	}
	t, err := time.Parse(layout, v)
	// Go also reads "7:05", which phones don't, and which would sort wrongly.
	if err != nil || FormatWall(t, allDay) != v {
		return time.Time{}, fmt.Errorf("%w: %q is not %s", ErrInvalid, v, layout)
	}
	return t, nil
}

func FormatWall(t time.Time, allDay bool) string {
	if allDay {
		return t.Format(dateLayout)
	}
	return t.Format(wallLayout)
}

// ValidZone reports whether name is an IANA time zone.
func ValidZone(name string) bool {
	if name == "" || name == "Local" {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}

// Instant converts a wall-clock value of the given zone to an absolute time.
func Instant(wall time.Time, zone string) (time.Time, error) {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, loc), nil
}

// Rule is a parsed RRULE anchored at its first occurrence.
type Rule struct {
	r *rrule.RRule
}

// Parse checks an RRULE value ("FREQ=WEEKLY;BYDAY=TU") and anchors it at start.
// Several times a day is refused: nothing in a family calendar does, and expanding such rules can take minutes.
func Parse(value string, start time.Time) (Rule, error) {
	if value == "" || len(value) > maxRuleLength || strings.ContainsAny(value, "\r\n") ||
		strings.Contains(strings.ToUpper(value), "DTSTART") {
		return Rule{}, fmt.Errorf("%w: malformed rule", ErrInvalid)
	}
	opt, err := rrule.StrToROption(value)
	if err != nil {
		return Rule{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	switch opt.Freq {
	case rrule.YEARLY, rrule.MONTHLY, rrule.WEEKLY, rrule.DAILY:
	default:
		return Rule{}, fmt.Errorf("%w: only daily, weekly, monthly and yearly rules", ErrInvalid)
	}
	upper := strings.ToUpper(value)
	if opt.Count < 0 || opt.Interval < 0 || (opt.Count == 0 && strings.Contains(upper, "COUNT=")) ||
		(opt.Interval == 0 && strings.Contains(upper, "INTERVAL=")) {
		return Rule{}, fmt.Errorf("%w: COUNT and INTERVAL start at 1", ErrInvalid)
	}
	if len(opt.Byhour)+len(opt.Byminute)+len(opt.Bysecond)+len(opt.Bysetpos) > 0 {
		return Rule{}, fmt.Errorf("%w: a rule can't choose times of the day", ErrInvalid)
	}
	opt.Dtstart = time.Date(start.Year(), start.Month(), start.Day(), start.Hour(), start.Minute(), 0, 0, time.UTC)
	// Without an end, looking for dates that never come (February 30) goes on until the year 9999.
	if end := opt.Dtstart.AddDate(maxRuleYears, 0, 0); opt.Until.IsZero() || opt.Until.After(end) {
		opt.Until = end
	}
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return Rule{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	return Rule{r: r}, nil
}

// Occurs reports whether the rule has an occurrence starting exactly at wall.
func (r Rule) Occurs(wall time.Time) bool {
	t := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), 0, 0, time.UTC)
	return len(r.r.Between(t, t, true)) > 0
}

// After returns the first occurrence starting at or after wall, or false when there is none.
func (r Rule) After(wall time.Time) (time.Time, bool) {
	t := r.r.After(wall.UTC(), true)
	return t, !t.IsZero()
}

// Between returns the occurrence starts within [from, to], as wall-clock values.
func (r Rule) Between(from, to time.Time) []time.Time {
	return r.r.Between(from.UTC(), to.UTC(), true)
}
