package handlers

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/ztest"
)

// A 404 from before the first visit has to be replaced once it expires.
func TestCounterRefresh(t *testing.T) {
	ctx := gctest.DB(t)
	vcounterCache.Reset()

	site := Site(ctx)
	site.Settings.AllowCounter = true
	if err := site.Update(ctx); err != nil {
		t.Fatal(err)
	}

	backend := newBackend(ctx)
	get := func() *httptest.ResponseRecorder {
		r, rr := newTest(ctx, "GET", "/counter/new.json", nil)
		// net/http cancels the context when the handler returns.
		rctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		backend.ServeHTTP(rr, r.WithContext(rctx))
		return rr
	}

	ztest.Code(t, get(), 404)
	gctest.StoreHits(ctx, t, false, goatcounter.Hit{Site: site.ID, Path: "/new", FirstVisit: true})
	ztest.Code(t, get(), 404) // Still cached.

	// Expire it.
	for k, c := range vcounterCache.Items() {
		vcounterCache.SetWithExpire(k, c.Object, time.Nanosecond)
	}
	time.Sleep(time.Millisecond)

	// Sends the old value, and refreshes it in the background.
	rr := get()
	ztest.Code(t, rr, 404)

	for range 100 {
		if rr = get(); rr.Code == 200 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	ztest.Code(t, rr, 200)
	if !strings.Contains(rr.Body.String(), `"count":"1"`) {
		t.Errorf("wrong count: %s", rr.Body.String())
	}
}
