package amarach

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// MoLI reads the Museum of Literature Ireland's events page (Statamic). Each
// event is a link holding a date line ("20 November – 31 January 2027",
// "Monday, 7 December 2026 | 7pm") and an h3 title. The page also lists past
// events, which are dropped.
type MoLI struct{}

func NewMoLI() *MoLI { return &MoLI{} }

const moliURL = "https://moli.ie/events"

func (s *MoLI) Venue() Venue {
	v := dirVenue("moli")
	v.URL = moliURL
	return v
}

func (s *MoLI) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, moliURL)
	if err != nil {
		return nil, err
	}
	return s.parse(body, now)
}

func (s *MoLI) parse(body []byte, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	today := StartOfDay(now)
	seen := map[string]bool{}
	var out []Event
	cards := 0
	for _, h := range all(doc, "h3") {
		a := ancestor(h, "a")
		if a == nil || !strings.Contains(attr(a, "href"), "/events/") {
			continue
		}
		cards++
		// The date line is the h3's previous element sibling.
		var dateText string
		for p := h.PrevSibling; p != nil; p = p.PrevSibling {
			if p.Type == html.ElementNode {
				dateText = text(p)
				break
			}
		}
		datePart, timePart, _ := strings.Cut(dateText, "|")
		start, until, ok := ParseDateRange(datePart, now)
		if !ok {
			continue
		}
		last := start
		if !until.IsZero() {
			last = until
		}
		if last.Before(today) {
			continue
		}
		e := Event{Venue: s.Venue(), Title: text(h), Start: start, Until: until, AllDay: true, URL: attr(a, "href")}
		if hh, mm, ok := ParseClock(timePart); ok && until.IsZero() {
			e.Start, e.AllDay = start.Add(time.Duration(hh)*time.Hour+time.Duration(mm)*time.Minute), false
		}
		if strings.HasPrefix(e.URL, "/") {
			e.URL = "https://moli.ie" + e.URL
		}
		if id := EventID(e); !seen[id] && e.Title != "" {
			seen[id] = true
			out = append(out, e)
		}
	}
	if cards == 0 {
		return nil, errors.New("moli: no event cards (layout changed?)")
	}
	return out, nil
}
