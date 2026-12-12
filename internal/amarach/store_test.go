package amarach

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := OpenStore(filepath.Join(t.TempDir(), "amarach.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestStoreBaselineThenNew(t *testing.T) {
	st := openTestStore(t)
	v := Venue{Slug: "v", Name: "V"}
	gig := func(title string, day int) Event {
		return Event{Venue: v, Title: title, Start: time.Date(2026, 12, day, 20, 0, 0, 0, Dublin)}
	}
	day1 := time.Date(2026, 12, 10, 9, 0, 0, 0, Dublin)
	day2 := day1.AddDate(0, 0, 1)
	day3 := day1.AddDate(0, 0, 2)

	// First fetch is the baseline: nothing is new.
	if err := st.Record("v", []Event{gig("Old A", 20), gig("Old B", 21)}, day1); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Added(day1.Add(-time.Hour), day3, day1); len(got) != 0 {
		t.Fatalf("baseline events reported as new: %v", got)
	}

	// Next day one new gig appears; the old ones are seen again.
	if err := st.Record("v", []Event{gig("Old A", 20), gig("Old B", 21), gig("Fresh", 22)}, day2); err != nil {
		t.Fatal(err)
	}
	got, err := st.Added(StartOfDay(day2), StartOfDay(day3), day2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Fresh" || !got[0].FirstSeen.Equal(day2) {
		t.Fatalf("added on day 2 = %+v, want just Fresh first seen %v", got, day2)
	}

	// Seeing it again on day 3 doesn't make it new again.
	st.Record("v", []Event{gig("Fresh", 22)}, day3)
	if got, _ := st.Added(StartOfDay(day3), day3.Add(time.Hour), day3); len(got) != 0 {
		t.Fatalf("re-sighted event reported as new on day 3: %v", got)
	}

	// Events that have already started drop out of "new".
	if got, _ := st.Added(StartOfDay(day2), day3, time.Date(2026, 12, 23, 0, 0, 0, 0, Dublin)); len(got) != 0 {
		t.Fatalf("past event still listed: %v", got)
	}

	// Latest is the most recent fetch only.
	latest, err := st.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if len(latest["v"]) != 1 || latest["v"][0].Title != "Fresh" {
		t.Fatalf("latest = %+v, want the day-3 fetch", latest["v"])
	}
}

func TestStoreNewVenueIsItsOwnBaseline(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, Dublin)
	a, b := Venue{Slug: "a"}, Venue{Slug: "b"}
	st.Record("a", []Event{{Venue: a, Title: "A1", Start: now.AddDate(0, 0, 5)}}, now)
	// Venue b is added to Amárach a week later: its calendar is not "new".
	later := now.AddDate(0, 0, 7)
	st.Record("b", []Event{{Venue: b, Title: "B1", Start: later.AddDate(0, 0, 5)}}, later)
	if got, _ := st.Added(now, later.Add(time.Hour), now); len(got) != 0 {
		t.Fatalf("new venue's existing calendar reported as new: %v", got)
	}
}

func TestCacheWarmStartAndFirstSeen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "amarach.db")
	st, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	v := Venue{Slug: "x", Name: "X"}
	src := &fakeSource{v: v, evs: []Event{{Venue: v, Title: "Gig", Start: time.Now().Add(72 * time.Hour)}}}
	c := NewCache([]Source{src}).WithStore(st)
	c.Refresh(context.Background()) // baseline
	src.evs = append(src.evs, Event{Venue: v, Title: "Added", Start: time.Now().Add(96 * time.Hour)})
	c.Refresh(context.Background())

	var added Event
	for _, e := range c.Upcoming(time.Now()) {
		if e.Title == "Added" {
			added = e
		}
	}
	if added.FirstSeen.IsZero() {
		t.Error("event added after the baseline should carry its first-seen time")
	}
	st.Close()

	// A restart (new cache on the same file) shows events before any fetch.
	st2, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	c2 := NewCache([]Source{src}).WithStore(st2)
	if got := c2.Upcoming(time.Now()); len(got) != 2 {
		t.Fatalf("warm start: got %d events, want 2", len(got))
	}
}

// A venue whose source has been taken out doesn't come back on a restart.
func TestCacheWarmStartSkipsRemovedSources(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "amarach.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	keep, gone := Venue{Slug: "keep", Name: "Keep"}, Venue{Slug: "gone", Name: "Gone"}
	at := time.Now().Add(72 * time.Hour)
	if err := st.Record("keep", []Event{{Venue: keep, Title: "Gig", Start: at}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := st.Record("gone", []Event{{Venue: gone, Title: "Mass", Start: at}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	c := NewCache([]Source{&fakeSource{v: keep}}).WithStore(st)
	got := c.Upcoming(time.Now())
	if len(got) != 1 || got[0].Venue.Slug != "keep" {
		t.Fatalf("warm start loaded %v, want only the live source's event", got)
	}
}

func TestStoreAddedCounts(t *testing.T) {
	st := openTestStore(t)
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, Dublin)
	v := Venue{Slug: "v"}
	ev := func(title string) Event { return Event{Venue: v, Title: title, Start: now.AddDate(0, 0, 3)} }
	st.Record("v", []Event{ev("base")}, now.AddDate(0, 0, -10))
	st.Record("v", []Event{ev("base"), ev("week")}, now.AddDate(0, 0, -3))
	st.Record("v", []Event{ev("base"), ev("week"), ev("day")}, now.Add(-5*time.Hour))
	st.Record("v", []Event{ev("base"), ev("week"), ev("day"), ev("hour")}, now.Add(-10*time.Minute))
	got, err := st.AddedCounts(now)
	if err != nil {
		t.Fatal(err)
	}
	if want := (AddedCounts{Hour: 1, Day: 2, Week: 3}); got["v"] != want {
		t.Errorf("counts = %+v, want %+v", got["v"], want)
	}
}
