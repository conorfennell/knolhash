package amarach

import (
	"strings"
	"testing"
)

func TestEverySourceIsInTheDirectory(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range DefaultSources() {
		v := s.Venue() // panics if missing from directory.tsv
		if seen[v.Slug] {
			t.Errorf("two sources for %s", v.Slug)
		}
		seen[v.Slug] = true
		if v.Lat == 0 || v.Lng == 0 {
			t.Errorf("%s has no coordinates", v.Slug)
		}
	}
	slugs := map[string]bool{}
	for _, d := range Directory() {
		if slugs[d.Slug] {
			t.Errorf("duplicate directory slug %s", d.Slug)
		}
		slugs[d.Slug] = true
		if d.Lat < 53.2 || d.Lat > 53.5 || d.Lng < -6.5 || d.Lng > -6.0 {
			t.Errorf("%s coordinates %v,%v are not in Dublin", d.Slug, d.Lat, d.Lng)
		}
	}
	if len(slugs) < 50 {
		t.Errorf("directory has %d venues, want the full survey", len(slugs))
	}
}

func TestVicarStreet(t *testing.T) {
	evs, err := NewVicarStreet().parse(read(t, "vicar-street.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 100 {
		t.Fatalf("got %d shows, want the whole ?limit=0 listing", len(evs))
	}
	sold, tm := 0, 0
	for _, e := range evs {
		if e.Title == "" || e.Title == "Vicar Street" || strings.HasSuffix(e.Title, " ") {
			t.Errorf("bad title %q (venue/performer name leaking in?)", e.Title)
		}
		if e.Start.Before(snapshotNow) {
			t.Errorf("past show kept: %s", e.Title)
		}
		if e.SoldOut {
			sold++
		}
		if strings.Contains(e.URL, "ticketmaster.") {
			tm++
		}
	}
	if sold == 0 || tm < len(evs)/2 {
		t.Errorf("sold out %d, ticketmaster links %d of %d", sold, tm, len(evs))
	}
	if _, err := NewVicarStreet().parse([]byte("<html></html>"), snapshotNow); err == nil {
		t.Error("an empty page must be an error")
	}
}

func TestOlympia(t *testing.T) {
	evs, err := NewOlympia().parse(read(t, "3olympia.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 20 {
		t.Fatalf("got %d shows, want ~29", len(evs))
	}
	var coronas *Event
	for i, e := range evs {
		if e.Title == "The Coronas" {
			coronas = &evs[i]
		}
		if !strings.HasPrefix(e.URL, "https://www.3olympia.ie/") {
			t.Errorf("%s: url %q", e.Title, e.URL)
		}
	}
	if coronas == nil {
		t.Fatal("The Coronas run (10-13 Dec, still on at snapshot time) missing")
	}
	if coronas.Start.Format("2006-01-02 15:04") != "2026-12-10 19:00" || coronas.Until.Format("2006-01-02") != "2026-12-13" {
		t.Errorf("Coronas = %v until %v, want 10 Dec 19:00 until 13 Dec", coronas.Start, coronas.Until)
	}
	if !coronas.SoldOut || coronas.Price != "From €44.90" {
		t.Errorf("Coronas sold out %v price %q", coronas.SoldOut, coronas.Price)
	}
}

func TestOngoingRunShownToday(t *testing.T) {
	v := Venue{Slug: "t", Name: "T"}
	run := Event{Venue: v, Title: "Panto", Start: At(snapshotNow.AddDate(0, 0, -20), 19, 0), Until: snapshotNow.AddDate(0, 0, 30)}
	gig := Event{Venue: v, Title: "Gig", Start: At(snapshotNow, 20, 0)}
	c := NewCache(nil)
	c.events["t"] = []Event{run, gig}
	got := c.Upcoming(snapshotNow)
	if len(got) != 2 {
		t.Fatalf("ongoing run dropped: %v", got)
	}
	days := GroupByDay(got, snapshotNow)
	if len(days) != 1 || days[0].Label != "Today" || days[0].Events[0].Title != "Panto" {
		t.Errorf("want the run first under Today, got %+v", days)
	}
}
