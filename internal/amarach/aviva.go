package amarach

import (
	"regexp"
	"strings"
	"time"
)

// avivaDateSuffixRe trims the date some titles repeat ("Bruno Mars 23rd June 2027").
var avivaDateSuffixRe = regexp.MustCompile(`(?i)\s+\d{1,2}(st|nd|rd|th)?\s+(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\s+20\d\d\s*$`)

// NewAviva reads the Aviva Stadium's event list: internationals and concerts.
func NewAviva() Source {
	return &cardSource{
		slug: "aviva-stadium", pageURL: "https://www.avivastadium.ie/whats-on",
		card: "a.event-list__row",
		parse: func(card *node, now time.Time) (Event, bool) {
			e, ok := datedEvent(firstText(card, ".event-list__title"), firstText(card, ".event-list__date"), attr(card, "href"), now)
			if !ok || e.Start.Before(StartOfDay(now)) {
				return Event{}, false
			}
			e.Title = strings.TrimSpace(avivaDateSuffixRe.ReplaceAllString(e.Title, ""))
			return e, true
		},
	}
}
