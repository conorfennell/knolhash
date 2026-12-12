package amarach

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"strings"
	"time"
)

// ThreeArena reads 3Arena's event search, the JSON its events page loads
// (/search/events). One request lists every show; a few more, filtered by
// show type, say which are comedy, podcasts, sport or family shows (the
// listing itself carries no type).
type ThreeArena struct{}

func NewThreeArena() *ThreeArena { return &ThreeArena{} }

const threeArenaSearch = "https://3arena.ie/search/events?sort=upcoming&limit=200"

// threeArenaTypes in priority order: a show in two lists takes the first.
var threeArenaTypes = []struct{ typ, category string }{
	{"comedy", "Comedy"}, {"podcasts", "Podcast"}, {"sport", "Sport"}, {"family", "Family"},
}

func (s *ThreeArena) Venue() Venue {
	v := dirVenue("3arena")
	v.URL = "https://3arena.ie/events"
	return v
}

type threeArenaFeed struct {
	Results []struct {
		Heading   string `json:"heading"`
		ShowURL   string `json:"showUrl"`
		ShowDates []struct {
			ShowDate string `json:"showDate"` // "2026-12-11T18:30", Dublin time
			Status   string `json:"status"`
		} `json:"showDates"`
	} `json:"results"`
}

func (s *ThreeArena) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, threeArenaSearch)
	if err != nil {
		return nil, err
	}
	types := map[string]string{} // show URL -> category
	for i := len(threeArenaTypes) - 1; i >= 0; i-- { // later (higher priority) overwrite
		t := threeArenaTypes[i]
		b, err := get(ctx, client, threeArenaSearch+"&type="+t.typ)
		if err != nil {
			continue // types are a nicety; the listing still works without them
		}
		var f threeArenaFeed
		if json.Unmarshal(b, &f) == nil {
			for _, r := range f.Results {
				types[r.ShowURL] = t.category
			}
		}
	}
	return s.parse(body, types, now)
}

func (s *ThreeArena) parse(body []byte, types map[string]string, now time.Time) ([]Event, error) {
	var f threeArenaFeed
	if err := json.Unmarshal(body, &f); err != nil {
		return nil, errors.New("3arena: search JSON: " + err.Error())
	}
	if len(f.Results) == 0 {
		return nil, errors.New("3arena: no events in search (layout changed?)")
	}
	today := StartOfDay(now)
	var out []Event
	for _, r := range f.Results {
		title := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(html.UnescapeString(r.Heading)), ":"))
		cat := types[r.ShowURL]
		if cat == "Family" && strings.Contains(strings.ToLower(title), "in concert") {
			cat = "" // film concerts with an orchestra are music
		}
		for _, d := range r.ShowDates {
			start, err := time.ParseInLocation("2006-01-02T15:04", d.ShowDate, Dublin)
			if err != nil || start.Before(today) {
				continue
			}
			out = append(out, Event{Venue: s.Venue(), Title: title, Start: start, URL: r.ShowURL, Category: cat,
				SoldOut: strings.EqualFold(d.Status, "Sold Out")})
		}
	}
	return out, nil
}
