package handlers

import (
	"context"
	"net/http/httptest"
	"net/url"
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

// Options from one request should not show up in the response of another.
func TestCounterOptions(t *testing.T) {
	ctx := gctest.DB(t)
	vcounterCache.Reset()

	site := Site(ctx)
	site.Settings.AllowCounter = true
	if err := site.Update(ctx); err != nil {
		t.Fatal(err)
	}
	gctest.StoreHits(ctx, t, false, goatcounter.Hit{Site: site.ID, Path: "/a", FirstVisit: true})

	backend := newBackend(ctx)
	get := func(t *testing.T, code int, path string, q url.Values) string {
		t.Helper()
		r, rr := newTest(ctx, "GET", path+"?"+q.Encode(), nil)
		backend.ServeHTTP(rr, r)
		ztest.Code(t, rr, code)
		return rr.Body.String()
	}

	for _, path := range []string{"/counter/a.html", "/counter/a.svg"} {
		t.Run(path, func(t *testing.T) {
			if b := get(t, 200, path, url.Values{"style": {"div > b { color: red }"}}); !strings.Contains(b, "div > b { color: red }") {
				t.Error("style not applied")
			}
			b := get(t, 200, path, nil)
			if strings.Contains(b, "color: red") {
				t.Error("style from the previous request")
			}
			if strings.Contains(b, "\x00") {
				t.Error("placeholder in output")
			}
			if b := get(t, 200, path, url.Values{"style": {"b { color: blue }"}}); !strings.Contains(b, "color: blue") {
				t.Error("style not applied to cached output")
			}
			if b := get(t, 200, path, url.Values{"no_branding": {"1"}}); strings.Contains(b, "stats by GoatCounter") {
				t.Error("no_branding not applied to cached output")
			}
			if b := get(t, 400, path, url.Values{"style": {"</style><script>alert(1)</script>"}}); strings.Contains(b, "<script>alert") {
				t.Error("HTML in style")
			}
		})
	}
}
