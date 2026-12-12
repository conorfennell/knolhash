package amarach

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

// cardSource is a venue whose listing page is a list of cards, each read by
// a venue-specific function. Most theatre and gig sites fit this.
type cardSource struct {
	slug    string
	pageURL string                       // the listing people should click through to
	pages   func(now time.Time) []string // pages to fetch; nil means just pageURL
	// card selector, and a function turning one card into an event (ok=false skips it)
	card  string
	parse func(card *node, now time.Time) (Event, bool)
}

func (c *cardSource) Venue() Venue {
	v := dirVenue(c.slug)
	v.URL = c.pageURL
	return v
}

func (c *cardSource) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	pages := []string{c.pageURL}
	if c.pages != nil {
		pages = c.pages(now)
	}
	var out []Event
	seen := map[string]bool{}
	for i, p := range pages {
		body, err := get(ctx, client, p)
		if err != nil {
			if i > 0 && len(out) > 0 {
				break // later pages (future months) may not exist yet
			}
			return nil, err
		}
		evs, err := c.parseBody(body, now)
		if err != nil {
			if i > 0 {
				break
			}
			return nil, err
		}
		for _, e := range evs {
			if id := EventID(e); !seen[id] {
				seen[id] = true
				out = append(out, e)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

func (c *cardSource) parseBody(body []byte, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	cards := all(doc, c.card)
	if len(cards) == 0 {
		return nil, errors.New(c.slug + ": no event cards on the page (layout changed?)")
	}
	today := StartOfDay(now)
	var out []Event
	seen := map[string]bool{}
	for _, card := range cards {
		e, ok := c.parse(card, now)
		if !ok || e.Title == "" {
			continue
		}
		e.Venue = c.Venue()
		if id := EventID(e); seen[id] {
			continue // same show in a desktop and a mobile card
		} else {
			seen[id] = true
		}
		last := e.Start
		if !e.Until.IsZero() {
			last = e.Until
		}
		if last.Before(today) || (e.Until.IsZero() && !e.AllDay && e.Start.Before(now)) {
			continue
		}
		e.Venue = c.Venue()
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// datedEvent builds an all-day event (or run) from free-text dates.
func datedEvent(title, dates, url string, now time.Time) (Event, bool) {
	start, until, ok := ParseDateRange(dates, now)
	if !ok {
		return Event{}, false
	}
	return Event{Title: strings.TrimSpace(title), Start: start, Until: until, AllDay: true, URL: url}, true
}

// NewBordGais reads the Bord Gáis Energy Theatre's show listing.
func NewBordGais() Source {
	return &cardSource{
		slug: "bord-gais-energy-theatre", pageURL: "https://www.bordgaisenergytheatre.ie/shows-listing/",
		card: "div.show-listing__item",
		parse: func(card *node, now time.Time) (Event, bool) {
			title := first(card, "h4.show-item__title")
			spans := all(first(card, "p.show-item__details"), "span")
			if title == nil || len(spans) == 0 {
				return Event{}, false
			}
			e, ok := datedEvent(text(title), text(spans[0]), href(title, ""), now)
			if !ok {
				return e, false
			}
			e.Category = firstText(card, ".show-item__uppertitle")
			for _, s := range spans[1:] {
				if t := text(s); strings.Contains(t, "€") {
					e.Price = strings.Replace(t, "Tickets from", "From", 1)
				}
			}
			e.SoldOut = strings.Contains(strings.ToLower(text(card)), "sold out")
			return e, true
		},
	}
}

// NewGaiety reads the Gaiety Theatre's "What's on" posters.
func NewGaiety() Source {
	return &cardSource{
		slug: "gaiety-theatre", pageURL: "https://www.gaietytheatre.ie/events/",
		card: "div.event-container",
		parse: func(card *node, now time.Time) (Event, bool) {
			e, ok := datedEvent(firstText(card, "h3.event-title"), firstText(card, "p.event-date"), href(card, "/events/"), now)
			e.Category = "Theatre"
			return e, ok
		},
	}
}

// tmEventRe matches Ticketmaster event links that carry the show and date in
// the URL: /bonobo-16-02-2027/event/180065247AAA661F
var tmEventRe = regexp.MustCompile(`https://www\.ticketmaster\.ie/([a-z0-9-]+?)(?:-dublin)?-(\d{2})-(\d{2})-(\d{4})/event/[0-9A-F]+`)

// NationalStadium reads the National Stadium's Wix page, whose show names and
// dates are only in images: the Ticketmaster links carry both.
type NationalStadium struct{ PageURL string }

func NewNationalStadium() *NationalStadium {
	return &NationalStadium{PageURL: "https://www.thenationalstadium.ie"}
}

func (n *NationalStadium) Venue() Venue {
	v := dirVenue("national-stadium")
	v.URL = n.PageURL
	return v
}

func (n *NationalStadium) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, n.PageURL)
	if err != nil {
		return nil, err
	}
	return n.parse(body, now)
}

func (n *NationalStadium) parse(body []byte, now time.Time) ([]Event, error) {
	matches := tmEventRe.FindAllStringSubmatch(string(body), -1)
	if len(matches) == 0 {
		return nil, errors.New("national stadium: no Ticketmaster event links on the page (layout changed?)")
	}
	today := StartOfDay(now)
	seen := map[string]bool{}
	var out []Event
	for _, m := range matches {
		if seen[m[0]] {
			continue
		}
		seen[m[0]] = true
		day, err := time.ParseInLocation("02-01-2006", m[2]+"-"+m[3]+"-"+m[4], Dublin)
		if err != nil || day.Before(today) {
			continue
		}
		out = append(out, Event{Venue: n.Venue(), Title: slugTitle(m[1]), Start: day, AllDay: true, URL: m[0]})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out, nil
}

// slugTitle turns "an-evening-with-jesse-welles" into "An Evening With Jesse Welles".
func slugTitle(slug string) string {
	words := strings.Split(slug, "-")
	for i, w := range words {
		if w == "" {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// NewWhelans reads Whelan's month listings: this month and the next two.
func NewWhelans() Source {
	return &cardSource{
		slug: "whelans", pageURL: "https://www.whelanslive.com/events/",
		pages: func(now time.Time) []string {
			n := now.In(Dublin)
			first := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, Dublin)
			out := []string{"https://www.whelanslive.com/events/"}
			for i := 1; i <= 2; i++ {
				m := first.AddDate(0, i, 0)
				out = append(out, "https://www.whelanslive.com/events/"+strings.ToLower(m.Format("January-2006")))
			}
			return out
		},
		card: "div.uk-card-body",
		parse: func(card *node, now time.Time) (Event, bool) {
			h := first(card, "h3")
			if h == nil {
				return Event{}, false
			}
			e := Event{Title: text(h), URL: href(h, "/event/"), Category: firstText(card, "span.uk-label")}
			for _, li := range all(card, "li") {
				t := text(li)
				switch {
				case strings.Contains(t, "@") || ParseDateOK(t, now):
					date, clock, _ := strings.Cut(t, "@")
					day, _, ok := ParseDateRange(strings.ReplaceAll(date, " of ", " "), now)
					if !ok {
						return Event{}, false
					}
					e.Start, e.AllDay = day, true
					if h, m, ok := ParseClock(clock); ok {
						e.Start, e.AllDay = At(day, h, m), false
					}
				case hasClass(li, "price"):
					e.Price = t
				case first(li, "span") != nil && attr(first(li, "span"), "uk-icon") == "location":
					e.Room = t
				}
			}
			e.SoldOut = strings.Contains(strings.ToLower(text(card)), "sold out")
			return e, !e.Start.IsZero()
		},
	}
}

// ParseDateOK reports whether s holds a day and month.
func ParseDateOK(s string, now time.Time) bool {
	_, _, ok := ParseDateRange(s, now)
	return ok
}

// NewWorkmans reads The Workman's Club gig calendar.
func NewWorkmans() Source {
	return &cardSource{
		slug: "workmans-club", pageURL: "https://theworkmansclub.com/events/",
		card: "div.list_entry",
		parse: func(card *node, now time.Time) (Event, bool) {
			day, _, ok := ParseDateRange(firstText(card, ".day")+" "+firstText(card, ".month"), now)
			if !ok {
				return Event{}, false
			}
			title := firstText(card, ".thetitle")
			clock := firstText(card, ".time")
			// Titles often repeat the date and show time: "Show – Dec 12 – 7:30PM".
			// That time is the show's; the .time field can be doors.
			if i := strings.Index(title, " – "); i > 0 {
				if rest := title[i+len(" – "):]; ParseDateOK(rest, now) {
					title = strings.TrimSpace(title[:i])
					if _, _, ok := ParseClock(rest); ok {
						clock = rest
					}
				}
			}
			e := Event{Title: title, Start: day, AllDay: true, URL: href(card, "/events/")}
			if h, m, ok := ParseClock(clock); ok {
				e.Start, e.AllDay = At(day, h, m), false
			}
			e.SoldOut = strings.Contains(strings.ToLower(text(card)), "sold out")
			if p := firstText(card, ".ticket_price"); p != "" && !e.SoldOut {
				if p[0] >= '0' && p[0] <= '9' {
					p = "€" + p // bare "15-17"
				}
				e.Price = p
			}
			return e, true
		},
	}
}

// NewAbbey reads the Abbey Theatre's What's On cards.
func NewAbbey() Source {
	return &cardSource{
		slug: "abbey-theatre", pageURL: "https://www.abbeytheatre.ie/whats-on/?filter=all",
		card: "div.whats-on-event-card",
		parse: func(card *node, now time.Time) (Event, bool) {
			e, ok := datedEvent(firstText(card, ".event-card-title"), firstText(card, ".event-card-date"), href(card, "/whats-on/"), now)
			e.Category = "Theatre"
			return e, ok
		},
	}
}

// NewGate reads the Gate Theatre's show grid.
func NewGate() Source {
	return &cardSource{
		slug: "gate-theatre", pageURL: "https://gatetheatre.ie/whats-on/",
		card: "article.show-card",
		parse: func(card *node, now time.Time) (Event, bool) {
			body := first(card, ".show-card-text")
			if body == nil {
				return Event{}, false
			}
			title := first(body, "h2")
			e, ok := datedEvent(text(title), firstText(body, ".font-label"), href(title, "/shows/"), now)
			e.Category = "Theatre"
			return e, ok
		},
	}
}

// NewSugarClub reads The Sugar Club's Ticket Tailor listing.
func NewSugarClub() Source {
	return &cardSource{
		slug: "sugar-club", pageURL: "https://thesugarclub.com/tickets/",
		card: "div.tt-event-item",
		parse: func(card *node, now time.Time) (Event, bool) {
			when := firstText(card, ".tt-event-date") // "December 12, 2026 at 7:30 PM"
			date, clock, _ := strings.Cut(when, " at ")
			day, _, ok := ParseDateRange(date, now)
			if !ok {
				return Event{}, false
			}
			e := Event{Title: firstText(card, "h3.tt-event-title"), Start: day, AllDay: true, URL: href(card, "/event/")}
			if h, m, ok := ParseClock(clock); ok {
				e.Start, e.AllDay = At(day, h, m), false
			}
			e.SoldOut = strings.Contains(strings.ToLower(text(card)), "sold out")
			return e, true
		},
	}
}
