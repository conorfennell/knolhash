package amarach

import (
	"context"
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// ChristChurch reads Christ Church Cathedral's events from its WordPress
// "The Events Calendar" REST API. The calendar lists every daily service and
// the visiting hours, so routine items (Worship or Visit only) are dropped and
// concerts and special sung services are kept.
type ChristChurch struct {
	APIURL string
	Days   int // how far ahead to look
}

func NewChristChurch() *ChristChurch {
	return &ChristChurch{APIURL: "https://christchurchcathedral.ie/wp-json/tribe/events/v1/events", Days: 90}
}

func (c *ChristChurch) Venue() Venue {
	return Venue{Slug: "christ-church-cathedral", Name: "Christ Church Cathedral", District: "D08", Kind: "church",
		URL: "https://christchurchcathedral.ie/whats-on/"}
}

type tribePage struct {
	Events []struct {
		Title      string `json:"title"`
		URL        string `json:"url"`
		StartDate  string `json:"start_date"` // site-local (Dublin) time: "2026-12-11 19:30:00"
		AllDay     bool   `json:"all_day"`
		Cost       string `json:"cost"`
		Categories []struct {
			Name string `json:"name"`
		} `json:"categories"`
	} `json:"events"`
	NextRestURL string `json:"next_rest_url"`
}

func (c *ChristChurch) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	q := url.Values{
		"per_page":   {"50"},
		"start_date": {now.In(Dublin).Format("2006-01-02")},
		"end_date":   {now.In(Dublin).AddDate(0, 0, c.Days).Format("2006-01-02")},
	}
	next := c.APIURL + "?" + q.Encode()
	var pages []tribePage
	for i := 0; next != "" && i < 10; i++ { // 10 pages × 50 is far more than 90 days holds
		body, err := get(ctx, client, next)
		if err != nil {
			return nil, err
		}
		var p tribePage
		if err := json.Unmarshal(body, &p); err != nil {
			return nil, err
		}
		pages = append(pages, p)
		next = p.NextRestURL
	}
	return c.parse(pages, now), nil
}

// routine reports whether an event is part of the everyday round: its
// categories are only Worship and/or Visit (prayers, Eucharists, opening hours).
func routine(categories []string) bool {
	if len(categories) == 0 {
		return false
	}
	for _, c := range categories {
		if c != "Worship" && c != "Visit" {
			return false
		}
	}
	return true
}

func (c *ChristChurch) parse(pages []tribePage, now time.Time) []Event {
	var out []Event
	for _, p := range pages {
		for _, e := range p.Events {
			var cats []string
			for _, c := range e.Categories {
				cats = append(cats, html.UnescapeString(c.Name))
			}
			if routine(cats) {
				continue
			}
			start, err := time.ParseInLocation("2006-01-02 15:04:05", e.StartDate, Dublin)
			if err != nil {
				continue
			}
			if start.Before(now) && !(e.AllDay && sameDay(start, now)) {
				continue
			}
			out = append(out, Event{
				Venue:    c.Venue(),
				Title:    html.UnescapeString(e.Title),
				Start:    start,
				AllDay:   e.AllDay,
				Category: strings.Join(cats, " · "),
				Price:    html.UnescapeString(e.Cost),
				URL:      e.URL,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

func sameDay(a, b time.Time) bool {
	a, b = a.In(Dublin), b.In(Dublin)
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}
