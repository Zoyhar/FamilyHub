package id

import (
	"regexp"
	"testing"
	"time"
)

var uuidV7 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func TestFormat(t *testing.T) {
	for range 100 {
		if v := New(); !uuidV7.MatchString(v) {
			t.Fatalf("not a UUIDv7: %s", v)
		}
	}
}

func TestTimeOrdered(t *testing.T) {
	base := time.UnixMilli(1_700_000_000_000)
	a, b := newAt(base), newAt(base.Add(time.Millisecond))
	if a >= b {
		t.Fatalf("expected %s < %s", a, b)
	}
}
