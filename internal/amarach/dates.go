package amarach

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

var monthNames = map[string]time.Month{
	"jan": time.January, "feb": time.February, "mar": time.March, "apr": time.April,
	"may": time.May, "jun": time.June, "jul": time.July, "aug": time.August,
	"sep": time.September, "oct": time.October, "nov": time.November, "dec": time.December,
}

var (
	rangeSepRe = regexp.MustCompile(`\s+(?:-|–|—|to|until)\s+|\s*[–—]\s*|(?:^|\s)-(?:\s|$)`)
	dateTokRe  = regexp.MustCompile(`(?i)\d{4}|\d{1,2}(?:st|nd|rd|th)?|[a-z]{3,}`)
	timeRe     = regexp.MustCompile(`(?i)\b(\d{1,2})(?:[:.](\d{2}))?\s*(am|pm)\b|\b([01]?\d|2[0-3])[:.](\d{2})\b`)
)

type datePart struct {
	day, year int
	month     time.Month
}

func parseDatePart(s string) datePart {
	var p datePart
	for _, tok := range dateTokRe.FindAllString(s, -1) {
		low := strings.ToLower(tok)
		if len(low) >= 3 && low[0] >= 'a' && low[0] <= 'z' {
			if m, ok := monthNames[low[:3]]; ok && p.month == 0 {
				p.month = m
			}
			continue
		}
		n, err := strconv.Atoi(strings.TrimRight(low, "stndrh"))
		if err != nil {
			continue
		}
		switch {
		case len(low) == 4 && n > 1900:
			p.year = n
		case p.day == 0 && n >= 1 && n <= 31:
			p.day = n
		}
	}
	return p
}

// ParseDateRange reads the free-text dates venues print on listings:
//
//	"14 December 2026", "Mon 14th Dec 2026", "02 December - 03 January 2027",
//	"08 - 09 January 2027", "22nd Nov. - 17th Jan.", "Thu 10th Dec 2026 - Sun 13th Dec 2026"
//
// It returns the first day and, for a run, the last day (zero otherwise), as
// midnight Dublin time. A missing year is taken to be the one that makes the
// run end on or after now, since listings only show current and future shows.
// ok is false if no day and month could be found.
func ParseDateRange(s string, now time.Time) (start, end time.Time, ok bool) {
	s = strings.TrimSpace(strings.ReplaceAll(s, " ", " "))
	parts := rangeSepRe.Split(s, 2)
	a := parseDatePart(parts[0])
	var b datePart
	isRange := len(parts) == 2 && strings.TrimSpace(parts[1]) != ""
	if isRange {
		b = parseDatePart(parts[1])
		if a.month == 0 {
			a.month = b.month
		}
		if b.month == 0 {
			b.month = a.month
		}
		if b.day == 0 {
			isRange = false
		}
	}
	if a.day == 0 || a.month == 0 {
		return time.Time{}, time.Time{}, false
	}
	if isRange {
		if a.year == 0 && b.year != 0 {
			a.year = b.year
			if a.month > b.month {
				a.year-- // "02 December - 03 January 2027"
			}
		}
		if b.year == 0 && a.year != 0 {
			b.year = a.year
			if b.month < a.month {
				b.year++
			}
		}
	}
	n := now.In(Dublin)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, Dublin)
	if a.year == 0 { // no year anywhere: pick the one that keeps the show current
		a.year = n.Year()
		last := a
		if isRange {
			last = b
			last.year = a.year
			if b.month < a.month {
				last.year++
			}
		}
		if time.Date(last.year, last.month, last.day, 0, 0, 0, 0, Dublin).Before(today.AddDate(0, -1, 0)) {
			a.year++
		}
		if isRange {
			b.year = a.year
			if b.month < a.month {
				b.year++
			}
		}
	}
	start = time.Date(a.year, a.month, a.day, 0, 0, 0, 0, Dublin)
	if isRange {
		end = time.Date(b.year, b.month, b.day, 0, 0, 0, 0, Dublin)
		if !end.After(start) {
			end = time.Time{}
		}
	}
	return start, end, true
}

// ParseClock finds a time of day in text like "Doors 7:00PM", "7.30pm" or
// "19:30". ok is false if there is none.
func ParseClock(s string) (hour, min int, ok bool) {
	m := timeRe.FindStringSubmatch(s)
	if m == nil {
		return 0, 0, false
	}
	if m[3] != "" {
		hour, _ = strconv.Atoi(m[1])
		min, _ = strconv.Atoi(m[2])
		if hour < 1 || hour > 12 || min > 59 {
			return 0, 0, false
		}
		if strings.EqualFold(m[3], "pm") && hour != 12 {
			hour += 12
		}
		if strings.EqualFold(m[3], "am") && hour == 12 {
			hour = 0
		}
		return hour, min, true
	}
	hour, _ = strconv.Atoi(m[4])
	min, _ = strconv.Atoi(m[5])
	return hour, min, true
}

// At sets a Dublin time of day on a date.
func At(day time.Time, hour, min int) time.Time {
	d := day.In(Dublin)
	return time.Date(d.Year(), d.Month(), d.Day(), hour, min, 0, 0, Dublin)
}
