# knolhash — Claude context

## What this project is

A **Go web app** that serves two things:
1. A flashcard/spaced-repetition system (the original product — not touched recently)
2. A **World Cup 2026 sweepstake leaderboard** at `/worldcup` — the active work

The sweepstake has 18 entries (real people), each with 4 national teams. Points are scored golf-style (lower = better). Data is scraped from Wikipedia every 15 minutes.

## Running locally

```bash
go run ./cmd/knolhash
# → http://localhost:8080/worldcup
```

Requires `knolhash.db` (SQLite). The worldcup route works without it since data comes from Wikipedia, not the DB.

## World Cup scoring rules

Golf scoring — lower total points wins. See `worldcup-rules.md` for the full table.

| Placement | Points |
|---|---|
| Champion | 1 |
| Runner-up | 2 |
| 3rd place | 3 |
| 4th place | 4 |
| QF loser | 6 |
| R16 loser | 12 |
| R32 loser | 25 |
| 3rd-place group rank 9–12 (eliminated) | 33–36 |
| 4th in group | 42 |

3rd-place teams that advance to the R32 get a bonus: `PlacementPoints + ThirdPlaceGroupBonus(rank)` where rank 1–8 adds 1–8 pts.

**While teams are still active**, estimated points are used as a floor:
- 1st/2nd/3rd in group → ~25pts
- 4th in group → ~42pts

`~` prefix means provisional/estimated throughout the UI.

**Provisional vs definitive elimination:**
- A team is `Provisional=true` when the 3rd-place ranking table has fewer than 12 resolved teams (not all groups done). These show `~Out` and `~Xpts`.
- Fully eliminated teams (FinalPlace set, Provisional=false) show `Out` and no `~`.

## Key files

| File | Purpose |
|---|---|
| `internal/worldcup/entries.go` | All 18 entries, `TeamState` struct, team name mapping |
| `internal/worldcup/scraper.go` | Wikipedia scraper — group tables, 3rd-place rankings, footballbox match parser |
| `internal/worldcup/scoring.go` | `ScoreEntry`, `ScoreAll`, `PlacementPoints`, `EstimatedGroupPoints`, prize calcs |
| `internal/web/worldcup.go` | Main leaderboard handler + entry page handler (`/worldcup/entry/<slug>`) |
| `internal/web/server.go` | Template funcs: `teamClass`, `flagClass`, `teamPosLabel`, `teamPts`, `entrySlug`, `isEntryTeam`, match entry helpers |
| `internal/web/templates/worldcup.html` | Main leaderboard page |
| `internal/web/templates/worldcup_entry.html` | Personal entry page |
| `cmd/knolhash/main.go` | Entry point — has `_ "time/tzdata"` import for Alpine Docker timezone fix |
| `worldcup-rules.md` | Human-readable rules doc for the sweepstake |

## What's been built (current state as of 14 Jun 2026)

### Main leaderboard (`/worldcup`)
- Hero banner with pot size (€90)
- Upcoming + recent match cards with kickoff times in Irish time (Europe/Dublin)
- 4 prize tables: Least Points, Most Points, Most Goals, World Cup Winner
- Per-entry breakdown grid (18 cards, 2-col) — each shows all 4 teams with pos/goals/pts
- Flag emoji treatment: half-greyscale for provisional out, full greyscale for definitive out (no strikethrough)
- Entry names are links to personal pages

### Personal entry page (`/worldcup/entry/<slug>`)
- URL slug = lowercase + hyphens (e.g. `kevin-2`, `paul-football-friends`)
- Hero: rank of 18, total pts, goals
- 2×2 team cards (compact: pos / goals / pts)
- Unified upcoming fixtures list in chronological order — entry's teams shown in bold dark
- Prize standings table with rank and gap to leader in each category

### Scraper
- Parses Wikipedia's group wikitables for standings
- Parses `div.footballbox` elements for match data + kickoff times with UTC offsets
- Parses "Ranking of third-placed teams" wikitable (identified by "Grp" column)
- Sets `Provisional=true` on 3rd-place ranked teams when fewer than 12 groups have finished

### Known behaviour
- Teams with `ThirdPlaceGroupRank > 0` and `FinalPlace == 0` (advancing 3rd-place teams still in tournament) use `EstimatedGroupPoints` (25pts) as their floor — the rank bonus only applies post-elimination
- 4th-place teams with `Played == 3` get `FinalPlace = 40` (representative 37–48 value, scores 42pts)
- Prizes: Least Points = €5 + 50% variable pool; Overall Winner = 50% variable pool; Most Points = €5; Most Goals = €5

## Docker / deployment

Uses Alpine + `Dockerfile`. The `_ "time/tzdata"` blank import in `main.go` embeds the timezone DB — without it, `time.LoadLocation("Europe/Dublin")` silently returns UTC on Alpine.

## Prizes (20 entries × €5 = €100 pot)
- **Least Points** (best): €5 + 42.50 = €47.50
- **Overall Winner** (champion's entry): €42.50
- **Most Points** (worst): €5
- **Most Goals**: €5

## Amárach (`/amarach`) — Dublin events guide

Upcoming events from Dublin venues, one parser per venue (`internal/amarach`).
"Amárach" is Irish for "tomorrow".

- `Source` interface per venue; `DefaultSources()` lists the live ones.
- `Cache` refreshes every 6 h (sources that failed are retried every 30 min; `get` retries a
  429/503 once after `Retry-After` or 15 s, same User-Agent), keeps a source's last good events when a fetch fails,
  and reports per-source status (shown in the page footer so broken parsers are visible).
- Live venues (see `DefaultSources()`): Tallaght Stadium, The Academy, Christ Church,
  Vicar Street, 3Olympia, Bord Gáis, Gaiety, National Stadium, Button Factory
  (Squarespace JSON, reusable for any Squarespace site), Whelan's (3 month pages),
  Workman's, Abbey, Gate, Sugar Club, Cobblestone (Squarespace), and via the
  Ticketsolve XML feed: Smock Alley, Draíocht, The Ark, Mill Theatre, Project Arts Centre (`SkipVenues` drops
  off-site venues in its feed), National
  Gallery. The Grand Social via `WixEvents` (Wix Events app JSON in the warmup data; first
  page only, ~18 events). INDEX via `JSONLDEvents` (`jsonld.go`: schema.org Event objects in a page's
  ld+json blocks, anywhere in the tree; reusable, but check the dates are current: the Bowery's are
  from 2018). 3Arena: its `/search/events` JSON (`limit=200`), with show-type filters giving categories.
  NCH: server-rendered month calendar pages. Opium: admin-ajax month lists. Fibber Magee's: the events
  page's own search form, 5 days per request. Sound House: homepage links + each event page (its
  events ajax answers 403). Leinster Rugby (`leinster.go`, NOT live: the site answers our server with HTTP 202, a bot
  challenge, though a home connection gets 200): home fixtures from the men's list, ground from each
  match page's `venue_vocab`; Laya Arena (RDS Arena) games stay under the `leinster-rugby` row, Aviva/
  Croke games are filed under those venues (a source may emit events for other directory venues; the
  web layer groups by `e.Venue.Slug`). 3Olympia categories come from its own filter endpoint
  (`search/events/P0?announced=&category=N`). Vicar Street publishes no categories at all, so its
  comedians fall into music: a known gap. Laughter Lounge via `ShopifyShows` (`shopify.go`: Shopify's public
  `/products.json`, one product per show date, date in the title; its HTML pages answer 429). IFI
  (`ifi.go`): one `/whats-on?date=` page per day, 7 days, each screening an event (repeats fold). The Helix via `WixRepeater` (`wix.go`: reads a Wix repeater from the page's
  `wix-warmup-data` JSON, finding fields by content, never by generated component ids;
  reusable for other Wix listings). Card-list sites use `cardSource` in `theatres.go`.
- Before writing a scraper, check whether the box office is Ticketsolve
  (`https://<box>.ticketsolve.com/shows.xml`) or the site is Squarespace
  (`<collection>?format=json`): both give exact times with no HTML parsing.
  Ticketsolve shows with more than 20 performances collapse into one run.
- Parsers: Shamrock Rovers fixtures iCal (home games only), The Academy via the
  venueCloud API its site uses (`venueCloudId=21`; the page's `__NEXT_DATA__` is stale),
  Christ Church Cathedral via the WordPress Events Calendar REST API (routine
  Worship/Visit-only items dropped).
- `Store` (`data/amarach.db`, next to the main DB) records each event's first-seen time.
  A venue's first successful fetch is a baseline and never counts as new. Event id =
  venue + start + title. Also warm-starts the cache after a restart.
- Routes: `/amarach` (all, "New" badge = first seen in 7 days), `/amarach/new` (last 7
  days; `venue`/`group` filters like the main page), `?since=day` (since start of yesterday), `?day=YYYY-MM-DD` (one day's issue),
  `/amarach/daily.xml` (Atom daily newsletter, complete days only, last 14).
- Personal feeds (`internal/web/amarach_feeds.go`): a feed is a filter in the URL, no accounts.
  `feedFilter` = `group`, `venue`, `q` (keywords, any of them) and `size=big`, each a comma list
  (repeated params from a plain form work too). Parts AND, values OR. Unknown venue slugs are kept so they
  match nothing (never widen to everything). The same filter drives `/amarach/new` (shows "Your feed: …" and
  hides the single-venue menu when it isn't one group/venue), `/amarach/feed.xml` (Atom, one entry per
  newly announced event, last 30 days, newest first), `/amarach/feed.ics` (calendar subscription of
  upcoming matches; links become `webcal:` in JS) and `/amarach/new.json?after=<unix>` (count).
  `/amarach/new?after=<unix>` = "New since your last visit". `/amarach/follow`: suggested feeds
  (`suggestedFeeds`) + a builder whose "Near me" ticks venues within N km in the browser (the position
  never leaves it). The browser keeps `amarach-follow` (the feed query, `all` = everything) and
  `amarach-last` (last visit) in localStorage; the main page banner asks new.json for the count.
  In templates build these links with `withQ path query`: interpolating after `?` makes html/template
  escape the `=`.
- Main listing pages itself (~300 rows, `pageDays`, `?from=YYYY-MM-DD` for later dates).
- `tidyTimes` (cache.go) fixes times venues get wrong: 05:00-09:59 at music venues → pm; 00:00 outside
  music venues → all day. `tidyTitle` (display only, so event ids don't change) collapses spaces and
  drops stray wrapping quotes.
- Venues: `internal/amarach/directory.tsv` (embedded) lists every known venue with tier,
  approximate lat/lng and notes; each Source's `Venue()` comes from it via `dirVenue(slug)`
  (a test fails if a source has no row). Coordinates were checked in Dec 2026 against Wikipedia/Wikidata, the
  venue's own site, and by eye on zoomed OSM tiles (the label must sit under the pin; no Overpass/
  Nominatim queries). Still approximate: Sound House (Eden Quay), Transport Club (129a Rutland Ave, unlabelled building),
  Bello Bar, The Complex, Sugar Club. Venue sites' own map pins are
  sometimes car parks (Convention Centre, EPIC, Chester Beatty), so don't trust them alone. It drives `/amarach/venues` (coverage + health:
  last OK read, errors, added in last hour/day/week) and `/amarach/map` (Leaflet + OSM tiles).
- Adding a venue: write `internal/amarach/<venue>.go` (Source), add it to `DefaultSources()`,
  save a page snapshot in testdata and a test. Helpers: `dom.go` (tiny selectors over
  x/net/html), `ParseDateRange`/`ParseClock` in `dates.go` for free-text dates, `Event.Until`
  for multi-day runs. Don't add deps that raise go.mod's `go` line: the Dockerfile is Go 1.25.
- Main page defaults to everything (`when=all`, the user prefers it); filters `when` (today/weekend/2w/month/all),
  `group` (music/stage/sport/faith/culture) and `venue`. Groups are per event (`eventGroup` in
  `internal/web/amarach_group.go`): the venue's own category first, then title words (whole
  words only), then the venue's usual group (`venueGroups` overrides mixed venues such as the
  National Stadium). Never group by venue kind alone.
- Amárach pages are gzipped in-app (`internal/web/gzip.go`): the full listing is ~700 KB of HTML
  and Caddy does not compress. A chosen `venue` overrides `group` everywhere.
- Display layer `internal/web/amarach_view.go`: `buildDays` folds repeat performances
  of a show on one day into one row ("Also 19:30"), marks started/sold-out rows;
  `niceTitle` (template `nice`) calms ALL-CAPS titles at display time only;
  `/amarach/event.ics?id=<EventID>` is the per-event "add to calendar" file.
- Map (`/amarach/map`): the server sends every venue with its next month of events as
  compact JSON (dates as YYYY-MM-DD strings) plus the when-windows; the browser does
  filtering (when/group, kept in the URL), clustering, the side list and "Near me"
  (geolocation stays in the browser). Tiles: tile.openstreetmap.org (CARTO now needs a
  key), desaturated with CSS.
- Regulars (`regulars.go`, `/amarach/regulars`): recurring timetables turned into 14
  days of `Event{Regular: true}` (saved as baseline, so never "new"; left out of counts,
  map numbers and the New page) plus a `Timetable` for the Regulars page. Shown as one
  compact "Regulars" line per day. Islamic Foundation: newest Friday-prayers post found
  on the news page, khutba times regexed. St Agnes' Crumlin: masses typed in by hand
  (`stAgnesTimes`), the page's standard paragraph is compared with `stAgnesStandard`
  and the source errors if it changes; dated notices are shown until their dates pass.
  Transport Club: opening hours and "coming soon" notes (its gigs are only in poster
  images, which need an LLM: not done).
- Tests use saved feed snapshots in `internal/amarach/testdata`.
- Look (researched against Barbican, Sydney Opera House, Luma, Shotgun): a flat electric-blue
  top bar (`--blue #2433ff`) with the lowercase wordmark and sections; a big two-tone page
  headline on white that says what you're looking at ("What's on in Dublin / this weekend")
  plus a live line; Archivo (self-hosted variable font, `static/fonts/archivo.woff2`, OFL) for
  display type, system sans for UI. Hot pink `--pop` only for "New" and the live dot. All
  colours are CSS variables in `amarach_top` (map pins read `--g-*`). No gradients. Light
  only: the user does not want dark mode.
- Venue survey + ease ranking: `amarach/venues-ranked.tsv` (regenerate with
  `amarach/survey.py` then `amarach/rank.py`). Tier A = structured feed … E = blocked.
- Fetch with one honest User-Agent (`amarach.UserAgent`); never rotate identities to
  get past a site that refuses.
