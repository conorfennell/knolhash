package amarach

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// Snapshots in testdata were taken on 2026-12-12.
var snapshotNow = time.Date(2026, 12, 12, 12, 0, 0, 0, Dublin)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestParseICalBasics(t *testing.T) {
	data := "BEGIN:VCALENDAR\r\nBEGIN:VEVENT\r\nSUMMARY:A\\, B\r\nDESCRIPTION:line one\\nline\r\n  two\r\nDTSTART;TZID=Europe/Dublin:20260704T150000\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nSUMMARY:All day\r\nDTSTART;VALUE=DATE:20261225\r\nEND:VEVENT\r\n" +
		"BEGIN:VEVENT\r\nSUMMARY:No start\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n"
	evs := parseICal(data)
	if len(evs) != 2 {
		t.Fatalf("got %d events, want 2 (one without DTSTART is dropped)", len(evs))
	}
	if evs[0].Summary != "A, B" || evs[0].Description != "line one\nline two" {
		t.Errorf("text unescape/unfold: %+v", evs[0])
	}
	if got := evs[0].Start.Format("2006-01-02 15:04 MST"); got != "2026-07-04 15:00 IST" {
		t.Errorf("TZID start = %s", got)
	}
	if !evs[1].AllDay || evs[1].Start.Format("2006-01-02") != "2026-12-25" {
		t.Errorf("all-day: %+v", evs[1])
	}
}

func TestShamrockRoversHomeGamesOnly(t *testing.T) {
	data := string(read(t, "shamrock-rovers.ics"))
	s := NewShamrockRovers()

	// Off-season at snapshot time: the last game was 30 Oct.
	if evs := s.parse(data, snapshotNow); len(evs) != 0 {
		t.Errorf("after the season: got %d events, want 0", len(evs))
	}

	evs := s.parse(data, time.Date(2026, 9, 1, 0, 0, 0, 0, Dublin))
	if len(evs) == 0 {
		t.Fatal("no home games from 1 Sep")
	}
	for _, e := range evs {
		if !strings.HasPrefix(e.Title, "Shamrock Rovers") {
			t.Errorf("away game kept: %q", e.Title)
		}
		if e.Start.Location() != Dublin {
			t.Errorf("start not in Dublin time: %v", e.Start)
		}
	}
	if evs[0].Subtitle == "" || strings.Contains(evs[0].Subtitle, "\n") {
		t.Errorf("subtitle should be the competition line, got %q", evs[0].Subtitle)
	}
}

func TestAcademyUpcomingOnly(t *testing.T) {
	evs, err := NewAcademy().parse(read(t, "academy-venuecloud.json"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 100 {
		t.Fatalf("got %d upcoming events, want a full listing", len(evs))
	}
	rooms := map[string]bool{}
	for i, e := range evs {
		if e.Start.Before(snapshotNow) {
			t.Errorf("past event kept: %s %v", e.Title, e.Start)
		}
		if i > 0 && e.Start.Before(evs[i-1].Start) {
			t.Errorf("not sorted at %d", i)
		}
		if e.Title == "" || e.URL == "" {
			t.Errorf("missing title/url: %+v", e)
		}
		rooms[e.Room] = true
	}
	if !rooms[""] || !rooms["The Academy 2"] || !rooms["The Green Room"] {
		t.Errorf("rooms = %v, want the main room, The Academy 2 and The Green Room", rooms)
	}
}

func TestAcademyLayoutChangeIsAnError(t *testing.T) {
	for _, body := range []string{`<html>redesigned</html>`, `{"error":"","totalCount":0,"events":[]}`, `{"error":"bad venue"}`} {
		if _, err := NewAcademy().parse([]byte(body), snapshotNow); err == nil {
			t.Errorf("%s: want an error so the source shows as broken", body)
		}
	}
}

func TestChristChurchDropsRoutine(t *testing.T) {
	var p tribePage
	if err := json.Unmarshal(read(t, "christchurch-page1.json"), &p); err != nil {
		t.Fatal(err)
	}
	evs := NewChristChurch().parse([]tribePage{p}, snapshotNow)
	if len(evs) == 0 {
		t.Fatal("no events kept")
	}
	titles := map[string]bool{}
	for _, e := range evs {
		titles[e.Title] = true
		if strings.Contains(e.Title, "&#") || strings.Contains(e.Title, "&amp;") {
			t.Errorf("HTML entities left in title: %q", e.Title)
		}
	}
	for _, routine := range []string{"Morning Prayer", "Peace Prayers", "Midday Eucharist", "Opening Hours for Visiting"} {
		if titles[routine] {
			t.Errorf("routine item kept: %q", routine)
		}
	}
	if !titles["Nine Lessons & Carols"] {
		t.Errorf("Nine Lessons & Carols (Worship + Music) should be kept; got %v", titles)
	}
}

func TestChristChurchFetchFollowsPages(t *testing.T) {
	page := func(title, next string) string {
		b, _ := json.Marshal(map[string]any{
			"events":        []map[string]any{{"title": title, "url": "u", "start_date": "2026-12-20 19:30:00", "categories": []map[string]string{{"name": "Concert"}}}},
			"next_rest_url": next,
		})
		return string(b)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != UserAgent {
			t.Errorf("User-Agent = %q", r.Header.Get("User-Agent"))
		}
		if r.URL.Query().Get("page") == "2" {
			w.Write([]byte(page("Second", "")))
			return
		}
		w.Write([]byte(page("First", srv.URL+"/?page=2")))
	}))
	defer srv.Close()

	c := &ChristChurch{APIURL: srv.URL, Days: 30}
	evs, err := c.Fetch(context.Background(), srv.Client(), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("got %d events across pages, want 2", len(evs))
	}
}

type fakeSource struct {
	v   Venue
	evs []Event
	err error
}

func (f *fakeSource) Venue() Venue { return f.v }
func (f *fakeSource) Fetch(context.Context, *http.Client, time.Time) ([]Event, error) {
	return f.evs, f.err
}

func TestCacheKeepsLastGoodOnFailure(t *testing.T) {
	v := Venue{Slug: "x", Name: "X"}
	src := &fakeSource{v: v, evs: []Event{{Venue: v, Title: "Gig", Start: snapshotNow.Add(48 * time.Hour)}}}
	c := NewCache([]Source{src})
	c.Refresh(context.Background())

	src.evs, src.err = nil, os.ErrDeadlineExceeded
	c.Refresh(context.Background())

	if got := c.Upcoming(snapshotNow); len(got) != 1 {
		t.Fatalf("last good events dropped after a failure: %v", got)
	}
	st := c.Status()[0]
	if st.Err == "" || st.LastOK.IsZero() || st.Events != 1 {
		t.Errorf("status = %+v, want the error recorded and the last success kept", st)
	}
}

func TestGroupByDayLabels(t *testing.T) {
	at := func(d, h int) Event { return Event{Start: time.Date(2026, 12, d, h, 0, 0, 0, Dublin)} }
	days := GroupByDay([]Event{at(12, 20), at(12, 21), at(13, 19), at(15, 19), at(30, 19)}, snapshotNow)
	var labels []string
	for _, d := range days {
		labels = append(labels, d.Label)
	}
	want := "Today|Amárach|Tuesday 15 Dec|Wed 30 Dec 2026"
	if got := strings.Join(labels, "|"); got != want {
		t.Errorf("labels = %s, want %s", got, want)
	}
	if len(days[0].Events) != 2 {
		t.Errorf("today should hold 2 events, got %d", len(days[0].Events))
	}
}
