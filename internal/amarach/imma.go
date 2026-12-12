package amarach

import (
	"regexp"
	"strings"
	"time"
)

// immaSkipRe marks IMMA's date lines that are routines, not dated events:
// "Daily / 4pm", "Every Saturday", "Now until 06 Feb 2028", "Sat 5 & 19 Dec".
var immaSkipRe = regexp.MustCompile(`(?i)\b(daily|every|until|weekly)\b|&`)

// NewIMMA reads the Irish Museum of Modern Art's "What's on" grid: exhibitions
// as runs and dated talks, screenings and tours. Recurring tours are left out.
func NewIMMA() Source {
	return &cardSource{
		slug: "imma", pageURL: "https://imma.ie/whats-on/",
		card: "a.wrapper",
		parse: func(card *node, now time.Time) (Event, bool) {
			dates := firstText(card, "small")
			if immaSkipRe.MatchString(dates) {
				return Event{}, false
			}
			datePart, timePart := dates, ""
			if i := strings.IndexAny(dates, ",/"); i > 0 && strings.ContainsAny(dates[i:], "0123456789") && strings.Contains(strings.ToLower(dates[i:]), "m") {
				datePart, timePart = dates[:i], dates[i+1:]
			}
			e, ok := datedEvent(firstText(card, "h3"), datePart, attr(card, "href"), now)
			if !ok || (e.Until.IsZero() && !strings.ContainsAny(datePart, "0123456789")) {
				return Event{}, false
			}
			last := e.Start
			if !e.Until.IsZero() {
				last = e.Until
			}
			if last.Before(StartOfDay(now)) {
				return Event{}, false
			}
			if h, m, ok := spcClock(timePart); ok && e.Until.IsZero() {
				e.Start, e.AllDay = e.Start.Add(time.Duration(h)*time.Hour+time.Duration(m)*time.Minute), false
			}
			e.Category = firstText(card, "label")
			// The h3 holds the title and, in later spans, a subtitle.
			var parts []string
			for _, sp := range all(first(card, "h3"), "span") {
				if t := text(sp); t != "" {
					parts = append(parts, t)
				}
			}
			if len(parts) > 1 {
				e.Title, e.Subtitle = parts[0], strings.Join(parts[1:], " ")
			}
			return e, true
		},
	}
}
