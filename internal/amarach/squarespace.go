package amarach

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Squarespace reads a Squarespace events collection through its JSON view
// (?format=json), which lists every upcoming event with exact start times.
// Works for any venue whose site is Squarespace.
type Squarespace struct {
	Slug          string
	CollectionURL string // e.g. https://buttonfactory.ie/shows
	Category      string
}

func NewButtonFactory() *Squarespace {
	return &Squarespace{Slug: "button-factory", CollectionURL: "https://buttonfactory.ie/shows", Category: "Gig"}
}

func NewCobblestone() *Squarespace {
	return &Squarespace{Slug: "cobblestone", CollectionURL: "https://www.cobblestonepub.ie/cobblestone-backroom", Category: "Backroom gig"}
}

func (s *Squarespace) Venue() Venue {
	v := dirVenue(s.Slug)
	v.URL = s.CollectionURL
	return v
}

func (s *Squarespace) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, s.CollectionURL+"?format=json")
	if err != nil {
		return nil, err
	}
	return s.parse(body, now)
}

type squarespaceCollection struct {
	Upcoming []struct {
		Title     string `json:"title"`
		StartDate int64  `json:"startDate"` // unix milliseconds
		EndDate   int64  `json:"endDate"`
		FullURL   string `json:"fullUrl"`
	} `json:"upcoming"`
}

func (s *Squarespace) parse(body []byte, now time.Time) ([]Event, error) {
	var c squarespaceCollection
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, err
	}
	if c.Upcoming == nil {
		return nil, errors.New(s.Slug + ": no upcoming list in the Squarespace JSON (not an events collection?)")
	}
	base, _ := url.Parse(s.CollectionURL)
	var out []Event
	for _, e := range c.Upcoming {
		start := time.UnixMilli(e.StartDate).In(Dublin)
		if start.Before(now) {
			continue
		}
		link := e.FullURL
		if u, err := base.Parse(e.FullURL); err == nil {
			link = u.String()
		}
		out = append(out, Event{
			Venue:    s.Venue(),
			Title:    strings.TrimSpace(html.UnescapeString(e.Title)),
			Start:    start,
			Category: s.Category,
			URL:      link,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}
