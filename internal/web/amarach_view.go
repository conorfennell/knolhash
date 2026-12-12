package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"github.com/conorfennell/knolhash/internal/amarach"
)

// amarachRow is one line in a day's list: an event, plus any later
// performances of the same show at the same venue that day ("also 14:00").
type amarachRow struct {
	amarach.Event
	ID    string        // amarach.EventID, for the calendar link
	More  []amarachPerf // later performances the same day
	Past  bool          // already started (today, timed events only)
	Ended bool          // every performance today has started
	// AllSoldOut is true when this and every later performance is sold out.
	AllSoldOut bool
}

type amarachPerf struct {
	At      time.Time
	URL     string
	SoldOut bool
	Past    bool
}

type amarachDay struct {
	Date     time.Time
	Label    string // "Today", "Amárach", "Monday 14 Dec"
	Short    string // "Sun 13" for the day strip
	Anchor   string // "d-2026-12-13"
	Weekend  bool
	Rows     []amarachRow
	Running  []amarachRow
	Regulars []amarachRegular // masses, prayers: one compact line per day
	Count    int              // events (performances) that day, runs included, regulars not
}

// amarachRegular is one place's recurring times on one day: "Mass 9:00 · St Agnes'".
type amarachRegular struct {
	Venue amarach.Venue
	Title string
	Times []string
}

// buildDays groups events by day and folds repeat performances into one row.
func buildDays(events []amarach.Event, now time.Time, merge bool) []amarachDay {
	var out []amarachDay
	for _, d := range amarach.GroupByDay(events, now) {
		day := amarachDay{
			Date: d.Date, Label: d.Label,
			Short:   d.Date.Format("Mon 2"),
			Anchor:  "d-" + d.Date.Format("2006-01-02"),
			Weekend: d.Date.Weekday() == time.Saturday || d.Date.Weekday() == time.Sunday,
		}
		if d.Label == "Today" {
			day.Short = "Today"
		} else if d.Label == "Amárach" {
			day.Short = "Tmrw"
		}
		for _, e := range d.Running {
			day.Running = append(day.Running, amarachRow{Event: e, ID: amarach.EventID(e), AllSoldOut: e.SoldOut})
		}
		index := map[string]int{} // venue|title → row
		regIndex := map[string]int{}
		for _, e := range d.Running {
			if !e.Regular {
				day.Count++
			}
		}
		for _, e := range d.Events {
			if e.Regular {
				key := e.Venue.Slug + "|" + e.Title
				i, ok := regIndex[key]
				if !ok {
					i = len(day.Regulars)
					regIndex[key] = i
					day.Regulars = append(day.Regulars, amarachRegular{Venue: e.Venue, Title: e.Title})
				}
				day.Regulars[i].Times = append(day.Regulars[i].Times, e.Start.Format("15:04"))
				continue
			}
			day.Count++
			past := !e.AllDay && e.Start.Before(now.Add(-30*time.Minute))
			key := e.Venue.Slug + "|" + strings.ToLower(strings.TrimSpace(e.Title))
			if i, ok := index[key]; ok && merge && !e.AllDay {
				r := &day.Rows[i]
				r.More = append(r.More, amarachPerf{At: e.Start, URL: e.URL, SoldOut: e.SoldOut, Past: past})
				r.AllSoldOut = r.AllSoldOut && e.SoldOut
				r.Ended = r.Ended && past
				continue
			}
			index[key] = len(day.Rows)
			day.Rows = append(day.Rows, amarachRow{Event: e, ID: amarach.EventID(e), Past: past, Ended: past, AllSoldOut: e.SoldOut})
		}
		out = append(out, day)
	}
	return out
}

// niceTitle calms titles written in capitals ("LIAM LYNCH" → "Liam Lynch").
// Mixed-case titles are left alone. Short consonant-only words (DJ, MCD) and
// words with inner symbols (AC/DC) keep their capitals.
func niceTitle(s string) string {
	s = tidyTitle(s)
	hasUpper, hasLower := false, false
	for _, r := range s {
		hasUpper = hasUpper || unicode.IsUpper(r)
		hasLower = hasLower || unicode.IsLower(r)
	}
	if !hasUpper || hasLower {
		return s
	}
	small := map[string]bool{"of": true, "the": true, "and": true, "a": true, "an": true, "in": true, "on": true,
		"at": true, "to": true, "for": true, "with": true, "by": true, "from": true}
	words := strings.Fields(s)
	for i, w := range words {
		core := strings.TrimRight(strings.TrimLeft(w, "(\"'“‘"), ".,:;!?)\"'”’")
		letters, vowels, inner := 0, 0, false
		for j, r := range core {
			switch {
			case unicode.IsLetter(r):
				letters++
				if strings.ContainsRune("AEIOUÁÉÍÓÚY", r) {
					vowels++
				}
			case r == '\'' || r == '’' || r == '-':
			default:
				if j > 0 && j < len(core)-1 {
					inner = true
				}
			}
		}
		switch {
		case letters == 0, inner, letters <= 3 && vowels == 0 && !strings.HasSuffix(w, "."):
			continue // numbers, AC/DC, DJ, MCD (but MRS. and ST. become Mrs. and St.)
		case i > 0 && small[strings.ToLower(core)]:
			words[i] = strings.ToLower(w)
		default:
			lw := []rune(strings.ToLower(w))
			for k, r := range lw {
				if unicode.IsLetter(r) {
					lw[k] = unicode.ToUpper(r)
					break
				}
			}
			// O'BRIEN → O'Brien, JAY-Z → Jay-Z
			for k := 1; k < len(lw)-1; k++ {
				if lw[k] == '\'' || lw[k] == '’' || lw[k] == '-' {
					if k+2 < len(lw) || lw[k] == '-' {
						lw[k+1] = unicode.ToUpper(lw[k+1])
					}
				}
			}
			words[i] = string(lw)
		}
	}
	return strings.Join(words, " ")
}

// tidyTitle drops what venues' listings leave around a title: doubled
// spaces, and quotes wrapping the whole title or left unclosed at its start
// ("'When Ireland Rocked'", "'JULIE by Charlotte McCurry"). Quotes inside
// the title ("\"Souvenirs\" performed by…") stay.
func tidyTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) < 3 {
		return s
	}
	var closers string
	switch r[0] {
	case '"', '“', '”':
		closers = `"“”`
	case '\'', '‘', '’':
		closers = "'‘’"
	default:
		return s
	}
	body := r[1:]
	inner := -1 // first matching quote after the opening one
	for i, c := range body {
		if strings.ContainsRune(closers, c) {
			inner = i
			break
		}
	}
	switch inner {
	case -1: // never closed, unless it is an elision ('Twas, 'Tis)
		if lw := strings.ToLower(string(body)); closers != `"“”` && (strings.HasPrefix(lw, "twas") || strings.HasPrefix(lw, "tis ") || strings.HasPrefix(lw, "n ")) {
			return s
		}
		return strings.TrimSpace(string(body))
	case len(body) - 1: // closed only at the very end: wraps the whole title
		return strings.TrimSpace(string(body[:inner]))
	}
	return s
}

// handleGetAmarachEventICS serves /amarach/event.ics?id=…: one event as a
// calendar file, so "add to calendar" works on any phone.
func (s *Server) handleGetAmarachEventICS() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.amarach == nil {
			http.NotFound(w, r)
			return
		}
		id := r.URL.Query().Get("id")
		now := time.Now().In(amarach.Dublin)
		for _, e := range s.amarach.Upcoming(now) {
			if amarach.EventID(e) != id {
				continue
			}
			w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="amarach-`+id+`.ics"`)
			fmt.Fprint(w, eventICS(e, now))
			return
		}
		http.Error(w, "That event isn't listed any more.", http.StatusNotFound)
	}
}

func eventICS(e amarach.Event, now time.Time) string {
	var b strings.Builder
	b.WriteString("BEGIN:VCALENDAR\r\nVERSION:2.0\r\nPRODID:-//knolhash//amarach//EN\r\n")
	writeVEvent(&b, e, now, niceTitle(e.Title))
	b.WriteString("END:VCALENDAR\r\n")
	return b.String()
}

func icsEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, ";", `\;`, ",", `\,`, "\n", `\n`).Replace(s)
}

// writeVEvent writes one event as a VEVENT block.
func writeVEvent(b *strings.Builder, e amarach.Event, now time.Time, summary string) {
	esc := icsEscape
	line := func(k, v string) { b.WriteString(k + ":" + v + "\r\n") }
	line("BEGIN", "VEVENT")
	line("UID", amarach.EventID(e)+"@knolhash.com")
	line("DTSTAMP", now.UTC().Format("20060102T150405Z"))
	if e.AllDay {
		end := e.Start.AddDate(0, 0, 1)
		if !e.Until.IsZero() {
			end = e.Until.AddDate(0, 0, 1)
		}
		line("DTSTART;VALUE=DATE", e.Start.Format("20060102"))
		line("DTEND;VALUE=DATE", end.Format("20060102"))
	} else {
		line("DTSTART", e.Start.UTC().Format("20060102T150405Z"))
		line("DTEND", e.Start.Add(2*time.Hour).UTC().Format("20060102T150405Z"))
	}
	line("SUMMARY", esc(summary))
	loc := e.Venue.Name
	if e.Room != "" {
		loc += ", " + e.Room
	}
	line("LOCATION", esc(loc+", Dublin"))
	desc := "From " + e.Venue.Name + "'s listings via knolhash.com/amarach. Check with the venue before you go."
	if e.URL != "" {
		line("URL", e.URL)
		desc = e.URL + "\n" + desc
	}
	line("DESCRIPTION", esc(desc))
	line("END", "VEVENT")
}
