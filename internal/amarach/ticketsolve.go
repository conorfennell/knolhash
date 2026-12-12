package amarach

import (
	"context"
	"encoding/xml"
	"errors"
	"html"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Ticketsolve reads a box office's public XML feed (https://<box>.ticketsolve.com/shows.xml),
// which lists every show and each performance with its exact time and status.
// Many Irish theatres and arts centres sell through Ticketsolve, so one parser
// covers them all.
type Ticketsolve struct {
	Slug    string
	Box     string   // the ticketsolve subdomain, e.g. "smockalley"
	Listing string   // the venue's own what's-on page, for people
	Skip    []string // shows whose name contains any of these are left out
	// SkipVenues leaves out the feed's venues whose name contains any of
	// these: box offices also sell for events elsewhere.
	SkipVenues []string
	Days       int // how far ahead to look (default 120)
	RunAbove   int // a show with more performances than this becomes one run (default 20)
}

func (t *Ticketsolve) Venue() Venue {
	v := dirVenue(t.Slug)
	if t.Listing != "" {
		v.URL = t.Listing
	}
	return v
}

func (t *Ticketsolve) feedURL() string { return "https://" + t.Box + ".ticketsolve.com/shows.xml" }

func (t *Ticketsolve) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, t.feedURL())
	if err != nil {
		return nil, err
	}
	return t.parse(body, now)
}

type tsFeed struct {
	Venues []struct {
		Name  string `xml:"name"`
		Shows []struct {
			Name     string `xml:"name"`
			Category string `xml:"event_category"`
			Events   []struct {
				When   string `xml:"date_time_iso"` // 2026-12-12T20:15:00+00:00
				URL    string `xml:"url"`
				Status string `xml:"status"`
			} `xml:"events>event"`
		} `xml:"shows>show"`
	} `xml:"venue"`
}

func (t *Ticketsolve) parse(body []byte, now time.Time) ([]Event, error) {
	var f tsFeed
	if err := xml.Unmarshal(body, &f); err != nil {
		return nil, err
	}
	if len(f.Venues) == 0 {
		return nil, errors.New(t.Slug + ": Ticketsolve feed has no venue")
	}
	days, runAbove := t.Days, t.RunAbove
	if days == 0 {
		days = 120
	}
	if runAbove == 0 {
		runAbove = 20
	}
	horizon := now.AddDate(0, 0, days)
	var out []Event
venues:
	for _, v := range f.Venues {
		for _, skip := range t.SkipVenues {
			if strings.Contains(strings.ToLower(v.Name), strings.ToLower(skip)) {
				continue venues
			}
		}
	shows:
		for _, s := range v.Shows {
			name := strings.TrimSpace(html.UnescapeString(s.Name))
			for _, skip := range t.Skip {
				if strings.Contains(strings.ToLower(name), strings.ToLower(skip)) {
					continue shows
				}
			}
			var evs []Event
			for _, e := range s.Events {
				start, err := time.Parse(time.RFC3339, strings.TrimSpace(e.When))
				if err != nil || start.Before(now) || start.After(horizon) {
					continue
				}
				evs = append(evs, Event{
					Title:    name,
					Start:    start.In(Dublin),
					Category: strings.TrimSpace(html.UnescapeString(s.Category)),
					SoldOut:  strings.Contains(strings.ToLower(e.Status), "sold"),
					URL:      strings.TrimSpace(e.URL),
				})
			}
			if len(evs) == 0 {
				continue
			}
			sort.Slice(evs, func(i, j int) bool { return evs[i].Start.Before(evs[j].Start) })
			if len(evs) > runAbove {
				// Timed-entry exhibitions and long runs: one listing, not hundreds.
				run := evs[0]
				run.Start = StartOfDay(evs[0].Start)
				run.Until = StartOfDay(evs[len(evs)-1].Start)
				run.AllDay, run.SoldOut = true, false
				evs = []Event{run}
			}
			out = append(out, evs...)
		}
	}
	for i := range out {
		out[i].Venue = t.Venue()
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func NewProjectArtsCentre() *Ticketsolve {
	return &Ticketsolve{Slug: "project-arts-centre", Box: "projectartscentre", Listing: "https://projectartscentre.ie/events/",
		SkipVenues: []string{"mud island", "sponsor"}}
}

func NewCivicTheatre() *Ticketsolve {
	return &Ticketsolve{Slug: "civic-theatre", Box: "civictheatre", Listing: "https://www.civictheatre.ie/whats-on/"}
}

func NewPavilionTheatre() *Ticketsolve {
	return &Ticketsolve{Slug: "pavilion-theatre", Box: "paviliontheatre", Listing: "https://www.paviliontheatre.ie/"}
}

func NewBewleys() *Ticketsolve {
	return &Ticketsolve{Slug: "bewleys-cafe-theatre", Box: "bewleyscafetheatre", Listing: "https://www.bewleyscafetheatre.com/"}
}

// NewLittleMuseum reads the Little Museum of Dublin's one-off events; its
// daily guided and walking tours (thousands of slots) are left out.
func NewLittleMuseum() *Ticketsolve {
	return &Ticketsolve{Slug: "little-museum", Box: "littlemuseum", Listing: "https://www.littlemuseum.ie/",
		SkipVenues: []string{"walking tour"}, Skip: []string{"tour", "guided", "experience", "self-guided", "admission"}}
}

func NewAxis() *Ticketsolve {
	return &Ticketsolve{Slug: "axis-ballymun", Box: "axisballymun", Listing: "https://axisballymun.ticketsolve.com/"}
}

func NewNewTheatre() *Ticketsolve {
	return &Ticketsolve{Slug: "new-theatre", Box: "thenewtheatre", Listing: "https://thenewtheatre.com/"}
}

func NewVikingTheatre() *Ticketsolve {
	return &Ticketsolve{Slug: "viking-theatre", Box: "vikingtheatredublin", Listing: "https://vikingtheatredublin.ticketsolve.com/"}
}

func NewAirfield() *Ticketsolve {
	return &Ticketsolve{Slug: "airfield", Box: "airfield", Listing: "https://airfield.ticketsolve.com/"}
}

func NewSmockAlley() *Ticketsolve {
	return &Ticketsolve{Slug: "smock-alley", Box: "smockalley", Listing: "https://smockalley.com/whats-on/"}
}

func NewDraiocht() *Ticketsolve {
	return &Ticketsolve{Slug: "draiocht", Box: "draiocht", Listing: "https://www.draiocht.ie/whats-on"}
}

func NewTheArk() *Ticketsolve {
	return &Ticketsolve{Slug: "the-ark", Box: "ark", Listing: "https://ark.ie/events"}
}

func NewMillTheatre() *Ticketsolve {
	return &Ticketsolve{Slug: "mill-theatre", Box: "milltheatre", Listing: "https://www.milltheatre.ie/whats-on/"}
}

func NewNationalGallery() *Ticketsolve {
	return &Ticketsolve{Slug: "national-gallery", Box: "nationalgallery", Listing: "https://www.nationalgallery.ie/whats-on",
		Skip: []string{"group visit", "private tour"}}
}
