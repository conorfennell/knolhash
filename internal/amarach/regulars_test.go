package amarach

import (
	"strings"
	"testing"
	"time"
)

func TestIslamicFoundation(t *testing.T) {
	post, err := ifiLatestPost(read(t, "ifi-news.html"))
	if err != nil || post != "https://islamicfoundation.ie/news/friday-prayers-winter-2026/" {
		t.Fatalf("latest post = %q, %v", post, err)
	}
	s := NewIslamicFoundation()
	evs, err := s.build(read(t, "ifi-friday-prayers.html"), post, snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	// Two khutbas each Friday, two Fridays in the next 14 days.
	if len(evs) != 4 {
		t.Fatalf("got %d events, want 4: %+v", len(evs), evs)
	}
	for _, e := range evs {
		if e.Start.Weekday() != time.Friday || !e.Regular || (e.Start.Format("15:04") != "12:15" && e.Start.Format("15:04") != "13:15") {
			t.Errorf("bad occurrence %s %s regular=%v", e.Start, e.Subtitle, e.Regular)
		}
	}
	tt, ok := s.Timetable()
	if !ok || tt.Lines[0].Times != "Khutba 12:15 and 13:15" || !strings.Contains(tt.Since, "20 November 2026") {
		t.Errorf("timetable = %+v", tt)
	}
}

func TestStAgnes(t *testing.T) {
	s := NewStAgnes()
	evs, err := s.build(read(t, "st-agnes.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	// 14 days: 10 weekday + 4 Saturday + 6 Sunday masses.
	if len(evs) != 20 {
		t.Errorf("got %d masses in 14 days, want 20", len(evs))
	}
	var vigil bool
	for _, e := range evs {
		if e.Subtitle == "Vigil" && e.Start.Weekday() == time.Saturday && e.Start.Format("15:04") == "17:30" {
			vigil = true
		}
	}
	if !vigil {
		t.Error("no Saturday 17:30 Vigil")
	}
	tt, _ := s.Timetable()
	if len(tt.Notes) != 0 {
		t.Errorf("the 8 December notice is past on 12 December, got %q", tt.Notes)
	}
	early := time.Date(2026, 12, 5, 12, 0, 0, 0, Dublin)
	if _, err := s.build(read(t, "st-agnes.html"), early); err != nil {
		t.Fatal(err)
	}
	if tt, _ := s.Timetable(); len(tt.Notes) == 0 || !strings.Contains(tt.Notes[0], "Immaculate Conception") {
		t.Errorf("on 5 December the notice is current, got %q", tt.Notes)
	}

	// If the parish changes the standard paragraph, the source must say so.
	changed := strings.Replace(string(read(t, "st-agnes.html")), "12.30pm", "1.00pm", 1)
	if _, err := NewStAgnes().build([]byte(changed), snapshotNow); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Errorf("changed page: err = %v", err)
	}
}

func TestTransportClub(t *testing.T) {
	s := NewTransportClub()
	if _, err := s.build(read(t, "transport-club.html"), snapshotNow); err != nil {
		t.Fatal(err)
	}
	tt, _ := s.Timetable()
	got := map[string]string{}
	for _, l := range tt.Lines {
		got[l.Days] = l.Times
	}
	want := map[string]string{"Monday": "16:00 – 23:30", "Tues to Thurs": "19:00 – 23:30", "Friday": "18:00 – 00:30",
		"Saturday": "17:00 – 00:30", "Sunday": "13:00 – 23:00"}
	for d, w := range want {
		if got[d] != w {
			t.Errorf("%s = %q, want %q (all: %v)", d, got[d], w, got)
		}
	}
	if len(tt.Notes) == 0 || tt.Notes[0] != "Christmas Fair: coming soon" {
		t.Errorf("notes = %q", tt.Notes)
	}
}

func TestRegularEventsAreNeverNew(t *testing.T) {
	st := openTestStore(t)
	v := Venue{Slug: "st-agnes-crumlin"}
	gig := Event{Venue: v, Title: "Gig", Start: snapshotNow.AddDate(0, 0, 3)}
	if err := st.Record(v.Slug, []Event{gig}, snapshotNow.AddDate(0, 0, -2)); err != nil {
		t.Fatal(err)
	}
	mass := Event{Venue: v, Title: "Mass", Start: snapshotNow.AddDate(0, 0, 5), Regular: true}
	if err := st.Record(v.Slug, []Event{gig, mass}, snapshotNow); err != nil {
		t.Fatal(err)
	}
	added, err := st.Added(snapshotNow.AddDate(0, 0, -1), snapshotNow.Add(time.Minute), StartOfDay(snapshotNow))
	if err != nil {
		t.Fatal(err)
	}
	if len(added) != 0 {
		t.Errorf("a mass coming into range counted as new: %+v", added)
	}
}
