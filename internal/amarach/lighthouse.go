package amarach

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// LightHouse reads the Light House Cinema's Event Cinema page: screened opera,
// ballet, theatre and concerts, and one-off special screenings. Ordinary film
// runs are left out: they are not events.
type LightHouse struct{}

func NewLightHouse() *LightHouse { return &LightHouse{} }

const lightHouseURL = "https://www.lighthousecinema.ie/event-cinema"

func (s *LightHouse) Venue() Venue {
	v := dirVenue("light-house-cinema")
	v.URL = lightHouseURL
	return v
}

func (s *LightHouse) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, lightHouseURL)
	if err != nil {
		return nil, err
	}
	return s.parse(body, now)
}

func (s *LightHouse) parse(body []byte, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	// The "ALL" tab holds every film; the others repeat it by kind.
	var tab *node
	for _, t := range all(doc, ".tab") {
		if attr(t, "data-name") == "ALL" {
			tab = t
		}
	}
	if tab == nil {
		return nil, errors.New("light-house-cinema: no ALL tab (layout changed?)")
	}
	today := StartOfDay(now)
	var out []Event
	for _, f := range all(tab, ".film") {
		title := firstText(f, "h3")
		page := href(first(f, "h3"), "/film/")
		for _, d := range all(f, ".nsp-day") {
			m := spcDayRe.FindStringSubmatch(strings.ToLower(firstText(d, "strong")))
			if m == nil {
				continue
			}
			n, _ := strconv.Atoi(m[1])
			day := yearless(today, shopMonths[m[2]], n)
			for _, t := range all(d, ".time") {
				link := first(t, "a")
				h, mi, ok := ParseClock(text(link))
				if !ok {
					continue
				}
				e := Event{Venue: s.Venue(), Title: title, Category: "Event cinema", URL: page,
					Start:   day.Add(time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute),
					SoldOut: strings.Contains(strings.ToLower(text(t)), "sold out")}
				if u := strings.ReplaceAll(attr(link, "href"), " ", ""); strings.HasPrefix(u, "http") && !e.SoldOut {
					e.URL = u
				}
				if e.URL == "" {
					e.URL = lightHouseURL
				}
				if !day.Before(today) && title != "" {
					out = append(out, e)
				}
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("light-house-cinema: no screenings found (layout changed?)")
	}
	return out, nil
}
