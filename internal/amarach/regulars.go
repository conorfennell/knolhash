package amarach

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Regulars are recurring timetables: masses, Friday prayers, opening hours.
// Their occurrences for the next couple of weeks are ordinary Events marked
// Regular (never "new"); the timetable itself is shown on /amarach/regulars.

// RegularDays is how far ahead a regular schedule is turned into events.
const RegularDays = 14

// Timetable is one place's recurring times as people would read them.
type Timetable struct {
	Venue   Venue
	Kind    string          // "Mass", "Friday prayers", "Opening hours"
	Lines   []TimetableLine // in reading order
	Since   string          // "From Friday 20 November 2026", if the source says
	Notes   []string        // notices copied from the page ("Christmas Fair: coming soon")
	Source  string          // the page the times come from
	Checked time.Time       // last successful read of that page
	Manual  bool            // typed in by hand; the page is watched for changes
}

type TimetableLine struct {
	Days  string // "Monday to Friday", "Saturday"
	Times string // "9:00", "9:00 · 17:30 (Vigil)"
}

// TimetableSource is a Source that also has a timetable to show.
type TimetableSource interface {
	Source
	Timetable() (Timetable, bool)
}

// weekly is a recurring time: a weekday and a clock time.
type weekly struct {
	Day   time.Weekday
	H, M  int
	Label string // shown with the time, e.g. "Vigil"
}

// occurrences turns weekly times into events from today for RegularDays.
func occurrences(v Venue, title, category, link string, times []weekly, from, now time.Time) []Event {
	today := StartOfDay(now)
	if from.Before(today) {
		from = today
	}
	var out []Event
	for d := 0; d < RegularDays; d++ {
		day := today.AddDate(0, 0, d)
		if day.Before(StartOfDay(from)) {
			continue
		}
		for _, w := range times {
			if day.Weekday() != w.Day {
				continue
			}
			e := Event{Venue: v, Title: title, Start: At(day, w.H, w.M), Category: category, URL: link, Regular: true}
			if w.Label != "" {
				e.Subtitle = w.Label
			}
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start.Before(out[j].Start) })
	return out
}

// ── Islamic Foundation of Ireland: Friday prayers ─────────────────────────

// IslamicFoundation finds the newest "Friday prayers" post on the news page
// (its address changes every season) and reads the start date and the khutba
// times from it.
type IslamicFoundation struct {
	mu sync.Mutex
	tt Timetable
	ok bool
}

func NewIslamicFoundation() *IslamicFoundation { return &IslamicFoundation{} }

const ifiNews = "https://islamicfoundation.ie/news/"

func (s *IslamicFoundation) Venue() Venue {
	v := dirVenue("islamic-foundation")
	v.URL = ifiNews
	return v
}

func (s *IslamicFoundation) Timetable() (Timetable, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tt, s.ok
}

var ifiPostWords = regexp.MustCompile(`(?i)friday prayers|jumu'?ah|jummah`)

// ifiLatestPost returns the newest Friday-prayers post linked from the news page.
// The page lists posts newest first.
func ifiLatestPost(body []byte) (string, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return "", err
	}
	base, _ := url.Parse(ifiNews)
	for _, a := range all(doc, "a") {
		h := attr(a, "href")
		if !strings.Contains(h, "/news/") || !ifiPostWords.MatchString(text(a)+" "+h) {
			continue
		}
		if strings.Contains(strings.ToLower(text(a)+h), "eid") {
			continue
		}
		u, err := base.Parse(h)
		if err != nil {
			continue
		}
		return u.String(), nil
	}
	return "", errors.New("islamic-foundation: no Friday prayers post on the news page")
}

var (
	ifiFrom  = regexp.MustCompile(`(?i)from\s+(?:friday\s+)?(\d{1,2})/(\d{1,2})/(\d{4})`)
	ifiTimes = regexp.MustCompile(`(?i)khutba[^0-9]{0,30}(\d{1,2})[:.](\d{2})\s*([ap])\.?\s*m`)
)

// ifiParsePost reads the start date and khutba times from a post's text.
func ifiParsePost(body []byte) (from time.Time, times []weekly, err error) {
	doc, err := parseHTML(body)
	if err != nil {
		return from, nil, err
	}
	t := text(doc)
	if m := ifiFrom.FindStringSubmatch(t); m != nil {
		d, _ := strconv.Atoi(m[1])
		mo, _ := strconv.Atoi(m[2])
		y, _ := strconv.Atoi(m[3])
		from = time.Date(y, time.Month(mo), d, 0, 0, 0, 0, Dublin)
	}
	seen := map[string]bool{}
	for _, m := range ifiTimes.FindAllStringSubmatch(t, -1) {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		if strings.EqualFold(m[3], "p") && h < 12 {
			h += 12
		}
		k := fmt.Sprintf("%02d:%02d", h, mi)
		if seen[k] {
			continue
		}
		seen[k] = true
		label := "Khutba " + k
		times = append(times, weekly{Day: time.Friday, H: h, M: mi, Label: label})
	}
	if len(times) == 0 {
		return from, nil, errors.New("islamic-foundation: no khutba times in the Friday prayers post")
	}
	return from, times, nil
}

func (s *IslamicFoundation) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	news, err := get(ctx, client, ifiNews)
	if err != nil {
		return nil, err
	}
	post, err := ifiLatestPost(news)
	if err != nil {
		return nil, err
	}
	body, err := get(ctx, client, post)
	if err != nil {
		return nil, err
	}
	return s.build(body, post, now)
}

func (s *IslamicFoundation) build(body []byte, post string, now time.Time) ([]Event, error) {
	from, times, err := ifiParsePost(body)
	if err != nil {
		return nil, err
	}
	v := s.Venue()
	tt := Timetable{Venue: v, Kind: "Friday prayers", Source: post, Checked: now}
	var ts []string
	for _, w := range times {
		ts = append(ts, fmt.Sprintf("%d:%02d", w.H, w.M))
	}
	tt.Lines = []TimetableLine{{Days: "Friday (Jumu'ah)", Times: "Khutba " + strings.Join(ts, " and ")}}
	if !from.IsZero() {
		tt.Since = "From " + from.Format("Monday 2 January 2006")
	}
	s.mu.Lock()
	s.tt, s.ok = tt, true
	s.mu.Unlock()
	return occurrences(v, "Jumu'ah (Friday prayers)", "Friday prayers", post, times, from, now), nil
}

// ── St Agnes' Parish, Crumlin: masses ─────────────────────────────────────

// StAgnes lists the parish's regular masses. The page writes them as prose,
// so the times are typed in here and the page is watched: if the standard
// paragraph changes, the source reports an error (shown on the venues page)
// until the times below are checked and the fingerprint updated. Notices
// above the paragraph (feast days, Christmas) are passed on as they are.
type StAgnes struct {
	mu sync.Mutex
	tt Timetable
	ok bool
}

func NewStAgnes() *StAgnes { return &StAgnes{} }

const stAgnesPage = "https://www.crumlinparish.ie/home-page-tabs/mass-times/"

// stAgnesStandard is the paragraph the times below were typed in from
// (normalised: lower case, single spaces). Update both together.
const stAgnesStandard = "mass times are as follows: monday to friday 9am mass only. saturday 9am and vigil masses at 5.30pm. sunday 9.30am, 11.00am and 12.30pm. there is no sunday evening mass."

var stAgnesTimes = []weekly{
	{Day: time.Monday, H: 9}, {Day: time.Tuesday, H: 9}, {Day: time.Wednesday, H: 9},
	{Day: time.Thursday, H: 9}, {Day: time.Friday, H: 9},
	{Day: time.Saturday, H: 9}, {Day: time.Saturday, H: 17, M: 30, Label: "Vigil"},
	{Day: time.Sunday, H: 9, M: 30}, {Day: time.Sunday, H: 11}, {Day: time.Sunday, H: 12, M: 30},
}

func (s *StAgnes) Venue() Venue {
	v := dirVenue("st-agnes-crumlin")
	v.URL = stAgnesPage
	return v
}

func (s *StAgnes) Timetable() (Timetable, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tt, s.ok
}

func normSpace(s string) string {
	s = strings.NewReplacer(" ", " ", "–", "-", "—", "-", "’", "'").Replace(s)
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// stAgnesRead pulls the standard paragraph and any notices out of the page.
func stAgnesRead(body []byte) (standard string, notices []string, err error) {
	doc, err := parseHTML(body)
	if err != nil {
		return "", nil, err
	}
	var lines []string
	for _, p := range all(doc, "p") {
		if t := strings.Join(strings.Fields(text(p)), " "); t != "" {
			lines = append(lines, t)
		}
	}
	for i, l := range lines {
		n := normSpace(l)
		if !strings.HasPrefix(n, "mass times are as follows") {
			continue
		}
		// The standard paragraph runs on about opening hours; keep up to the
		// "no Sunday evening mass" sentence, which ends the times.
		if j := strings.Index(n, "there is no sunday evening mass."); j >= 0 {
			n = n[:j+len("there is no sunday evening mass.")]
		}
		standard = n
		// Notices are the paragraphs before it, minus the prayer line.
		for _, prev := range lines[:i] {
			if strings.HasPrefix(prev, "“") || strings.HasPrefix(prev, "\"") {
				continue
			}
			notices = append(notices, prev)
		}
		return standard, notices, nil
	}
	return "", nil, errors.New("st-agnes-crumlin: no 'Mass times are as follows' paragraph on the page")
}

var noticeDate = regexp.MustCompile(`(?i)\b(\d{1,2})(?:st|nd|rd|th)?\s+(january|february|march|april|may|june|july|august|september|october|november|december)\b`)

// currentNotices drops notices whose dates have all gone by ("Tuesday 8th
// December" read on the 12th). Notices with no date are kept.
func currentNotices(notes []string, now time.Time) []string {
	today := StartOfDay(now)
	var out []string
	for _, n := range notes {
		ms := noticeDate.FindAllStringSubmatch(n, -1)
		keep := len(ms) == 0
		for _, m := range ms {
			d, _, ok := ParseDateRange(m[1]+" "+m[2], now)
			if !ok {
				keep = true
				break
			}
			// ParseDateRange rolls dates more than a few months back into next
			// year; a notice is about the near past or future, so treat a date
			// over 300 days ahead as last year's.
			if d.After(today.AddDate(0, 0, 300)) {
				d = d.AddDate(-1, 0, 0)
			}
			if !d.Before(today) {
				keep = true
				break
			}
		}
		if keep {
			out = append(out, n)
		}
	}
	return out
}

func (s *StAgnes) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, stAgnesPage)
	if err != nil {
		return nil, err
	}
	return s.build(body, now)
}

func (s *StAgnes) build(body []byte, now time.Time) ([]Event, error) {
	standard, notices, err := stAgnesRead(body)
	if err != nil {
		return nil, err
	}
	if standard != stAgnesStandard {
		sum := sha256.Sum256([]byte(standard))
		return nil, fmt.Errorf("st-agnes-crumlin: the mass times paragraph changed (now %q, fingerprint %s); check the times in regulars.go",
			standard, hex.EncodeToString(sum[:4]))
	}
	v := s.Venue()
	tt := Timetable{Venue: v, Kind: "Mass", Source: stAgnesPage, Checked: now, Manual: true, Notes: currentNotices(notices, now),
		Lines: []TimetableLine{
			{Days: "Monday to Friday", Times: "9:00"},
			{Days: "Saturday", Times: "9:00 · 17:30 Vigil"},
			{Days: "Sunday", Times: "9:30 · 11:00 · 12:30"},
		}}
	s.mu.Lock()
	s.tt, s.ok = tt, true
	s.mu.Unlock()
	return occurrences(v, "Mass", "Mass", stAgnesPage, stAgnesTimes, time.Time{}, now), nil
}

// ── Transport Club, Crumlin: opening hours ────────────────────────────────

// TransportClub reads the club's opening hours and "Upcoming Events" notes.
// Its dated gigs are only in poster images, which this doesn't read.
type TransportClub struct {
	mu sync.Mutex
	tt Timetable
	ok bool
}

func NewTransportClub() *TransportClub { return &TransportClub{} }

const transportClubSite = "https://www.transportclubcrumlin.com"

func (s *TransportClub) Venue() Venue {
	v := dirVenue("transport-club-crumlin")
	v.URL = transportClubSite
	return v
}

func (s *TransportClub) Timetable() (Timetable, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tt, s.ok
}

var tcHours = regexp.MustCompile(`(?i)^((?:mon|tue|wed|thu|fri|sat|sun)[a-z]*(?:\s*-\s*(?:mon|tue|wed|thu|fri|sat|sun)[a-z]*)?)\s+(\d{1,2}:\d{2}\s*[ap]m)\s*[—–-]+\s*(\d{1,2}:\d{2}\s*[ap]m)$`)

func tcClock(s string) string {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	t, err := time.Parse("3:04PM", s)
	if err != nil {
		return s
	}
	return t.Format("15:04")
}

func (s *TransportClub) Fetch(ctx context.Context, client *http.Client, now time.Time) ([]Event, error) {
	body, err := get(ctx, client, transportClubSite)
	if err != nil {
		return nil, err
	}
	return s.build(body, now)
}

func (s *TransportClub) build(body []byte, now time.Time) ([]Event, error) {
	doc, err := parseHTML(body)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, n := range all(doc, "p,h1,h2,h3,h4") {
		if t := strings.Join(strings.Fields(strings.ReplaceAll(text(n), "\u200b", "")), " "); t != "" {
			lines = append(lines, t)
		}
	}
	tt := Timetable{Venue: s.Venue(), Kind: "Opening hours", Source: transportClubSite, Checked: now}
	seen := map[string]bool{}
	for _, l := range lines {
		if m := tcHours.FindStringSubmatch(l); m != nil && !seen[m[1]] {
			seen[m[1]] = true
			days := strings.Join(strings.Fields(strings.ReplaceAll(m[1], "-", " to ")), " ")
			tt.Lines = append(tt.Lines, TimetableLine{Days: days, Times: tcClock(m[2]) + " – " + tcClock(m[3])})
		}
	}
	if len(tt.Lines) == 0 {
		return nil, errors.New("transport-club-crumlin: no opening hours found on the page")
	}
	// "Upcoming Events" notes: a short title followed by "Coming Soon!" etc.
	for i, l := range lines {
		if strings.EqualFold(strings.Trim(l, "! "), "coming soon") && i > 0 {
			tt.Notes = append(tt.Notes, lines[i-1]+": coming soon")
		}
	}
	s.mu.Lock()
	s.tt, s.ok = tt, true
	s.mu.Unlock()
	return nil, nil
}

// Timetables returns the timetables of every source that has one, in source order.
func (c *Cache) Timetables() []Timetable {
	var out []Timetable
	for _, s := range c.sources {
		if ts, ok := s.(TimetableSource); ok {
			if tt, ok := ts.Timetable(); ok {
				out = append(out, tt)
			}
		}
	}
	return out
}
