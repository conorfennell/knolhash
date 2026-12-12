package amarach

import (
	"strings"
	"time"
)

// NewRHA reads the RHA Gallery's what's-on grid: exhibitions and public
// events (talks). Its term-long school courses are left out.
func NewRHA() Source {
	return &cardSource{
		slug: "rha-gallery", pageURL: "https://rhagallery.ie/whats-on/",
		card: "article.post-item",
		parse: func(card *node, now time.Time) (Event, bool) {
			if !hasClass(card, "exhibitions") && !hasClass(card, "public-events") {
				return Event{}, false
			}
			a := first(card, "a")
			title := firstText(card, "h4")
			dates := strings.TrimPrefix(firstText(card, ".date"), "On ")
			e, ok := datedEvent(title, dates, attr(a, "href"), now)
			if !ok || title == "" {
				return Event{}, false
			}
			last := e.Start
			if !e.Until.IsZero() {
				last = e.Until
			}
			if last.Before(StartOfDay(now)) {
				return Event{}, false
			}
			e.Category = strings.TrimPrefix(firstText(card, "h3"), "Upcoming ")
			return e, true
		},
	}
}
