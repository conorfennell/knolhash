// Package amarach collects upcoming events from Dublin venues, one parser per
// venue, for the /amarach page ("amárach" is Irish for "tomorrow").
//
// Each venue is a Source. Sources are ranked by how easy their events are to
// read (see amarach/venues-ranked.tsv at the repo root); the ones here are the
// tier-A venues that publish a structured feed.
package amarach

import (
	"context"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"time"
)

// UserAgent identifies us honestly to the venues' sites.
const UserAgent = "knolhash-amarach/0.1 (+https://knolhash.com/amarach)"

// Dublin is the time zone every event is shown in.
var Dublin = mustLoad("Europe/Dublin")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Venue is a place that hosts events.
type Venue struct {
	Slug     string
	Name     string
	District string  // Dublin postal district, e.g. "D08"
	Kind     string  // music, church, stadium, ...
	URL      string  // the venue's own events page, for people to click through
	Lat, Lng float64 // approximate, for the map
}

// Event is one dated happening at a venue.
type Event struct {
	Venue    Venue
	Title    string
	Subtitle string    // support acts, competition, choir...
	Start    time.Time // in Dublin time
	Until    time.Time // last day of a multi-day run (theatre runs, festivals); zero for a single date
	AllDay   bool
	Room     string // a room inside the venue ("The Academy 2"), if any
	Category string // free text from the source: "Concert", "League of Ireland"...
	Price    string
	SoldOut  bool
	URL      string // event or ticket page

	// FirstSeen is when Amárach first saw this event; zero for events from a
	// venue's baseline fetch (or when no Store is attached).
	FirstSeen time.Time `json:"-"`
	// Regular marks an occurrence of a recurring timetable (a daily mass,
	// Friday prayers). Regular events are never "new".
	Regular bool `json:"regular,omitempty"`
}

// Source fetches upcoming events for one venue.
type Source interface {
	Venue() Venue
	// Fetch returns the venue's events that start at or after now.
	Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error)
}

// DefaultSources are the venues live on the page.
func DefaultSources() []Source {
	return []Source{
		NewShamrockRovers(),
		NewAcademy(),
		NewChristChurch(),
		NewVicarStreet(),
		NewOlympia(),
		NewBordGais(),
		NewGaiety(),
		NewNationalStadium(),
		NewButtonFactory(),
		NewWhelans(),
		NewWorkmans(),
		NewSmockAlley(),
		NewDraiocht(),
		NewTheArk(),
		NewMillTheatre(),
		NewNationalGallery(),
		NewAbbey(),
		NewGate(),
		NewSugarClub(),
		NewCobblestone(),
		NewHelix(),
		NewGrandSocial(),
		NewLaughterLounge(),
		NewIFI(),
		NewStPatricks(),
		NewLightHouse(),
		NewProjectArtsCentre(),
		NewMoLI(),
		NewIMMA(),
		NewRDS(),
		NewAviva(),
		NewThreeArena(),
		NewNCH(),
		NewCivicTheatre(),
		NewPavilionTheatre(),
		NewBewleys(),
		NewLittleMuseum(),
		NewAxis(),
		NewOpium(),
		NewSoundHouse(),
		NewFibbers(),
		NewLeopardstown(),
		NewNewTheatre(),
		NewVikingTheatre(),
		NewAirfield(),
		NewIndex(),
		NewRHA(),
		NewDouglasHyde(),
		// NewLeinster(): leinsterrugby.ie answers our server with HTTP 202 (a bot
		// challenge) though it serves a home connection; we don't get round that.
		NewStAgnes(),
		NewIslamicFoundation(),
		NewTransportClub(),
	}
}

// get fetches url and returns its body, failing on any non-200 status.
func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	return fetchURL(ctx, client, http.MethodGet, url, nil)
}

// post sends a form, as a venue's own page does to load its listings.
func post(ctx context.Context, client *http.Client, url string, form neturl.Values) ([]byte, error) {
	return fetchURL(ctx, client, http.MethodPost, url, form)
}

func fetchURL(ctx context.Context, client *http.Client, method, url string, form neturl.Values) ([]byte, error) {
	b, wait, err := fetchOnce(ctx, client, method, url, form)
	if wait > 0 {
		// Throttled (429/503): wait as asked, once, and try again with the same
		// identity. A site that keeps refusing is reported as failing.
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(wait):
		}
		b, _, err = fetchOnce(ctx, client, method, url, form)
	}
	return b, err
}

// retryWait is how long to wait before the one retry of a throttled request.
var retryWait = 15 * time.Second

func fetchOnce(ctx context.Context, client *http.Client, method, url string, form neturl.Values) ([]byte, time.Duration, error) {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", UserAgent)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err := fmt.Errorf("%s %s: HTTP %d", method, url, resp.StatusCode)
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			wait := retryWait
			if n, perr := strconv.Atoi(resp.Header.Get("Retry-After")); perr == nil && n > 0 && n <= 60 {
				wait = time.Duration(n) * time.Second
			}
			return nil, wait, err
		}
		return nil, 0, err
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return b, 0, err
}
