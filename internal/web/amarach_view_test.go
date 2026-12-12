package web

import (
	"strings"
	"testing"
	"time"

	"github.com/conorfennell/knolhash/internal/amarach"
)

func TestNiceTitle(t *testing.T) {
	for in, want := range map[string]string{
		"LIAM LYNCH":                 "Liam Lynch",
		"MRS. DOUBTFIRE":             "Mrs. Doubtfire",
		"THE SOUND OF MUSIC":         "The Sound of Music",
		"AC/DC TRIBUTE":              "AC/DC Tribute",
		"DJ SET WITH MCD":            "DJ Set with MCD",
		"SINÉAD O'BRIEN":             "Sinéad O'Brien",
		"MCD present ESMERALDA ROAD": "MCD present ESMERALDA ROAD", // mixed case: leave it
		"The Coronas":                "The Coronas",
		"FROM €34.65":                "From €34.65",
		"2026":                       "2026",
	} {
		if got := niceTitle(in); got != want {
			t.Errorf("niceTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildDaysMergesPerformances(t *testing.T) {
	now := time.Date(2026, 12, 12, 13, 0, 0, 0, amarach.Dublin)
	v := amarach.Venue{Slug: "smock", Name: "Smock"}
	at := func(h, m int) time.Time { return amarach.At(amarach.StartOfDay(now), h, m) }
	evs := []amarach.Event{
		{Venue: v, Title: "The Seagull", Start: at(14, 30)},
		{Venue: v, Title: "Gig", Start: at(19, 0)},
		{Venue: v, Title: "The Seagull", Start: at(19, 30), SoldOut: true},
		{Venue: v, Title: "Matinee", Start: at(11, 0)},
	}
	days := buildDays(evs, now, true)
	if len(days) != 1 || len(days[0].Rows) != 3 || days[0].Count != 4 {
		t.Fatalf("want 3 rows from 4 performances, got %+v", days)
	}
	var seagull *amarachRow
	for i, r := range days[0].Rows {
		if r.Title == "The Seagull" {
			seagull = &days[0].Rows[i]
		}
		if r.Title == "Matinee" && !r.Past {
			t.Error("11:00 should be marked as started at 13:00")
		}
	}
	if seagull == nil || len(seagull.More) != 1 || !seagull.More[0].SoldOut || seagull.AllSoldOut {
		t.Errorf("Seagull row = %+v", seagull)
	}
}

func TestEventICS(t *testing.T) {
	e := amarach.Event{Venue: amarach.Venue{Slug: "v", Name: "Vicar Street"}, Title: "LIAM LYNCH, LIVE",
		Start: time.Date(2026, 12, 12, 20, 0, 0, 0, amarach.Dublin), URL: "https://example.com/t"}
	ics := eventICS(e, e.Start)
	for _, want := range []string{"BEGIN:VEVENT", "DTSTART:20261212T200000Z", "SUMMARY:Liam Lynch\\, Live", "LOCATION:Vicar Street\\, Dublin", "\r\n"} {
		if !strings.Contains(ics, want) {
			t.Errorf("ics missing %q:\n%s", want, ics)
		}
	}
	s := newAmarachServer(t)
	if code, ctype, _ := get(t, s, "/amarach/event.ics?id=nope"); code != 404 || strings.HasPrefix(ctype, "text/calendar") {
		t.Errorf("unknown id: %d %s", code, ctype)
	}
}

func TestAmarachRendersRunsAndRepeats(t *testing.T) {
	s := newAmarachServer(t)
	now := time.Now().In(amarach.Dublin)
	v := amarach.Venue{Slug: "hall", Name: "The Hall", District: "D02", Kind: "stage"}
	today := amarach.StartOfDay(now)
	evs := []amarach.Event{
		{Venue: v, Title: "LONG PANTO", Start: today.AddDate(0, 0, -5), Until: today.AddDate(0, 0, 9), AllDay: true},
		{Venue: v, Title: "Two Shows", Start: amarach.At(today.AddDate(0, 0, 1), 14, 0)},
		{Venue: v, Title: "Two Shows", Start: amarach.At(today.AddDate(0, 0, 1), 20, 0), SoldOut: true},
		{Venue: v, Title: "Later", Start: amarach.At(today.AddDate(0, 0, 4), 20, 0)},
	}
	s.amarach.Seed("hall", evs)
	code, _, body := get(t, s, "/amarach")
	if code != 200 {
		t.Fatalf("render: %d %s", code, body)
	}
	for _, want := range []string{"Long Panto", "Running now", `class="more-times">Also <span class="gone">20:00`, "event.ics?id=", `class="strip"`} {
		if !strings.Contains(body, want) {
			t.Errorf("page missing %q", want)
		}
	}
	if strings.Count(body, ">Two Shows<") != 1 {
		t.Error("two performances on one day should be one row")
	}
	_, ctype, ics := get(t, s, "/amarach/event.ics?id="+amarach.EventID(evs[1]))
	if !strings.HasPrefix(ctype, "text/calendar") || !strings.Contains(ics, "SUMMARY:Two Shows") {
		t.Errorf("calendar: %s\n%s", ctype, ics)
	}
}

func TestAmarachRegulars(t *testing.T) {
	s := newAmarachServer(t)
	now := time.Now().In(amarach.Dublin)
	church := amarach.Venue{Slug: "st-agnes-crumlin", Name: "St Agnes' Parish Crumlin", District: "D12", Kind: "church"}
	tomorrow := amarach.StartOfDay(now).AddDate(0, 0, 1)
	s.amarach.Seed("st-agnes-crumlin", []amarach.Event{
		{Venue: church, Title: "Mass", Start: amarach.At(tomorrow, 9, 0), Regular: true},
		{Venue: church, Title: "Mass", Start: amarach.At(tomorrow, 11, 0), Regular: true},
	})
	_, _, body := get(t, s, "/amarach?when=all")
	if !strings.Contains(body, `<div class="regs">`) || !strings.Contains(body, "<b>Mass</b> 09:00, 11:00 · St Agnes") {
		t.Error("want tomorrow's masses in one Regulars line")
	}
	if strings.Contains(body, `class="title">Mass<`) {
		t.Error("a regular mass should not be an event row")
	}
	if !strings.Contains(body, "<b>2</b> events at <b>1</b> venue") {
		t.Error("regular times should not count as events")
	}
	if code, _, body := get(t, s, "/amarach/regulars"); code != 200 || !strings.Contains(body, "Regulars") {
		t.Errorf("/amarach/regulars: %d", code)
	}
}

func TestTidyTitle(t *testing.T) {
	for in, want := range map[string]string{
		"Because I’m Worth It  A new One Woman Show  from Barbara Scully": "Because I’m Worth It A new One Woman Show from Barbara Scully",
		"'When Ireland Rocked'":                    "When Ireland Rocked",
		"'JULIE by Charlotte McCurry":              "JULIE by Charlotte McCurry",
		`"The Secret Elephant"`:                    "The Secret Elephant",
		`"Souvenirs" performed by Claire et Antho`: `"Souvenirs" performed by Claire et Antho`,
		"¡Bien! - David Puerto":                    "¡Bien! - David Puerto",
		"Tipple with Art -  January 2027":          "Tipple with Art - January 2027",
		"'Twas the Night Before Christmas":         "'Twas the Night Before Christmas",
	} {
		if got := tidyTitle(in); got != want {
			t.Errorf("tidyTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
