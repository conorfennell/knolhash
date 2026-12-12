package web

import (
	"testing"

	"github.com/conorfennell/knolhash/internal/amarach"
)

func TestEventGroup(t *testing.T) {
	stadium := amarach.Venue{Slug: "national-stadium", Kind: "arena"}
	helix := amarach.Venue{Slug: "helix", Kind: "theatre"}
	cathedral := amarach.Venue{Slug: "christ-church", Kind: "church"}
	whelans := amarach.Venue{Slug: "whelans", Kind: "music"}
	draiocht := amarach.Venue{Slug: "draiocht", Kind: "arts_centre"}
	smock := amarach.Venue{Slug: "smock-alley", Kind: "theatre"}
	for _, c := range []struct {
		e    amarach.Event
		want string
	}{
		// The National Stadium: gigs are music, not sport; boxing is still sport.
		{amarach.Event{Venue: stadium, Title: "Sylvan Esso"}, "music"},
		{amarach.Event{Venue: stadium, Title: "Ride"}, "music"},
		{amarach.Event{Venue: stadium, Title: "Celtic Clash Boxing"}, "sport"},
		// The Helix: concerts by default, panto and ballet by title.
		{amarach.Event{Venue: helix, Title: "Rumours Of Fleetwood Mac"}, "music"},
		{amarach.Event{Venue: helix, Title: "The Helix Panto 2026 - NEVERLAND"}, "stage"},
		{amarach.Event{Venue: helix, Title: "The Sleeping Beauty - Sofia City Ballet Company"}, "stage"},
		// Christ Church: services are faith, concerts are music.
		{amarach.Event{Venue: cathedral, Title: "Choral Evensong", Category: "Worship · Music"}, "faith"},
		{amarach.Event{Venue: cathedral, Title: "Carols for Christmas", Category: "Music · Concert"}, "music"},
		// The venue's own category wins over its kind.
		{amarach.Event{Venue: whelans, Title: "Tommy Tiernan", Category: "Comedy"}, "stage"},
		{amarach.Event{Venue: draiocht, Title: "Elf", Category: "Cinema"}, "culture"},
		{amarach.Event{Venue: draiocht, Title: "Aladdin", Category: "Panto"}, "stage"},
		{amarach.Event{Venue: draiocht, Title: "The Dubliners Tribute", Category: "Music"}, "music"},
		{amarach.Event{Venue: smock, Title: "X", Category: "Theatre / Spoken Word / Rap / Live Music"}, "stage"},
		// 3Arena: categories come from its show-type filters.
		{amarach.Event{Venue: amarach.Venue{Slug: "3arena", Kind: "arena"}, Title: "WWE Monday Night RAW", Category: "Sport"}, "sport"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3arena", Kind: "arena"}, Title: "Kevin Bridges", Category: "Comedy"}, "stage"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3arena", Kind: "arena"}, Title: "Giggly Squad", Category: "Podcast"}, "stage"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3arena", Kind: "arena"}, Title: "Kneecap"}, "music"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3arena", Kind: "arena"}, Title: "The Human League"}, "music"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3arena", Kind: "arena"}, Title: "Taskmaster Live On Stage"}, "stage"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3olympia", Kind: "theatre"}, Title: "Deirdre O’Kane - All The Rage", Category: "Comedy"}, "stage"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3olympia", Kind: "theatre"}, Title: "Hannah Fry: Come Fry With Me", Category: "Talk"}, "culture"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3arena", Kind: "arena"}, Title: "Final Fantasy VII Remake Orchestra World Tour"}, "music"},
		{amarach.Event{Venue: amarach.Venue{Slug: "aviva-stadium", Kind: "stadium"}, Title: "UEFA Nations League Play Off - Republic of Ireland v Croatia"}, "sport"},
		{amarach.Event{Venue: amarach.Venue{Slug: "aviva-stadium", Kind: "stadium"}, Title: "Energia All Ireland Men & Women’s Finals 2027"}, "sport"},
		// Whole words only.
		{amarach.Event{Venue: draiocht, Title: "Panto Party", Category: "Christmas Variety Show"}, "stage"},
		{amarach.Event{Venue: whelans, Title: "Brahms", Category: "Classical"}, "music"},
		{amarach.Event{Venue: draiocht, Title: "Clay", Category: "Workshops & Classes"}, "culture"},
		{amarach.Event{Venue: stadium, Title: "Boyband In The Buff"}, "music"},
		{amarach.Event{Venue: whelans, Title: "UKULELE TUESDAY vs SONIC UKE", Category: "Club"}, "music"},
		{amarach.Event{Venue: whelans, Title: "UKULELE TUESDAY vs SONIC UKE"}, "music"},
		{amarach.Event{Venue: whelans, Title: "The Dublin Story Slam – Home"}, "stage"},
		{amarach.Event{Venue: amarach.Venue{Slug: "st-patricks-cathedral", Kind: "church"}, Title: "Bublé Christmas By Candlelight"}, "music"},
		{amarach.Event{Venue: amarach.Venue{Slug: "st-patricks-cathedral", Kind: "church"}, Title: "Family Workshop – Festive Christmas Crafts"}, "culture"},
		{amarach.Event{Venue: amarach.Venue{Slug: "rds", Kind: "arena"}, Title: "European Motor Show 2027"}, "culture"},
		{amarach.Event{Venue: amarach.Venue{Slug: "rds", Kind: "arena"}, Title: "Peace Proms"}, "music"},
		{amarach.Event{Venue: amarach.Venue{Slug: "3arena", Kind: "arena"}, Title: "Dua Lipa"}, "music"},
		{amarach.Event{Venue: amarach.Venue{Slug: "tallaght-stadium", Kind: "stadium"}, Title: "Shamrock Rovers v Bohemians"}, "sport"},
		{amarach.Event{Venue: amarach.Venue{Slug: "aviva-stadium", Kind: "stadium"}, Title: "Bruno Mars"}, "music"},
		{amarach.Event{Venue: amarach.Venue{Slug: "aviva-stadium", Kind: "stadium"}, Title: "Guinness 6 Nations 2027 - Ireland v England"}, "sport"},
		{amarach.Event{Venue: amarach.Venue{Slug: "aviva-stadium", Kind: "stadium"}, Title: "UEFA EURO 28"}, "sport"},
		{amarach.Event{Venue: amarach.Venue{Slug: "aviva-stadium", Kind: "stadium"}, Title: "Energia All Ireland Men & Women’s Finals 2027"}, "sport"},
		{amarach.Event{Venue: amarach.Venue{Slug: "aviva-stadium", Kind: "stadium"}, Title: "Aer Lingus College Football Classic University of Pittsburgh v University of Wisconsin-Madison"}, "sport"},
		// Nothing to go on: the venue's kind.
		{amarach.Event{Venue: whelans, Title: "Liam Lynch", Category: "Just Announced"}, "music"},
		// Regular timetables keep the venue's group.
		{amarach.Event{Venue: cathedral, Title: "Concert hall tours", Regular: true}, "faith"},
	} {
		if got := eventGroup(c.e); got != c.want {
			t.Errorf("%s at %s (%q): got %s, want %s", c.e.Title, c.e.Venue.Slug, c.e.Category, got, c.want)
		}
	}
}
