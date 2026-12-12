package amarach

import (
	"testing"
	"time"
)

func TestTidyTimes(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2027, 4, 3, h, m, 0, 0, Dublin) }
	music, theatre := Venue{Kind: "music"}, Venue{Kind: "arts_centre"}
	evs := tidyTimes([]Event{
		{Venue: music, Start: at(7, 30)},    // gig typed without pm
		{Venue: music, Start: at(23, 0)},    // late gig: fine
		{Venue: music, Start: at(0, 0)},     // club night at midnight: fine
		{Venue: theatre, Start: at(0, 0)},   // time to be confirmed
		{Venue: theatre, Start: at(10, 30)}, // morning show: fine
	})
	if got := evs[0].Start.Hour(); got != 19 {
		t.Errorf("7:30 gig: hour %d, want 19", got)
	}
	if evs[1].Start.Hour() != 23 || evs[2].AllDay || evs[4].Start.Hour() != 10 {
		t.Errorf("changed an event that was fine: %+v", evs)
	}
	if !evs[3].AllDay {
		t.Error("midnight theatre start should become all day")
	}
}
