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
