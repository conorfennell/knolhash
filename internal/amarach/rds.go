package amarach

import (
	"strings"
	"time"

	"golang.org/x/net/html"
)

// NewRDS reads the RDS's "What's on" list: public shows, fairs and
// exhibitions. Members-only events (most of the list) are left out.
func NewRDS() Source {
	return &cardSource{
		slug: "rds", pageURL: "https://www.rds.ie/whats-on",
		card: "a.events__item",
		parse: func(card *node, now time.Time) (Event, bool) {
			if attr(card, "data-category") != "Public" {
				return Event{}, false
			}
			t := first(card, ".events__title")
			if t == nil {
				return Event{}, false
			}
			// The title is the text before the date/category block.
			var title string
			for c := t.FirstChild; c != nil; c = c.NextSibling {
				if c.Type == html.TextNode {
					title += c.Data
				}
			}
			e, ok := datedEvent(strings.Join(strings.Fields(title), " "), firstText(card, ".events__date"), attr(card, "href"), now)
			if !ok {
				return Event{}, false
			}
			// The RDS writes the start's year after a run ("Wednesday November 25 -
			// Sunday January 3 2026" runs into 2027), which reads as a run already
			// over. An upcoming listing can't be over, so move it a year on.
			if !e.Until.IsZero() && e.Until.Before(StartOfDay(now)) {
				e.Start, e.Until = e.Start.AddDate(1, 0, 0), e.Until.AddDate(1, 0, 0)
			}
			last := e.Start
			if !e.Until.IsZero() {
				last = e.Until
			}
			if last.Before(StartOfDay(now)) {
				return Event{}, false
			}
			return e, true
		},
	}
}
