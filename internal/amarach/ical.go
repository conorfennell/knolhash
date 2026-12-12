package amarach

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"
)

// icalEvent is the subset of a VEVENT we use.
type icalEvent struct {
	Summary, Location, Description, URL string
	Start                               time.Time
	AllDay                              bool
}

// parseICal reads the VEVENTs of an iCalendar (RFC 5545) document. It handles
// folded lines, escaped text, UTC times, TZID times and all-day dates, which
// covers the feeds we read; recurrence rules are not expanded.
func parseICal(data string) []icalEvent {
	data = strings.ReplaceAll(data, "\r\n", "\n")
	data = strings.ReplaceAll(data, "\n ", "")  // unfold
	data = strings.ReplaceAll(data, "\n\t", "") // unfold (tab form)

	var out []icalEvent
	var cur *icalEvent
	for _, line := range strings.Split(data, "\n") {
		switch {
		case line == "BEGIN:VEVENT":
			cur = &icalEvent{}
			continue
		case line == "END:VEVENT":
			if cur != nil && !cur.Start.IsZero() {
				out = append(out, *cur)
			}
			cur = nil
			continue
		}
		if cur == nil {
			continue
		}
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		prop, params, _ := strings.Cut(name, ";")
		switch prop {
		case "SUMMARY":
			cur.Summary = icalText(value)
		case "LOCATION":
			cur.Location = icalText(value)
		case "DESCRIPTION":
			cur.Description = icalText(value)
		case "URL":
			cur.URL = value
		case "DTSTART":
			cur.Start, cur.AllDay = icalTime(value, params)
		}
	}
	return out
}

func icalText(s string) string {
	r := strings.NewReplacer(`\n`, "\n", `\N`, "\n", `\,`, ",", `\;`, ";", `\\`, `\`)
	return strings.TrimSpace(r.Replace(s))
}

// icalTime parses a DTSTART value given its parameters ("TZID=Europe/Dublin",
// "VALUE=DATE"). The zero time means it could not be parsed.
func icalTime(value, params string) (time.Time, bool) {
	loc := Dublin
	for _, p := range strings.Split(params, ";") {
		if tz, ok := strings.CutPrefix(p, "TZID="); ok {
			if l, err := time.LoadLocation(strings.Trim(tz, `"`)); err == nil {
				loc = l
			}
		}
	}
	if len(value) == 8 { // VALUE=DATE
		t, err := time.ParseInLocation("20060102", value, Dublin)
		if err != nil {
			return time.Time{}, false
		}
		return t, true
	}
	if strings.HasSuffix(value, "Z") {
		t, err := time.Parse("20060102T150405Z", value)
		if err != nil {
			return time.Time{}, false
		}
		return t.In(Dublin), false
	}
	t, err := time.ParseInLocation("20060102T150405", value, loc)
	if err != nil {
		return time.Time{}, false
	}
	return t.In(Dublin), false
}

// ShamrockRovers reads the club's first-team fixtures calendar and keeps the
// home games at Tallaght Stadium.
type ShamrockRovers struct{ FeedURL string }

func NewShamrockRovers() *ShamrockRovers {
	return &ShamrockRovers{FeedURL: "https://www.shamrockrovers.ie/calendar/first-team.ics"}
}

func (s *ShamrockRovers) Venue() Venue {
	return Venue{Slug: "tallaght-stadium", Name: "Tallaght Stadium", District: "D24", Kind: "stadium",
		URL: "https://www.shamrockrovers.ie/first-team-tickets/"}
}

func (s *ShamrockRovers) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, s.FeedURL)
	if err != nil {
		return nil, err
	}
	return s.parse(string(body), now), nil
}

func (s *ShamrockRovers) parse(data string, now time.Time) []Event {
	var out []Event
	for _, e := range parseICal(data) {
		if e.Start.Before(now) || !strings.Contains(e.Location, "Tallaght Stadium") {
			continue
		}
		// DESCRIPTION's first line is the competition: "SSE Airtricity Premier Division - Round 3".
		comp, _, _ := strings.Cut(e.Description, "\n")
		out = append(out, Event{
			Venue:    s.Venue(),
			Title:    e.Summary,
			Subtitle: comp,
			Start:    e.Start,
			AllDay:   e.AllDay,
			Category: "Football",
			URL:      s.Venue().URL,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}
