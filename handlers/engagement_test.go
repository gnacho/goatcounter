package handlers

import (
	"testing"
	"time"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/zjson"
	"zgo.at/zstd/ztest"
	"zgo.at/zstd/ztime"
)

func TestEngagement(t *testing.T) {
	ctx := gctest.DB(t)
	now := ztime.Now(ctx)

	gctest.StoreHits(ctx, t, false,
		goatcounter.Hit{FirstVisit: true, Path: "/a"},
		goatcounter.Hit{FirstVisit: true, Path: "/b"})

	send := func(query string, wantCode int) {
		t.Helper()
		r, rr := newTest(ctx, "POST", "/count?"+query, nil)
		r.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:150.0) Gecko/20100101 Firefox/150.0")
		newBackend(ctx).ServeHTTP(rr, r)
		ztest.Code(t, rr, wantCode)
	}
	persist := func() {
		t.Helper()
		if goatcounter.Memstore.Len() != 0 {
			t.Error("stored as pageview")
		}
		if err := goatcounter.Memstore.PersistEngagement(ctx); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		var have goatcounter.Engagement
		err := have.Get(ctx, ztime.NewRange(now.Add(-24*time.Hour)).To(now.Add(24*time.Hour)),
			goatcounter.PathFilter{}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		if d := ztest.Diff(zjson.MustMarshalString(have), want, ztest.DiffJSON); d != "" {
			t.Error(d)
		}
	}

	check(`{"total": {"views": 0, "seconds": 0, "scroll": 0}, "more": false, "paths": []}`)

	send("p=/a&d=10&y=50&n=true", 200)
	send("p=/a&d=5&y=10", 200) // Same pageview
	send("p=/a&d=999999&y=999&n=true", 200)
	send("p=/b&d=0&y=100&n=true", 200)
	send("p=/b&d=-5&y=-100", 200)
	send("p=/unknown&d=10&y=50&n=true", 200)
	send("p=/b&d=10&y=100&n=true&b=150", 200) // Bot
	send("p=event&e=true&d=10&n=true", 400)
	send("p=/b&d=xxx", 400)
	persist()
	a := `{"id": 1, "path": "/a", "views": 2, "seconds": 907.5, "scroll": 80}`
	check(`{"total": {"views": 3, "seconds": 605, "scroll": 86.7}, "more": false, "paths": [
		` + a + `, {"id": 2, "path": "/b", "views": 1, "seconds": 0, "scroll": 100}]}`)

	// Update existing row.
	send("p=/b&d=20&y=0", 200)
	persist()
	check(`{"total": {"views": 3, "seconds": 611.7, "scroll": 86.7}, "more": false, "paths": [
		` + a + `, {"id": 2, "path": "/b", "views": 1, "seconds": 20, "scroll": 100}]}`)

	// Merge
	var dst, src goatcounter.Path
	if err := dst.ByPath(ctx, "/a"); err != nil {
		t.Fatal(err)
	}
	if err := src.ByPath(ctx, "/b"); err != nil {
		t.Fatal(err)
	}
	if err := dst.Merge(ctx, goatcounter.Paths{src}); err != nil {
		t.Fatal(err)
	}
	check(`{"total": {"views": 3, "seconds": 611.7, "scroll": 86.7}, "more": false, "paths": [
		{"id": 1, "path": "/a", "views": 3, "seconds": 611.7, "scroll": 86.7}]}`)

	var hits goatcounter.Hits
	if err := hits.Purge(ctx, []goatcounter.PathID{dst.ID}); err != nil {
		t.Fatal(err)
	}
	check(`{"total": {"views": 0, "seconds": 0, "scroll": 0}, "more": false, "paths": []}`)
}
