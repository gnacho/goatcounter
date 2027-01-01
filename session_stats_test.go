package goatcounter_test

import (
	"testing"
	"time"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/zint"
	"zgo.at/zstd/zjson"
	"zgo.at/zstd/ztest"
	"zgo.at/zstd/ztime"
)

func TestSessionStats(t *testing.T) {
	ctx := gctest.DB(t)
	site := MustGetSite(ctx)
	site.Settings.Collect.Set(CollectHits)
	if err := site.Update(ctx); err != nil {
		t.Fatal(err)
	}
	now := ztime.Now(ctx).Add(-10 * time.Minute)
	s := func(n uint64) zint.Uint128 { return zint.Uint128{1, n} }
	m := func(n int) time.Time { return now.Add(time.Duration(n) * time.Minute) }

	gctest.StoreHits(ctx, t, false,
		Hit{Session: s(1), Path: "/c", CreatedAt: m(2)}, // Out of order
		Hit{Session: s(1), Path: "/a", CreatedAt: m(0)},
		Hit{Session: s(1), Path: "/b", CreatedAt: m(1)},
		Hit{Session: s(1), Path: "click", Event: true, CreatedAt: m(3)}, // Not an exit page
		Hit{Session: s(2), Path: "/a", CreatedAt: m(0)},                 // Bounce
		Hit{Session: s(3), Path: "/a", CreatedAt: m(0)},                 // Not a bounce, as it has an event
		Hit{Session: s(3), Path: "click", Event: true, CreatedAt: m(1)},
		Hit{Session: s(4), Path: "/b", CreatedAt: m(0)},                 // Bounce
		Hit{Session: s(5), Path: "click", Event: true, CreatedAt: m(0)}, // Just an event
		Hit{Session: s(6), Path: "/b", CreatedAt: m(-3000)})             // Outside range

	rng := ztime.NewRange(now.Add(-1 * time.Hour)).To(now.Add(1 * time.Hour))
	check := func(have any, err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if d := ztest.Diff(zjson.MustMarshalString(have), want, ztest.DiffJSON); d != "" {
			t.Error(d)
		}
	}
	ids, err := FindPathIDs(ctx, []string{"/b"})
	if err != nil {
		t.Fatal(err)
	}
	pathID := func(p string) string {
		i, err := FindPathIDs(ctx, []string{p})
		if err != nil {
			t.Fatal(err)
		}
		return zjson.MustMarshalString(i[0])
	}
	a, b, c := `"id": "`+pathID("/a")+`", "name": "/a"`, `"id": "`+pathID("/b")+`", "name": "/b"`, `"id": "`+pathID("/c")+`", "name": "/c"`

	{
		var st SessionStats
		err := st.Get(ctx, rng, PathFilter{})
		check(st, err, `{"sessions": 4, "bounces": 2, "pageviews": 6}`)
		err = st.Get(ctx, rng, PathFilterFromIDs(ids))
		check(st, err, `{"sessions": 1, "bounces": 1, "pageviews": 1}`)
	}
	{
		var st HitStats
		err := st.ListEntries(ctx, rng, PathFilter{}, 10, 0)
		check(st, err, `{"more": false, "stats": [
			{`+a+`, "count": 3, "bounces": 1}, {`+b+`, "count": 1, "bounces": 1}]}`)
	}
	{
		var st HitStats
		err := st.ListEntries(ctx, rng, PathFilter{}, 1, 0)
		check(st, err, `{"more": true, "stats": [{`+a+`, "count": 3, "bounces": 1}]}`)
	}
	{
		var st HitStats
		err := st.ListExits(ctx, rng, PathFilter{}, 10, 0)
		check(st, err, `{"more": false, "stats": [
			{`+a+`, "count": 2, "bounces": 1}, {`+c+`, "count": 1, "bounces": 0}, {`+b+`, "count": 1, "bounces": 1}]}`)
	}
}
