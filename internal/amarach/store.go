package amarach

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// Store remembers every event we have seen and when we first saw it, so the
// page can show what is new since yesterday or last week, and so the page has
// data straight after a restart.
//
// The first successful fetch of a venue is a baseline: those events are
// recorded but never reported as new, otherwise adding a venue would announce
// its whole calendar.
type Store struct{ db *sql.DB }

const storeSchema = `
CREATE TABLE IF NOT EXISTS events (
    id         TEXT PRIMARY KEY,  -- EventID: venue + start + title
    venue      TEXT NOT NULL,     -- venue slug
    start      INTEGER NOT NULL,  -- unix seconds
    data       TEXT NOT NULL,     -- the Event as JSON, refreshed on every sighting
    first_seen INTEGER NOT NULL,
    last_seen  INTEGER NOT NULL,
    baseline   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS events_first_seen ON events(first_seen);
CREATE INDEX IF NOT EXISTS events_venue_last_seen ON events(venue, last_seen);
CREATE TABLE IF NOT EXISTS sources (
    slug     TEXT PRIMARY KEY,
    first_ok INTEGER NOT NULL
);`

func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; reads are tiny
	if _, err := db.Exec(storeSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("amarach store schema: %w", err)
	}
	// Added after the first deploy: last day of a multi-day run (0 = single date).
	if _, err := db.Exec(`ALTER TABLE events ADD COLUMN until_ts INTEGER NOT NULL DEFAULT 0`); err != nil &&
		!strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("amarach store migration: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// EventID identifies an event across fetches. If a venue changes an event's
// title or start time it becomes a new event, which is usually right: a moved
// gig is news.
func EventID(e Event) string {
	h := sha256.Sum256([]byte(e.Venue.Slug + "|" + e.Start.UTC().Format(time.RFC3339) + "|" + strings.ToLower(strings.TrimSpace(e.Title))))
	return hex.EncodeToString(h[:8])
}

// Record saves one successful fetch of a venue at time now.
func (s *Store) Record(venue string, events []Event, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	baseline := 0
	res, err := tx.Exec(`INSERT INTO sources(slug, first_ok) VALUES(?, ?) ON CONFLICT(slug) DO NOTHING`, venue, now.Unix())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 1 {
		baseline = 1 // first time this venue has answered
	}

	stmt, err := tx.Prepare(`INSERT INTO events(id, venue, start, data, first_seen, last_seen, baseline, until_ts)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET data = excluded.data, last_seen = excluded.last_seen, until_ts = excluded.until_ts`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, e := range events {
		data, err := json.Marshal(e)
		if err != nil {
			return err
		}
		var until int64
		if !e.Until.IsZero() {
			until = e.Until.Unix()
		}
		b := baseline
		if e.Regular {
			b = 1 // a recurring time coming into range is not news
		}
		if _, err := stmt.Exec(EventID(e), venue, e.Start.Unix(), string(data), now.Unix(), now.Unix(), b, until); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Latest returns, per venue, the events from that venue's most recent
// successful fetch. Used to fill the cache on startup.
func (s *Store) Latest() (map[string][]Event, error) {
	rows, err := s.db.Query(`SELECT e.venue, e.data, e.first_seen, e.baseline FROM events e
		JOIN (SELECT venue, MAX(last_seen) AS ls FROM events GROUP BY venue) m
		  ON e.venue = m.venue AND e.last_seen = m.ls
		ORDER BY e.start`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]Event{}
	for rows.Next() {
		var venue string
		e, err := scanEvent(rows, &venue)
		if err != nil {
			return nil, err
		}
		out[venue] = append(out[venue], e)
	}
	return out, rows.Err()
}

// Added returns events first seen in [from, to) that still start at or after
// notBefore, soonest first. Baseline events are never included.
func (s *Store) Added(from, to, notBefore time.Time) ([]Event, error) {
	rows, err := s.db.Query(`SELECT venue, data, first_seen, baseline FROM events
		WHERE baseline = 0 AND first_seen >= ? AND first_seen < ? AND (start >= ? OR until_ts >= ?)
		ORDER BY start, venue`, from.Unix(), to.Unix(), notBefore.Unix(), notBefore.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var venue string
		e, err := scanEvent(rows, &venue)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

type scanner interface{ Scan(...any) error }

func scanEvent(r scanner, venue *string) (Event, error) {
	var data string
	var firstSeen int64
	var baseline int
	if err := r.Scan(venue, &data, &firstSeen, &baseline); err != nil {
		return Event{}, err
	}
	var e Event
	if err := json.Unmarshal([]byte(data), &e); err != nil {
		return Event{}, err
	}
	e.Start = e.Start.In(Dublin)
	if baseline == 0 {
		e.FirstSeen = time.Unix(firstSeen, 0).In(Dublin)
	}
	return e, nil
}

// AddedCounts says how many still-current events each venue added in the last
// hour, day and week (baseline fetches excluded).
type AddedCounts struct{ Hour, Day, Week int }

func (s *Store) AddedCounts(now time.Time) (map[string]AddedCounts, error) {
	today := StartOfDay(now).Unix()
	rows, err := s.db.Query(`SELECT venue,
			SUM(first_seen >= ?), SUM(first_seen >= ?), SUM(first_seen >= ?)
		FROM events
		WHERE baseline = 0 AND first_seen >= ? AND (start >= ? OR until_ts >= ?)
		GROUP BY venue`,
		now.Add(-time.Hour).Unix(), now.Add(-24*time.Hour).Unix(), now.Add(-7*24*time.Hour).Unix(),
		now.Add(-7*24*time.Hour).Unix(), today, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]AddedCounts{}
	for rows.Next() {
		var venue string
		var c AddedCounts
		if err := rows.Scan(&venue, &c.Hour, &c.Day, &c.Week); err != nil {
			return nil, err
		}
		out[venue] = c
	}
	return out, rows.Err()
}
