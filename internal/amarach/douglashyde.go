package amarach

import (
	"regexp"
	"strings"
	"time"
)

var (
	dhDatesRe = regexp.MustCompile(`^(\d{2})\.(\d{2})\.(\d{2})(?:\s*\S\s*(\d{2})\.(\d{2})\.(\d{2}))?$`)
	dhTimeRe  = regexp.MustCompile(`^(\d{1,2}):(\d{2})`)
)

// dhDate reads dd, mm, yy.
func dhDate(d, m, y string) (time.Time, bool) {
	t, err := time.ParseInLocation("02.01.06", d+"."+m+"."+y, Dublin)
	return t, err == nil
}

// NewDouglasHyde reads the Douglas Hyde Gallery's homepage cards: current
// and upcoming exhibitions ("07.11.26 — 14.02.27") and upcoming events
// ("04.02.27" plus "18:30 — 20:15"). Past items and news are skipped.
func NewDouglasHyde() Source {
	return &cardSource{
		slug: "douglas-hyde", pageURL: "https://thedouglashyde.ie/",
		card: "div.card",
		parse: func(card *node, now time.Time) (Event, bool) {
			h4s := all(card, ".h4")
			if len(h4s) == 0 {
				return Event{}, false
			}
			kind := text(h4s[0])
			if !strings.HasPrefix(kind, "Current") && !strings.HasPrefix(kind, "Upcoming") {
				return Event{}, false
			}
			var spans []string
			for _, sp := range all(first(card, ".post-title"), "span") {
				spans = append(spans, text(sp))
			}
			title := strings.Join(strings.Fields(firstText(card, ".post-title")), " ")
			e := Event{Venue: dirVenue("douglas-hyde"), Title: title, AllDay: true, URL: attr(first(card, "a"), "href")}
			if len(spans) == 1 && strings.HasPrefix(title, spans[0]) {
				e.Title = spans[0]
				e.Subtitle = strings.TrimSpace(strings.TrimPrefix(title, spans[0]))
			}
			found := false
			for _, h := range h4s[1:] {
				t := strings.TrimSpace(text(h))
				if m := dhDatesRe.FindStringSubmatch(t); m != nil {
					start, ok := dhDate(m[1], m[2], m[3])
					if !ok {
						return Event{}, false
					}
					e.Start, found = start, true
					if m[4] != "" {
						e.Until, _ = dhDate(m[4], m[5], m[6])
					}
				} else if m := dhTimeRe.FindStringSubmatch(t); m != nil && found && e.Until.IsZero() {
					if hh, mm, ok := ParseClock(m[1] + ":" + m[2]); ok {
						e.Start, e.AllDay = e.Start.Add(time.Duration(hh)*time.Hour+time.Duration(mm)*time.Minute), false
					}
				}
			}
			if !found || e.Title == "" {
				return Event{}, false
			}
			last := e.Start
			if !e.Until.IsZero() {
				last = e.Until
			}
			if last.Before(StartOfDay(now)) {
				return Event{}, false
			}
			e.Category = "Exhibition"
			if strings.Contains(kind, "Event") {
				e.Category = "Talk"
			}
			return e, true
		},
	}
}
