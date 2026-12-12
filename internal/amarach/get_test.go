package amarach

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGetRetriesOnceWhenThrottled(t *testing.T) {
	old := retryWait
	retryWait = time.Millisecond
	defer func() { retryWait = old }()
	for _, c := range []struct {
		fails int
		ok    bool
		calls int
	}{{0, true, 1}, {1, true, 2}, {5, false, 2}} {
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			if r.Header.Get("User-Agent") != UserAgent {
				t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
			}
			if calls <= c.fails {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			w.Write([]byte("ok"))
		}))
		_, err := get(context.Background(), srv.Client(), srv.URL)
		srv.Close()
		if (err == nil) != c.ok || calls != c.calls {
			t.Errorf("fails=%d: err=%v calls=%d, want ok=%v calls=%d", c.fails, err, calls, c.ok, c.calls)
		}
	}
}

// fakeTransport answers every request from a handler, whatever the host.
type fakeTransport struct{ h http.Handler }

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Result(), nil
}

func TestOlympiaCategorise(t *testing.T) {
	client := &http.Client{Transport: fakeTransport{http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("announced") != "" || !r.URL.Query().Has("announced") {
			t.Errorf("announced parameter missing: %s", r.URL)
		}
		switch r.URL.Query().Get("category") + r.URL.Path {
		case "3/search/events/P0":
			w.Write([]byte(`{"results":[{"url":{"event":"https://www.3olympia.ie/whats-on/cinderella"}}],"numberOfHits":25}`))
		case "3/search/events/P24":
			w.Write([]byte(`{"results":[{"url":{"event":"https://www.3olympia.ie/whats-on/deirdre-okane"}}],"numberOfHits":25}`))
		case "4/search/events/P0":
			w.Write([]byte(`{"results":[{"url":{"event":"https://www.3olympia.ie/whats-on/cinderella"}},{"url":{"event":"https://www.3olympia.ie/whats-on/disney"}}],"numberOfHits":2}`))
		default:
			w.Write([]byte(`{"results":[],"numberOfHits":0}`))
		}
	})}}
	evs := []Event{{URL: "https://www.3olympia.ie/whats-on/cinderella"}, {URL: "https://www.3olympia.ie/whats-on/deirdre-okane"},
		{URL: "https://www.3olympia.ie/whats-on/disney"}, {URL: "https://www.3olympia.ie/whats-on/the-coronas"}}
	NewOlympia().categorise(context.Background(), client, evs)
	want := []string{"Comedy", "Comedy", "Family", ""}
	for i, e := range evs {
		if e.Category != want[i] {
			t.Errorf("%s: %q, want %q", e.URL, e.Category, want[i])
		}
	}
}
