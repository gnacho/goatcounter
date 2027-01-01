package goatcounter_test

import (
	"strings"
	"testing"
	"time"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/zint"
	"zgo.at/zstd/zjson"
	"zgo.at/zstd/ztest"
	"zgo.at/zstd/ztime"
)

func TestFunnel(t *testing.T) {
	ctx := gctest.DB(t)
	site := MustGetSite(ctx)
	site.Settings.Collect.Set(CollectHits)
	if err := site.Update(ctx); err != nil {
		t.Fatal(err)
	}
	now := ztime.Now(ctx).Add(-10 * time.Minute)
	h := func(s uint64, min int, path string) Hit {
		x := Hit{Session: zint.Uint128{1, s}, Path: path, CreatedAt: now.Add(time.Duration(min) * time.Minute)}
		if !strings.HasPrefix(path, "/") {
			x.Event = true
		}
		return x
	}

	gctest.StoreHits(ctx, t, false,
		// All steps, with another page in between, and stored out of order.
		h(1, 3, "buy"), h(1, 0, "/"), h(1, 1, "/other"), h(1, 2, "/shop/one"),
		// Wrong order.
		h(2, 0, "buy"), h(2, 1, "/shop/two"), h(2, 2, "/"),
		// Wrong order at first, but correct later on.
		h(3, 0, "/shop/one"), h(3, 1, "/"), h(3, 2, "/Shop/Two"),
		// _ isn't a wildcard
		h(4, 0, "/"), h(4, 1, "/shopX"),
		// Outside of range
		h(5, -3000, "/"), h(5, -2999, "/shop/one"))

	rng := ztime.NewRange(now.Add(-1 * time.Hour)).To(now.Add(1 * time.Hour))
	tests := []struct {
		steps         []string
		want, wantErr string
	}{
		{[]string{"/"}, `{"sessions": 4, "steps": [{"path": "/", "count": 4}]}`, ""},
		{[]string{"/", "/shop/*", "buy"}, `{"sessions": 4, "steps": [
			{"path": "/", "count": 4}, {"path": "/shop/*", "count": 2}, {"path": "buy", "count": 1}]}`, ""},
		{[]string{"/", "/"}, `{"sessions": 4, "steps": [{"path": "/", "count": 4}, {"path": "/", "count": 0}]}`, ""},
		{[]string{"/shop_"}, `{"sessions": 4, "steps": [{"path": "/shop_", "count": 0}]}`, ""},
		{nil, "", "between 1 and 10"},
		{[]string{"/", "*"}, "", "match everything"},
		{make([]string, 11), "", "between 1 and 10"},
	}
	for _, tt := range tests {
		var f Funnel
		err := f.Get(ctx, rng, tt.steps)
		if !ztest.ErrorContains(err, tt.wantErr) {
			t.Fatalf("%q: %v", tt.steps, err)
		}
		if err != nil {
			continue
		}
		if d := ztest.Diff(zjson.MustMarshalString(f), tt.want, ztest.DiffJSON); d != "" {
			t.Errorf("%q: %s", tt.steps, d)
		}
	}
}
