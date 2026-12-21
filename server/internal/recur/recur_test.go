package recur

import (
	"errors"
	"testing"
	"time"
)

func wall(t *testing.T, v string) time.Time {
	t.Helper()
	w, err := ParseWall(v, len(v) == 10)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// The M3 exit criterion: a weekly event keeps its local time across both DST changes in Brussels.
func TestWeeklyAcrossDaylightSaving(t *testing.T) {
	start := wall(t, "2027-03-16T18:30") // a Tuesday, winter time
	rule, err := Parse("FREQ=WEEKLY;BYDAY=TU", start)
	if err != nil {
		t.Fatal(err)
	}
	occ := rule.Between(start, wall(t, "2027-11-09T23:59"))
	if len(occ) != 35 {
		t.Fatalf("got %d occurrences", len(occ))
	}
	offsets := map[int]bool{}
	for _, o := range occ {
		if got := FormatWall(o, false)[11:]; got != "18:30" {
			t.Fatalf("%v drifted to %s", o, got)
		}
		at, err := Instant(o, "Europe/Brussels")
		if err != nil {
			t.Fatal(err)
		}
		if at.Hour() != 18 || at.Minute() != 30 {
			t.Fatalf("instant %v is not 18:30 local", at)
		}
		_, off := at.Zone()
		offsets[off] = true
	}
	if !offsets[3600] || !offsets[7200] {
		t.Fatalf("expected both winter and summer offsets, got %v", offsets)
	}
}

func TestParseRefusesWhatTheCalendarDoesntDo(t *testing.T) {
	start := wall(t, "2027-01-01T10:00")
	for _, bad := range []string{
		"", "FREQ=HOURLY", "FREQ=MINUTELY;INTERVAL=5", "NOPE", "FREQ=WEEKLY\nX-INJECT:1",
		"DTSTART:20270101T100000Z\nRRULE:FREQ=DAILY",
	} {
		if _, err := Parse(bad, start); !errors.Is(err, ErrInvalid) {
			t.Errorf("Parse(%q) = %v", bad, err)
		}
	}
	for _, good := range []string{
		"FREQ=DAILY;COUNT=5", "FREQ=WEEKLY;INTERVAL=2;BYDAY=MO,WE", "FREQ=MONTHLY;BYDAY=2TU",
		"FREQ=MONTHLY;BYMONTHDAY=-1", "FREQ=YEARLY;UNTIL=20300101T000000Z",
	} {
		if _, err := Parse(good, start); err != nil {
			t.Errorf("Parse(%q): %v", good, err)
		}
	}
}

func TestOccurs(t *testing.T) {
	rule, err := Parse("FREQ=MONTHLY;BYDAY=2TU;COUNT=3", wall(t, "2027-01-12T09:00"))
	if err != nil {
		t.Fatal(err)
	}
	tests := map[string]bool{
		"2027-01-12T09:00": true,
		"2027-02-09T09:00": true,
		"2027-03-09T09:00": true,
		"2027-04-13T09:00": false, // past COUNT
		"2027-02-09T10:00": false,
		"2027-02-16T09:00": false,
	}
	for v, want := range tests {
		if got := rule.Occurs(wall(t, v)); got != want {
			t.Errorf("Occurs(%s) = %v", v, got)
		}
	}

	allDay, err := Parse("FREQ=YEARLY", wall(t, "2020-02-29"))
	if err != nil {
		t.Fatal(err)
	}
	if !allDay.Occurs(wall(t, "2024-02-29")) || allDay.Occurs(wall(t, "2023-02-28")) {
		t.Error("yearly on 29 February only lands on leap years")
	}
}

func TestParseWallAndZones(t *testing.T) {
	if _, err := ParseWall("2027-01-01T10:00", true); err == nil {
		t.Error("an all-day value must be a date")
	}
	if _, err := ParseWall("2027-13-01", true); err == nil {
		t.Error("month 13")
	}
	if !ValidZone("Europe/Brussels") || ValidZone("Mars/Olympus") || ValidZone("") || ValidZone("Local") {
		t.Error("ValidZone")
	}
}
