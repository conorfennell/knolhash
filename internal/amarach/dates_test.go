package amarach

import (
	"testing"
	"time"
)

func TestParseDateRange(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, Dublin)
	cases := []struct{ in, start, end string }{
		{"14 December 2026", "2026-12-14", ""},
		{"Mon 14th Dec 2026", "2026-12-14", ""},
		{"02 December - 03 January 2027", "2026-12-02", "2027-01-03"},
		{"08 - 09 January 2027", "2027-01-08", "2027-01-09"},
		{"22nd Nov. - 17th Jan.", "2026-11-22", "2027-01-17"},
		{"29th Jan. - 13th Mar.", "2027-01-29", "2027-03-13"},
		{"Thu 10th Dec 2026 - Sun 13th Dec 2026", "2026-12-10", "2026-12-13"},
		{"December 12th", "2026-12-12", ""},
		{"January 3rd", "2027-01-03", ""}, // no year: next occurrence
		{"Sat 6th Feb 2027", "2027-02-06", ""},
		{"15 – 17 January 2027", "2027-01-15", "2027-01-17"},
	}
	for _, c := range cases {
		s, e, ok := ParseDateRange(c.in, now)
		if !ok {
			t.Errorf("%q: not parsed", c.in)
			continue
		}
		gotEnd := ""
		if !e.IsZero() {
			gotEnd = e.Format("2006-01-02")
		}
		if s.Format("2006-01-02") != c.start || gotEnd != c.end {
			t.Errorf("%q = %s..%s, want %s..%s", c.in, s.Format("2006-01-02"), gotEnd, c.start, c.end)
		}
	}
	for _, bad := range []string{"", "Coming soon", "Tickets", "2027"} {
		if _, _, ok := ParseDateRange(bad, now); ok {
			t.Errorf("%q should not parse", bad)
		}
	}
}

func TestParseClock(t *testing.T) {
	cases := map[string][2]int{"Doors 7:00PM": {19, 0}, "7.30pm": {19, 30}, "19:45": {19, 45}, "12pm": {12, 0}, "8pm start": {20, 0}}
	for in, want := range cases {
		h, m, ok := ParseClock(in)
		if !ok || h != want[0] || m != want[1] {
			t.Errorf("%q = %d:%02d %v, want %d:%02d", in, h, m, ok, want[0], want[1])
		}
	}
	if _, _, ok := ParseClock("Tickets from €29.80"); ok {
		t.Error("a price is not a time")
	}
}
