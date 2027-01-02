package goatcounter_test

import (
	"testing"
	"time"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
	"zgo.at/zstd/zjson"
	"zgo.at/zstd/ztest"
	"zgo.at/zstd/ztime"
)

func TestPathsUpdateTitle(t *testing.T) {
	ctx := gctest.DB(t)

	wantTitle := func(want string) {
		var got string
		err := zdb.Get(ctx, &got, `select title from paths limit 1`)
		if err != nil {
			t.Fatal(err)
		}

		if want != got {
			t.Errorf("want: %q, got: %q", want, got)
		}
	}

	p := Path{Path: "/x", Title: "original"}
	err := p.GetOrInsert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantTitle("original")

	for range 10 {
		p2 := Path{Path: "/x", Title: "new"}
		err := p2.GetOrInsert(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if p2.ID != p.ID {
			t.Fatalf("wrong ID: %d", p2.ID)
		}
		wantTitle("original")
	}

	p2 := Path{Path: "/x", Title: "new"}
	err = p2.GetOrInsert(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if p2.ID != p.ID {
		t.Fatalf("wrong ID: %d", p2.ID)
	}
	wantTitle("new")
}

func TestPathStatus(t *testing.T) {
	ctx := gctest.DB(t)
	now := ztime.Now(ctx).Add(-1 * time.Minute)
	rng := ztime.NewRange(now.Add(-1 * time.Hour)).To(now.Add(1 * time.Hour))

	check := func(want string) {
		t.Helper()
		var have HitStats
		err := have.ListNotFound(ctx, rng, PathFilter{}, 10, 0)
		if err != nil {
			t.Fatal(err)
		}
		if d := ztest.Diff(zjson.MustMarshalString(have), want, ztest.DiffJSON); d != "" {
			t.Error(d)
		}
	}

	gctest.StoreHits(ctx, t, false,
		Hit{FirstVisit: true, Path: "/ok", Status: 200, CreatedAt: now},
		Hit{FirstVisit: true, Path: "/unknown", CreatedAt: now},
		Hit{FirstVisit: true, Path: "/old", CreatedAt: now},
		Hit{FirstVisit: true, Path: "/invalid", Status: 4040, CreatedAt: now},
		Hit{FirstVisit: true, Path: "event", Event: true, Status: 404, CreatedAt: now},
		Hit{FirstVisit: true, Path: "/new", Status: 404, CreatedAt: now},
		Hit{FirstVisit: true, Path: "/old", Status: 410, CreatedAt: now})
	check(`{"more": false, "stats": [
		{"id": "3", "name": "/old", "count": 2}, {"id": "6", "name": "/new", "count": 1}]}`)

	// Unknown doesn't reset it, but a 200 does. Make sure it's read from the DB.
	site := MustGetSite(ctx)
	site.ClearCache(ctx, true)
	gctest.StoreHits(ctx, t, false,
		Hit{FirstVisit: true, Path: "/new", CreatedAt: now},
		Hit{FirstVisit: true, Path: "/old", Status: 200, CreatedAt: now})
	check(`{"more": false, "stats": [{"id": "6", "name": "/new", "count": 2}]}`)
}
