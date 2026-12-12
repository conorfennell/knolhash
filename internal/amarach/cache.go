package amarach

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"
)

// RefreshInterval is how often every source is re-read. Venue listings change
// a few times a week at most.
const RefreshInterval = 6 * time.Hour

// RetryInterval is how often sources whose last fetch failed are tried again
// between full refreshes.
const RetryInterval = 30 * time.Minute

// SourceStatus is the outcome of the last fetch of one source, shown on the
// page so a broken parser is visible rather than silently empty.
type SourceStatus struct {
	Venue   Venue
	Events  int
	LastOK  time.Time // zero until the first success
	LastTry time.Time
	Err     string // last error, "" if the last fetch worked
}

// Cache holds the latest events from every source. On a failed fetch it keeps
// that source's last good events.
type Cache struct {
	sources []Source
	client  *http.Client
	store   *Store // optional: first-seen history and warm start

	mu     sync.RWMutex
	events map[string][]Event // by venue slug
	status map[string]SourceStatus
}

// Seed sets a venue's events directly, without fetching (tests and tools).
func (c *Cache) Seed(slug string, events []Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.events[slug] = events
}

func NewCache(sources []Source) *Cache {
	return &Cache{
		sources: sources,
		client:  &http.Client{Timeout: 30 * time.Second},
		events:  map[string][]Event{},
		status:  map[string]SourceStatus{},
	}
}

// WithStore attaches a Store: fetches are recorded in it, events carry their
// first-seen time, and the cache starts from the last saved fetch.
func (c *Cache) WithStore(st *Store) *Cache {
	c.store = st
	if latest, err := st.Latest(); err != nil {
		slog.Warn("amarach: loading saved events", "error", err)
	} else {
		live := map[string]bool{}
		for _, s := range c.sources {
			live[s.Venue().Slug] = true
		}
		c.mu.Lock()
		for venue, evs := range latest {
			// A venue whose source was taken out stays out after a restart.
			if len(c.sources) == 0 || live[venue] {
				c.events[venue] = evs
			}
		}
		c.mu.Unlock()
		slog.Info("amarach: loaded saved events", "venues", len(latest))
	}
	return c
}

// Start fetches every source now (in the background, so startup isn't held
// up by slow sites), then every RefreshInterval, retrying failed ones every
// RetryInterval in between.
func (c *Cache) Start() {
	go func() {
		c.Refresh(context.Background())
		last := time.Now()
		t := time.NewTicker(RetryInterval)
		defer t.Stop()
		for range t.C {
			if time.Since(last) >= RefreshInterval-time.Minute {
				c.Refresh(context.Background())
				last = time.Now()
			} else {
				c.RetryFailed(context.Background())
			}
		}
	}()
	slog.Info("amarach: background refresh started", "interval", RefreshInterval, "sources", len(c.sources))
}

// Refresh fetches every source, one at a time.
func (c *Cache) Refresh(ctx context.Context) {
	for _, s := range c.sources {
		c.fetch(ctx, s)
	}
}

// RetryFailed fetches only the sources whose last fetch failed.
func (c *Cache) RetryFailed(ctx context.Context) {
	for _, s := range c.sources {
		c.mu.Lock()
		failed := c.status[s.Venue().Slug].Err != ""
		c.mu.Unlock()
		if failed {
			c.fetch(ctx, s)
		}
	}
}

func (c *Cache) fetch(ctx context.Context, s Source) {
	v := s.Venue()
	now := time.Now()
	evs, err := s.Fetch(ctx, c.client, now)
	if err == nil {
		evs = tidyTimes(evs)
	}
	if err == nil && c.store != nil {
		evs = c.record(v.Slug, evs, now)
	}

	c.mu.Lock()
	st := c.status[v.Slug]
	st.Venue, st.LastTry = v, now
	if err != nil {
		st.Err = err.Error()
		slog.Warn("amarach: fetch failed", "venue", v.Slug, "error", err)
	} else {
		st.Err, st.LastOK, st.Events = "", now, len(evs)
		c.events[v.Slug] = evs
		slog.Info("amarach: fetched", "venue", v.Slug, "events", len(evs))
	}
	c.status[v.Slug] = st
	c.mu.Unlock()
}

// record saves a fetch and returns the events with their first-seen times.
// If the store fails the fetched events are still used.
func (c *Cache) record(venue string, evs []Event, now time.Time) []Event {
	if len(evs) == 0 {
		return evs // nothing to save, and Latest would hand back the previous fetch
	}
	if err := c.store.Record(venue, evs, now); err != nil {
		slog.Warn("amarach: recording fetch", "venue", venue, "error", err)
		return evs
	}
	latest, err := c.store.Latest()
	if err != nil {
		slog.Warn("amarach: reloading events", "venue", venue, "error", err)
		return evs
	}
	return latest[venue]
}

// HasHistory reports whether "new since" queries are available.
func (c *Cache) HasHistory() bool { return c.store != nil }

// Added returns events first seen in [from, to) that start today or later.
func (c *Cache) Added(from, to, now time.Time) ([]Event, error) {
	if c.store == nil {
		return nil, nil
	}
	return c.store.Added(from, to, StartOfDay(now))
}

// AddedCounts reports per-venue additions in the last hour/day/week.
func (c *Cache) AddedCounts(now time.Time) map[string]AddedCounts {
	if c.store == nil {
		return nil
	}
	m, err := c.store.AddedCounts(now)
	if err != nil {
		slog.Warn("amarach: added counts", "error", err)
	}
	return m
}

// StartOfDay is midnight (Dublin) at the start of t's day.
func StartOfDay(t time.Time) time.Time {
	t = t.In(Dublin)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, Dublin)
}

// Upcoming returns all events starting from the beginning of today (Dublin),
// soonest first. Events from the last good fetch that have since started are
// kept for the rest of their day.
func (c *Cache) Upcoming(now time.Time) []Event {
	n := now.In(Dublin)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, Dublin)
	c.mu.RLock()
	defer c.mu.RUnlock()
	var out []Event
	for _, evs := range c.events {
		for _, e := range evs {
			if !e.Start.Before(today) || (!e.Until.IsZero() && !e.Until.Before(today)) {
				out = append(out, e)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Start.Equal(out[j].Start) {
			return out[i].Start.Before(out[j].Start)
		}
		return out[i].Venue.Name < out[j].Venue.Name
	})
	return out
}

// Status returns each source's last fetch outcome, in source order.
func (c *Cache) Status() []SourceStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]SourceStatus, 0, len(c.sources))
	for _, s := range c.sources {
		st, ok := c.status[s.Venue().Slug]
		if !ok {
			st = SourceStatus{Venue: s.Venue()}
		}
		out = append(out, st)
	}
	return out
}

// Day is the events of one calendar day.
type Day struct {
	Date   time.Time
	Label  string // "Today", "Amárach", or "Sat 19 Dec"
	Events []Event
	// Running holds runs that started before today and are still on (theatre
	// seasons, exhibitions). Only today has them; they are shown apart so they
	// don't bury tonight's one-off events.
	Running []Event
}

// GroupByDay splits time-sorted events into days, labelled relative to now.
func GroupByDay(events []Event, now time.Time) []Day {
	n := now.In(Dublin)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, Dublin)
	var days []Day
	// A run that is on today belongs to today, in its Running list.
	var ongoing, rest []Event
	tomorrow := today.AddDate(0, 0, 1)
	for _, e := range events {
		// Started before today, or a multi-day run that is on today.
		if e.Start.Before(today) || (e.Start.Before(tomorrow) && !e.Until.IsZero() && !e.Until.Before(tomorrow)) {
			ongoing = append(ongoing, e)
		} else {
			rest = append(rest, e)
		}
	}
	if len(ongoing) > 0 {
		sort.SliceStable(ongoing, func(i, j int) bool { return ongoing[i].Until.Before(ongoing[j].Until) }) // ending soonest first
		days = append(days, Day{Date: today, Label: dayLabel(today, today), Running: ongoing})
	}
	for _, e := range rest {
		s := e.Start.In(Dublin)
		d := time.Date(s.Year(), s.Month(), s.Day(), 0, 0, 0, 0, Dublin)
		if len(days) == 0 || !days[len(days)-1].Date.Equal(d) {
			days = append(days, Day{Date: d, Label: dayLabel(d, today)})
		}
		days[len(days)-1].Events = append(days[len(days)-1].Events, e)
	}
	return days
}

func dayLabel(d, today time.Time) string {
	switch {
	case d.Equal(today):
		return "Today"
	case d.Equal(today.AddDate(0, 0, 1)):
		return "Amárach"
	case d.Before(today.AddDate(0, 0, 7)):
		return d.Format("Monday 2 Jan")
	default:
		return d.Format("Mon 2 Jan 2006")
	}
}

// tidyTimes fixes start times that venues get wrong in their own listings:
// a gig at 7:30 in the morning is 19:30 typed without the pm, and a start of
// exactly midnight outside clubs means "time to be confirmed".
func tidyTimes(evs []Event) []Event {
	for i := range evs {
		e := &evs[i]
		if e.AllDay {
			continue
		}
		h, m := e.Start.Hour(), e.Start.Minute()
		switch {
		case e.Venue.Kind == "music" && h >= 5 && h <= 9:
			e.Start = e.Start.Add(12 * time.Hour)
		case h == 0 && m == 0 && e.Venue.Kind != "music":
			e.AllDay = true
		}
	}
	return evs
}
