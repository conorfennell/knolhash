package amarach

import (
	"strings"
	"testing"
	"time"
)

func TestEverySourceIsInTheDirectory(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range DefaultSources() {
		v := s.Venue() // panics if missing from directory.tsv
		if seen[v.Slug] {
			t.Errorf("two sources for %s", v.Slug)
		}
		seen[v.Slug] = true
		if v.Lat == 0 || v.Lng == 0 {
			t.Errorf("%s has no coordinates", v.Slug)
		}
	}
	slugs := map[string]bool{}
	for _, d := range Directory() {
		if slugs[d.Slug] {
			t.Errorf("duplicate directory slug %s", d.Slug)
		}
		slugs[d.Slug] = true
		if d.Lat < 53.2 || d.Lat > 53.5 || d.Lng < -6.5 || d.Lng > -6.0 {
			t.Errorf("%s coordinates %v,%v are not in Dublin", d.Slug, d.Lat, d.Lng)
		}
	}
	if len(slugs) < 50 {
		t.Errorf("directory has %d venues, want the full survey", len(slugs))
	}
}

func TestVicarStreet(t *testing.T) {
	evs, err := NewVicarStreet().parse(read(t, "vicar-street.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 100 {
		t.Fatalf("got %d shows, want the whole ?limit=0 listing", len(evs))
	}
	sold, tm := 0, 0
	for _, e := range evs {
		if e.Title == "" || e.Title == "Vicar Street" || strings.HasSuffix(e.Title, " ") {
			t.Errorf("bad title %q (venue/performer name leaking in?)", e.Title)
		}
		if e.Start.Before(snapshotNow) {
			t.Errorf("past show kept: %s", e.Title)
		}
		if e.SoldOut {
			sold++
		}
		if strings.Contains(e.URL, "ticketmaster.") {
			tm++
		}
	}
	if sold == 0 || tm < len(evs)/2 {
		t.Errorf("sold out %d, ticketmaster links %d of %d", sold, tm, len(evs))
	}
	if _, err := NewVicarStreet().parse([]byte("<html></html>"), snapshotNow); err == nil {
		t.Error("an empty page must be an error")
	}
}

func TestOlympia(t *testing.T) {
	evs, err := NewOlympia().parse(read(t, "3olympia.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 20 {
		t.Fatalf("got %d shows, want ~29", len(evs))
	}
	var coronas *Event
	for i, e := range evs {
		if e.Title == "The Coronas" {
			coronas = &evs[i]
		}
		if !strings.HasPrefix(e.URL, "https://www.3olympia.ie/") {
			t.Errorf("%s: url %q", e.Title, e.URL)
		}
	}
	if coronas == nil {
		t.Fatal("The Coronas run (10-13 Dec, still on at snapshot time) missing")
	}
	if coronas.Start.Format("2006-01-02 15:04") != "2026-12-10 19:00" || coronas.Until.Format("2006-01-02") != "2026-12-13" {
		t.Errorf("Coronas = %v until %v, want 10 Dec 19:00 until 13 Dec", coronas.Start, coronas.Until)
	}
	if !coronas.SoldOut || coronas.Price != "From €44.90" {
		t.Errorf("Coronas sold out %v price %q", coronas.SoldOut, coronas.Price)
	}
}

// A card's second heading is a note on the show, not a show of its own.
func TestOlympiaSecondHeading(t *testing.T) {
	page := strings.Replace(string(read(t, "3olympia.html")),
		`<h3 class="h4 card__heading">Razorlight</h3>`,
		`<h3 class="h4 card__heading">Razorlight</h3><h3 class="h4 card__heading">- Change Of Venue</h3>`, 1)
	evs, err := NewOlympia().parse([]byte(page), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range evs {
		if strings.Contains(e.Title, "Change Of Venue") {
			t.Errorf("note listed as a show: %q", e.Title)
		}
		if e.Title == "Razorlight" {
			found = true
			if e.Subtitle != "Change Of Venue" {
				t.Errorf("Razorlight subtitle %q, want the note", e.Subtitle)
			}
		}
	}
	if !found {
		t.Error("Razorlight missing")
	}
}

func TestOngoingRunShownToday(t *testing.T) {
	v := Venue{Slug: "t", Name: "T"}
	run := Event{Venue: v, Title: "Panto", Start: At(snapshotNow.AddDate(0, 0, -20), 19, 0), Until: snapshotNow.AddDate(0, 0, 30)}
	gig := Event{Venue: v, Title: "Gig", Start: At(snapshotNow, 20, 0)}
	c := NewCache(nil)
	c.events["t"] = []Event{run, gig}
	got := c.Upcoming(snapshotNow)
	if len(got) != 2 {
		t.Fatalf("ongoing run dropped: %v", got)
	}
	days := GroupByDay(got, snapshotNow)
	if len(days) != 1 || days[0].Label != "Today" || len(days[0].Running) != 1 || days[0].Running[0].Title != "Panto" ||
		len(days[0].Events) != 1 || days[0].Events[0].Title != "Gig" {
		t.Errorf("want the run in Today's Running list and the gig in its events, got %+v", days)
	}
}

func TestBordGais(t *testing.T) {
	evs, err := NewBordGais().(*cardSource).parseBody(read(t, "bord-gais.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	var doubtfire *Event
	for i, e := range evs {
		if e.Title == "MRS. DOUBTFIRE" {
			doubtfire = &evs[i]
		}
	}
	if len(evs) < 10 || doubtfire == nil {
		t.Fatalf("got %d shows; Mrs. Doubtfire (running 2 Dec - 3 Jan) found: %v", len(evs), doubtfire != nil)
	}
	if doubtfire.Start.Format("2006-01-02") != "2026-12-02" || doubtfire.Until.Format("2006-01-02") != "2027-01-03" ||
		doubtfire.Category != "Musical" || doubtfire.Price != "From €29.80" || !strings.Contains(doubtfire.URL, "/show/mrs-doubtfire/") {
		t.Errorf("Mrs. Doubtfire = %+v", *doubtfire)
	}
}

func TestGaiety(t *testing.T) {
	evs, err := NewGaiety().(*cardSource).parseBody(read(t, "gaiety.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 5 {
		t.Fatalf("got %d shows", len(evs))
	}
	if evs[0].Title != "Robin Hood – The Gaiety Panto" || evs[0].Until.Format("2006-01-02") != "2027-01-17" {
		t.Errorf("first = %q until %v, want the panto running to 17 Jan", evs[0].Title, evs[0].Until)
	}
}

func TestNationalStadium(t *testing.T) {
	evs, err := NewNationalStadium().parse(read(t, "national-stadium.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 10 {
		t.Fatalf("got %d shows, want the 13 dated Ticketmaster links", len(evs))
	}
	titles := map[string]string{}
	for _, e := range evs {
		titles[e.Title] = e.Start.Format("2006-01-02")
	}
	if titles["Bonobo"] != "2027-02-16" || titles["An Evening With Jesse Welles"] != "2027-02-23" {
		t.Errorf("titles = %v", titles)
	}
}

func TestButtonFactorySquarespace(t *testing.T) {
	evs, err := NewButtonFactory().parse(read(t, "button-factory.json"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 50 {
		t.Fatalf("got %d shows, want the full upcoming list", len(evs))
	}
	for _, e := range evs {
		if e.Start.Before(snapshotNow) || !strings.HasPrefix(e.URL, "https://buttonfactory.ie/shows/") || e.AllDay {
			t.Errorf("bad event %+v", e)
			break
		}
	}
}

func TestWhelans(t *testing.T) {
	evs, err := NewWhelans().(*cardSource).parseBody(read(t, "whelans.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	var liam *Event
	ids := map[string]bool{}
	for i, e := range evs {
		if ids[EventID(e)] {
			t.Errorf("duplicate %s (desktop + mobile card)", e.Title)
		}
		ids[EventID(e)] = true
		if e.Title == "LIAM LYNCH" && e.Start.Format("2006-01-02 15:04") == "2026-12-12 20:00" {
			liam = &evs[i]
		}
	}
	if len(evs) < 20 || liam == nil {
		t.Fatalf("got %d shows; Liam Lynch 12 Dec 20:00 found: %v", len(evs), liam != nil)
	}
	if liam.Room != "Upstairs" || liam.Price != "€17.55" || liam.Category != "Live" {
		t.Errorf("Liam Lynch = %+v", *liam)
	}
}

func TestWorkmans(t *testing.T) {
	evs, err := NewWorkmans().(*cardSource).parseBody(read(t, "workmans.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 30 {
		t.Fatalf("got %d gigs", len(evs))
	}
	for _, e := range evs {
		if strings.HasPrefix(e.Price, "€S") || strings.HasPrefix(e.Price, "€F") {
			t.Errorf("%s: price %q", e.Title, e.Price)
		}
		if strings.Contains(e.Title, " – Dec ") {
			t.Errorf("date left in title: %q", e.Title)
		}
		if e.Start.Year() < 2026 || e.Start.Year() > 2027 {
			t.Errorf("%s: year %d", e.Title, e.Start.Year())
		}
	}
}

func TestTicketsolve(t *testing.T) {
	evs, err := NewSmockAlley().parse(read(t, "ticketsolve-smockalley.xml"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 20 {
		t.Fatalf("Smock Alley: got %d performances", len(evs))
	}
	var party int
	for _, e := range evs {
		if e.Title == "A Very Corporate Christmas Party!" {
			party++
			if e.Start.Format("15:04") != "20:15" || !strings.Contains(e.URL, "ticketsolve.com/shows/") {
				t.Errorf("party performance %+v", e)
			}
		}
	}
	if party == 0 {
		t.Error("A Very Corporate Christmas Party! missing")
	}

	ng, err := NewNationalGallery().parse(read(t, "ticketsolve-nationalgallery.xml"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	var hilma int
	for _, e := range ng {
		if strings.Contains(strings.ToLower(e.Title), "group visit") || strings.Contains(strings.ToLower(e.Title), "private tour") {
			t.Errorf("skipped show listed: %s", e.Title)
		}
		if e.Title == "Hilma af Klint: Artist and Visionary" {
			hilma++
			if e.Until.IsZero() || !e.AllDay {
				t.Errorf("exhibition timeslots should collapse into one run: %+v", e)
			}
		}
	}
	if hilma != 1 {
		t.Errorf("Hilma af Klint listed %d times, want once as a run", hilma)
	}
}

func TestAbbeyGateSugar(t *testing.T) {
	for _, c := range []struct {
		src  Source
		file string
		min  int
		want string
	}{
		{NewAbbey(), "abbey.html", 4, "Fathers and Sons"},
		{NewGate(), "gate.html", 3, "It’s A Wonderful Life"},
		{NewSugarClub(), "sugar-club.html", 10, "Oceanna"},
	} {
		evs, err := c.src.(*cardSource).parseBody(read(t, c.file), snapshotNow)
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		found := false
		for _, e := range evs {
			if e.Title == c.want {
				found = true
			}
			if e.URL == "" {
				t.Errorf("%s: %s has no link", c.file, e.Title)
			}
		}
		if len(evs) < c.min || !found {
			t.Errorf("%s: got %d events, %q found %v", c.file, len(evs), c.want, found)
		}
	}
}

func TestHelix(t *testing.T) {
	evs, err := NewHelix().parse(read(t, "helix.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 45 {
		t.Fatalf("got %d shows", len(evs))
	}
	byTitle := map[string]Event{}
	for _, e := range evs {
		byTitle[e.Title] = e
		if e.URL == "" || !strings.HasPrefix(e.URL, "https://www.thehelix.ie/") {
			t.Errorf("%s: url %q", e.Title, e.URL)
		}
		if strings.Contains(strings.ToLower(e.Title), "show details") || wixAnyDateRe.MatchString(e.Title) {
			t.Errorf("bad title %q", e.Title)
		}
	}
	panto := byTitle["The Helix Panto 2026 - NEVERLAND"]
	if panto.Until.IsZero() || panto.Until.Format("2006-01-02") != "2027-01-10" || panto.Start.Format("2006-01-02") != "2026-11-20" {
		t.Errorf("panto run: %v – %v", panto.Start, panto.Until)
	}
	j := byTitle["The Jerseys"]
	if got := j.Start.Format("2006-01-02 15:04"); got != "2027-01-17 20:00" || j.AllDay {
		t.Errorf("Jerseys start %s allday=%v", got, j.AllDay)
	}
	if lb := byTitle["Legally Blonde - Sutton Park Secondary School"]; lb.Start.IsZero() {
		// title may be longer; find by prefix
		found := false
		for _, e := range evs {
			if strings.HasPrefix(e.Title, "Legally Blonde") && e.AllDay && e.Start.Format("2006-01-02") == "2027-03-10" {
				found = true
			}
		}
		if !found {
			t.Error("date-only show (Legally Blonde, 10 Mar 2027) missing")
		}
	}
}

func TestGrandSocial(t *testing.T) {
	evs, err := NewGrandSocial().parse(read(t, "grand-social.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 15 {
		t.Fatalf("got %d events", len(evs))
	}
	var beoga *Event
	for i, e := range evs {
		if strings.Contains(e.Title, "BEOGA") {
			beoga = &evs[i]
		}
		if e.AllDay || e.Start.Location() != Dublin {
			t.Errorf("%s: want an exact Dublin time", e.Title)
		}
	}
	if beoga == nil || beoga.Start.Format("2006-01-02 15:04") != "2026-12-14 20:00" || !strings.Contains(beoga.URL, "ticketmaster.ie") {
		t.Errorf("Beoga: %+v", beoga)
	}
}

func TestLaughterLounge(t *testing.T) {
	evs, err := NewLaughterLounge().parse(read(t, "laughter-lounge.json"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Event{}
	for _, e := range evs {
		k := e.Start.Format("2006-01-02") + " " + e.Title
		if _, dup := got[k]; dup {
			t.Errorf("duplicate %s", k)
		}
		got[k] = e
		if e.Start.Before(StartOfDay(snapshotNow)) || strings.Contains(e.Title, "Gift") {
			t.Errorf("should be skipped: %s", k)
		}
	}
	fnl, ok := got["2027-01-15 Friday Night Live"]
	if !ok || fnl.AllDay || fnl.Start.Format("15:04") != "20:30" || fnl.Price != "€31" || fnl.SoldOut {
		t.Errorf("Friday Night Live: %+v", fnl)
	}
	if x, ok := got["2026-12-19 Xmas Party"]; !ok || !x.AllDay || x.Price != "€44.95" {
		t.Errorf("Xmas Party 19 Dec (two products folded): %+v", x)
	}
	if c, ok := got["2027-02-24 CREEPMAS 2027 - Creep Dive Live Podcast Show"]; !ok || c.Start.Format("15:04") != "20:00" {
		t.Errorf("Creepmas (quotes dropped, 8pm): %+v", c)
	}
}

func TestIFI(t *testing.T) {
	day := time.Date(2026, 12, 13, 0, 0, 0, 0, Dublin)
	evs, err := NewIFI().parseDay(read(t, "ifi-2026-12-13.html"), day)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 14 {
		t.Fatalf("got %d screenings, want 14", len(evs))
	}
	var behemoth bool
	for _, e := range evs {
		if StartOfDay(e.Start) != day || e.AllDay {
			t.Errorf("%s: start %v", e.Title, e.Start)
		}
		if e.Title == "Behemoth!" && e.Start.Format("15:04") == "11:00" {
			behemoth = e.URL == "https://shop.ifi.ie/performance/115293/"
		}
	}
	if !behemoth {
		t.Errorf("Behemoth! at 11:00 with its booking link not found")
	}
}

func TestStPatricks(t *testing.T) {
	evs, err := NewStPatricks().parse(read(t, "stpatricks.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 30 {
		t.Fatalf("got %d events, want 30", len(evs))
	}
	want := map[string]string{
		"Bublé Christmas By Candlelight":        "2026-12-14 20:00",
		"A Saint Patrick’s Cathedral Christmas": "2026-12-18 19:30",
		"The Snowman": "2026-12-23 16:00",
		"Family Workshop – Festive Christmas Crafts": "2026-12-12 11:00",
		"Motown By Candlelight":                      "2027-05-01 19:30",
	}
	for _, e := range evs {
		if w, ok := want[e.Title]; ok && e.Start.Format("2006-01-02 15:04") == w {
			delete(want, e.Title)
		}
		if strings.Contains(e.Title, "/") {
			t.Errorf("date suffix left in %q", e.Title)
		}
	}
	for title, w := range want {
		t.Errorf("%s at %s not found", title, w)
	}
}

func TestLightHouse(t *testing.T) {
	evs, err := NewLightHouse().parse(read(t, "lighthouse.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	var nut, sold, cameron int
	for _, e := range evs {
		switch {
		case e.Title == "Royal Ballet: The Nutcracker (Encore)" && e.Start.Format("2006-01-02 15:04") == "2026-12-13 12:00":
			nut++
			if !strings.HasPrefix(e.URL, "https://web-booking.lighthousegroup.ie/") || strings.Contains(e.URL, " ") {
				t.Errorf("Nutcracker booking link %q", e.URL)
			}
		case e.Title == "Cameron Winter at Carnegie Hall":
			cameron++
			if e.SoldOut {
				sold++
			}
		}
	}
	if nut != 1 || cameron != 8 || sold != 3 {
		t.Errorf("nutcracker=%d cameron=%d (sold out %d), want 1, 8, 3", nut, cameron, sold)
	}
	if evs[0].Start.Year() != 2026 {
		t.Errorf("first screening %v", evs[0].Start)
	}
}

func TestProjectArtsCentre(t *testing.T) {
	evs, err := NewProjectArtsCentre().parse(read(t, "projectartscentre.xml"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]bool{}
	for _, e := range evs {
		titles[e.Title] = true
	}
	for _, want := range []string{"DYKE THE HALLS", "Borderline Festival 2027"} {
		if !titles[want] {
			t.Errorf("missing %q (have %v)", want, titles)
		}
	}
	for title := range titles {
		if strings.Contains(title, "Mud Island") || strings.Contains(title, "Sponsor") {
			t.Errorf("should be skipped: %q", title)
		}
	}
}

func TestMoLI(t *testing.T) {
	evs, err := NewMoLI().parse(read(t, "moli.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("got %d events, want the 2 runs of The Dead (past events dropped): %+v", len(evs), evs)
	}
	for _, e := range evs {
		if e.Title != "The Dead by James Joyce" || e.Until.IsZero() || !strings.HasPrefix(e.URL, "https://moli.ie/events/") {
			t.Errorf("%+v", e)
		}
	}
	if evs[0].Start.Format("2006-01-02") != "2026-11-20" || evs[0].Until.Format("2006-01-02") != "2027-01-31" {
		t.Errorf("first run %v – %v", evs[0].Start, evs[0].Until)
	}
}

func TestIMMA(t *testing.T) {
	evs, err := NewIMMA().(*cardSource).parseBody(read(t, "imma.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Event{}
	for _, e := range evs {
		got[e.Title] = e
		if strings.Contains(e.Title, "Drop-in") || strings.Contains(e.Title, "Art as Agency") {
			t.Errorf("recurring item kept: %q", e.Title)
		}
	}
	if e, ok := got["Technologies of Peace"]; !ok || e.Until.Format("2006-01-02") != "2027-05-09" || !strings.HasPrefix(e.Subtitle, "Art and Transition") {
		t.Errorf("exhibition run: %+v", e)
	}
	if e, ok := got["Turas Treoraithe trí Ghaeilge"]; !ok || e.Start.Format("2006-01-02 15:04") != "2026-12-12 13:30" {
		t.Errorf("Irish-language tour: %+v", e)
	}
}

func TestRDS(t *testing.T) {
	evs, err := NewRDS().(*cardSource).parseBody(read(t, "rds.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Event{}
	for _, e := range evs {
		got[e.Title] = e
		if strings.Contains(e.Title, "Bridge") || strings.Contains(e.Title, "Members") || strings.Contains(e.Title, "Hospitality") {
			t.Errorf("members-only event kept: %q", e.Title)
		}
	}
	for title, want := range map[string]string{
		"Everwinter at the RDS": "2026-11-25 2027-01-03", // the site's year is the start's
		"House of Banksy Dublin – An Unauthorized Exhibition": "2026-12-18 2027-05-16",
		"Elf Town Dublin 2026": "2026-11-14 2026-12-23",
	} {
		e, ok := got[title]
		if !ok || e.Start.Format("2006-01-02")+" "+e.Until.Format("2006-01-02") != want {
			t.Errorf("%s: got %v – %v, want %s", title, e.Start, e.Until, want)
		}
	}
}

func TestAviva(t *testing.T) {
	evs, err := NewAviva().(*cardSource).parseBody(read(t, "aviva.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, e := range evs {
		got[e.Start.Format("2006-01-02")+" "+e.Title] = e.URL
	}
	for _, want := range []string{"2027-02-05 Guinness 6 Nations 2027 - Ireland v England", "2027-06-23 Bruno Mars", "2027-06-25 Bruno Mars"} {
		if _, ok := got[want]; !ok {
			t.Errorf("missing %q in %v", want, got)
		}
	}
}

func Test3Arena(t *testing.T) {
	types := map[string]string{"https://3arena.ie/events/joanne-mcnally-1": "Comedy"}
	evs, err := NewThreeArena().parse(read(t, "3arena.json"), types, snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 70 {
		t.Fatalf("got %d shows", len(evs))
	}
	var jm, sold int
	for _, e := range evs {
		if e.Title == "Joanne McNally" && e.Start.Format("2006-01-02 15:04") == "2026-12-12 18:30" {
			jm++
			if e.Category != "Comedy" || !e.SoldOut {
				t.Errorf("Joanne McNally 12 Dec: %+v", e)
			}
		}
		if e.SoldOut {
			sold++
		}
		if strings.HasSuffix(e.Title, ":") || strings.Contains(e.Title, "&amp;") {
			t.Errorf("untidy title %q", e.Title)
		}
	}
	if jm != 1 || sold == 0 {
		t.Errorf("jm=%d sold=%d", jm, sold)
	}
}

func TestNCH(t *testing.T) {
	evs, err := NewNCH().parseMonth(read(t, "nch-2026-12.html"), time.Date(2026, 12, 1, 0, 0, 0, 0, Dublin), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range evs {
		got[e.Start.Format("2006-01-02 15:04")+" "+e.Title] = true
		if e.Start.Month() != time.December {
			t.Errorf("neighbouring month leaked: %s %v", e.Title, e.Start)
		}
	}
	for _, want := range []string{"2026-12-12 20:00 ECM 2026: Sir András Schiff", "2026-12-21 13:05 NSOI Christmas Lunchtime", "2026-12-19 10:30 This Way to Christmas! Featuring the Snowman (Relaxed Performance)"} {
		if !got[want] {
			t.Errorf("missing %q", want)
		}
	}
}

func TestMoreTicketsolve(t *testing.T) {
	for _, c := range []struct {
		src  *Ticketsolve
		file string
		min  int
	}{{NewCivicTheatre(), "civictheatre.xml", 40}, {NewPavilionTheatre(), "paviliontheatre.xml", 80}, {NewLittleMuseum(), "littlemuseum.xml", 1}, {NewAxis(), "axisballymun.xml", 1}, {NewNewTheatre(), "thenewtheatre.xml", 1}, {NewVikingTheatre(), "vikingtheatre.xml", 5}, {NewAirfield(), "airfield.xml", 1}} {
		evs, err := c.src.parse(read(t, c.file), snapshotNow)
		if err != nil || len(evs) < c.min {
			t.Errorf("%s: %d events, err %v", c.file, len(evs), err)
		}
		for _, e := range evs {
			if c.file == "littlemuseum.xml" && strings.Contains(strings.ToLower(e.Title), "tour") {
				t.Errorf("tour kept: %q", e.Title)
			}
		}
	}
}

func TestOpium(t *testing.T) {
	evs, err := NewOpium().parseMonth(read(t, "opium-2027-02.html"), 2027, snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 5 {
		t.Fatalf("got %d events", len(evs))
	}
	for _, e := range evs {
		if e.Title == "" || e.AllDay || e.Start.Month() != time.February || !strings.HasPrefix(e.Price, "€") || strings.Contains(e.Title, "/") {
			t.Errorf("bad event %+v", e)
		}
	}
}

func TestSoundHouse(t *testing.T) {
	doc, err := parseHTML(read(t, "soundhouse-event.html"))
	if err != nil {
		t.Fatal(err)
	}
	e, ok := NewSoundHouse().parseEvent(doc, "u", snapshotNow)
	if !ok || e.Title != "Catacombs 11" || e.Start.Format("2006-01-02 15:04") != "2026-12-20 20:00" {
		t.Errorf("got %+v %v", e, ok)
	}
	home, _ := parseHTML(read(t, "soundhouse-home.html"))
	if n := len(shLinks(home, map[string]bool{}, nil)); n < 8 {
		t.Errorf("homepage gave %d links", n)
	}
}

func TestFibbers(t *testing.T) {
	evs, err := NewFibbers().parse(read(t, "fibbers-2026-12-17.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Event{}
	for _, e := range evs {
		got[e.Start.Format("01-02 15:04")+" "+e.Title] = e
		if strings.HasPrefix(e.Title, "The Late Session") {
			t.Errorf("late session kept")
		}
	}
	e, ok := got["12-18 21:30 Alternative Karaoke"]
	if !ok || e.Room != "Downstairs Stage" {
		t.Errorf("karaoke: %+v %v; have %d events", e, ok, len(evs))
	}
	if _, ok := got["12-19 14:00 Dr Sketchy Ireland"]; !ok {
		t.Errorf("Dr Sketchy missing")
	}
}

func TestLeopardstown(t *testing.T) {
	evs, err := NewLeopardstown().(*cardSource).parseBody(read(t, "leopardstown.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 {
		t.Fatalf("want only the Christmas Festival (the rest are past), got %+v", evs)
	}
	e := evs[0]
	if e.Title != "Christmas Festival" || e.Start.Format("2006-01-02") != "2026-12-26" || e.Until.Format("2006-01-02") != "2026-12-29" || e.URL != "https://www.leopardstown.com/christmas-festival" {
		t.Errorf("got %+v", e)
	}
}

func TestIndex(t *testing.T) {
	evs, err := NewIndex().parse(read(t, "index-dublin.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) < 10 {
		t.Fatalf("got %d nights", len(evs))
	}
	var luuk bool
	for _, e := range evs {
		if e.Title == "Index: Luuk van Dijk [All Night Long]" && e.Start.Format("2006-01-02 15:04") == "2027-02-27 23:00" {
			luuk = true
		}
		if e.Start.Before(snapshotNow.AddDate(0, 0, -1)) {
			t.Errorf("past night kept: %v", e.Start)
		}
	}
	if !luuk {
		t.Error("Luuk van Dijk night missing")
	}
}

func TestRHA(t *testing.T) {
	evs, err := NewRHA().(*cardSource).parseBody(read(t, "rha.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Event{}
	for _, e := range evs {
		got[e.Title] = e
		if strings.Contains(e.Category, "Course") {
			t.Errorf("course kept: %q", e.Title)
		}
	}
	e, ok := got["Mirror Mirror Curated by Diana Copperwhite RHA Keeper"]
	if !ok || e.Category != "Exhibition" || e.Until.Format("2006-01-02") != "2027-03-28" {
		t.Errorf("Mirror Mirror: %+v %v (have %d)", e, ok, len(evs))
	}
	if len(evs) != 5 {
		t.Errorf("want the 5 exhibitions still running, got %d", len(evs))
	}
}

func TestDouglasHyde(t *testing.T) {
	evs, err := NewDouglasHyde().(*cardSource).parseBody(read(t, "douglashyde.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Event{}
	for _, e := range evs {
		got[e.Title+" / "+e.Subtitle] = e
	}
	if e, ok := got["Edith Karlson / In Conversation with Georgina Jackson"]; !ok || e.Start.Format("2006-01-02 15:04") != "2027-02-04 18:30" || e.Category != "Talk" {
		t.Errorf("talk: %+v %v", e, ok)
	}
	if e, ok := got["Edith Karlson / Well, well, well"]; !ok || e.Until.Format("2006-01-02") != "2027-02-14" || !e.AllDay {
		t.Errorf("exhibition: %+v %v", e, ok)
	}
	if len(evs) != 4 {
		t.Errorf("want 2 exhibitions + 2 talks, got %d: %v", len(evs), got)
	}
}

func TestLeinster(t *testing.T) {
	s := NewLeinster()
	fx, err := s.parseList(read(t, "leinster-fixtures.html"), snapshotNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(fx) != 9 {
		t.Errorf("want 9 home fixtures, got %d", len(fx))
	}
	f := fx[0]
	if f.ev.Title != "Leinster Rugby v Sale Sharks" || f.ev.Start.Format("2006-01-02 15:04") != "2026-12-12 17:30" || f.ev.Subtitle != "Champions Cup" {
		t.Errorf("first: %+v", f.ev)
	}
	if fx[1].ev.Title != "Leinster Rugby v Glasgow Warriors" {
		t.Errorf("second: %q", fx[1].ev.Title)
	}
	e, ok := s.placed(f.ev, read(t, "leinster-match.html"))
	if !ok || e.Venue.Slug != "leinster-rugby" {
		t.Errorf("Laya Arena game: %+v %v", e.Venue, ok)
	}
	e, ok = s.placed(f.ev, []byte(`venue_vocab":[{"entityId":"9","label":"Aviva Stadium"}]`))
	if !ok || e.Venue.Slug != "aviva-stadium" {
		t.Errorf("Aviva game: %+v %v", e.Venue, ok)
	}
	if _, ok := s.placed(f.ev, []byte(`venue_vocab":[{"entityId":"9","label":"Energia Park"}]`)); ok {
		t.Error("Energia Park game kept")
	}
}
