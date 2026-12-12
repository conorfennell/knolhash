package amarach

import (
	"strings"
	"time"
)

// NewLeopardstown reads Leopardstown's upcoming race meetings: one card per
// meeting (h3 name, h4 "26th - 29th December 2026", a tickets link). The
// full fixture list is only a PDF, so ordinary race days are not covered.
func NewLeopardstown() Source {
	return &cardSource{
		slug: "leopardstown", pageURL: "https://www.leopardstown.com/upcoming-meetings",
		card: "div.mar-vert-med-bottom",
		parse: func(card *node, now time.Time) (Event, bool) {
			title := strings.TrimSpace(strings.ReplaceAll(firstText(card, "h3"), " ", " "))
			e, ok := datedEvent(title, firstText(card, "h4"), "", now)
			if !ok || title == "" {
				return Event{}, false
			}
			end := e.Until
			if end.IsZero() {
				end = e.Start
			}
			if end.Before(StartOfDay(now)) {
				return Event{}, false
			}
			e.URL = "https://www.leopardstown.com/upcoming-meetings"
			for _, a := range all(card, "a") {
				if h := attr(a, "href"); strings.HasPrefix(h, "/") {
					e.URL = "https://www.leopardstown.com" + h
				}
			}
			e.Category = "Racing"
			return e, true
		},
	}
}
