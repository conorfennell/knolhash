package amarach

import (
	"context"
	"errors"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"time"
)

// Fibbers reads Fibber Magee's events page, which shows five days from a
// chosen date (its own search form: event_date + event_date_hidden). We step
// through Days days. Each day: .day/.month, then rows with an h4 (stage and
// .time-event), an h3.title and an optional "more" link. The nightly "Late
// Session" (free, every night) is left out as a regular.
type Fibbers struct{ Days int }

func NewFibbers() *Fibbers { return &Fibbers{Days: 30} }

func (s *Fibbers) Venue() Venue {
	v := dirVenue("fibber-magees")
	v.URL = "https://fibbermagees.ie/events"
	return v
}

func (s *Fibbers) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	day := StartOfDay(now)
	seen := map[string]bool{}
	var out []Event
	for off := 0; off < s.Days; off += 5 {
		d := day.AddDate(0, 0, off)
		q := neturl.Values{
			"event_date": {d.Format("02/01/2006")}, "event_date_hidden": {d.Format("2006-01-02") + " 00:00:00"},
			"event_date_datasource": {"computed"}, "search": {"events"}, "task": {"search"}, "boxchecked": {"0"},
		}
		body, err := get(ctx, client, "https://fibbermagees.ie/events?"+q.Encode())
		if err != nil {
			if off == 0 {
				return nil, err
			}
			break
		}
		evs, err := s.parse(body, now)
		if err != nil && off == 0 {
			return nil, err
		}
		for _, e := range evs {
			if k := e.Start.String() + e.Title; !seen[k] {
				seen[k] = true
				out = append(out, e)
			}
		}
	}
	return out, nil
}

func (s *Fibbers) parse(body []byte, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	items := all(doc, ".event-item")
	if len(items) == 0 {
		return nil, errors.New("fibber-magees: no .event-item days (layout changed?)")
	}
	today := StartOfDay(now)
	var out []Event
	for _, it := range items {
		dn, err := strconv.Atoi(firstText(it, ".day"))
		mon, ok := shopMonths[strings.ToLower(firstText(it, ".month"))]
		if err != nil || !ok {
			continue
		}
		day := yearless(today, mon, dn)
		if day.Before(today) {
			continue
		}
		for _, h3 := range all(it, "h3.title") {
			title := text(h3)
			if title == "" || strings.HasPrefix(strings.ToLower(title), "the late session") {
				continue
			}
			e := Event{Venue: s.Venue(), Title: title, Start: day, AllDay: true, URL: s.Venue().URL}
			if col := ancestor(h3, "div"); col != nil {
				if h4 := first(col, "h4"); h4 != nil {
					clock := firstText(h4, ".time-event")
					if h, m, ok := ParseClock(strings.ReplaceAll(clock, ".", ":")); ok {
						e.Start, e.AllDay = day.Add(time.Duration(h)*time.Hour+time.Duration(m)*time.Minute), false
					}
					e.Room = strings.TrimSpace(strings.TrimSuffix(text(h4), clock))
				}
				if a := first(col, "a.event-link"); a != nil && attr(a, "href") != "" {
					e.URL = attr(a, "href")
				}
			}
			out = append(out, e)
		}
	}
	return out, nil
}
