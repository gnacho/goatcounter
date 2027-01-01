package goatcounter_test

import (
	"context"
	"testing"
	"time"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
)

// New hits should not be stored with the cached ID of a path that was deleted.
func TestPathCacheAfterDelete(t *testing.T) {
	now := time.Now().UTC()
	tests := []struct {
		name string
		del  func(context.Context) error
	}{
		{"DeleteOlderThan", func(ctx context.Context) error {
			return MustGetSite(ctx).DeleteOlderThan(ctx, 30)
		}},
		{"Merge", func(ctx context.Context) error {
			var dst, src Path
			if err := dst.ByPath(ctx, "/dst"); err != nil {
				return err
			}
			if err := src.ByPath(ctx, "/old"); err != nil {
				return err
			}
			return dst.Merge(ctx, Paths{src})
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := gctest.DB(t)
			gctest.StoreHits(ctx, t, false,
				Hit{Path: "/old", FirstVisit: true, CreatedAt: now.Add(-40 * 24 * time.Hour)},
				Hit{Path: "/dst", FirstVisit: true, CreatedAt: now})
			if err := tt.del(ctx); err != nil {
				t.Fatal(err)
			}
			gctest.StoreHits(ctx, t, false, Hit{Path: "/old", FirstVisit: true, CreatedAt: now})

			var n int
			err := zdb.Get(ctx, &n, `select count(*) from hit_counts
				where path_id not in (select path_id from paths)`)
			if err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Errorf("%d rows in hit_counts without a path", n)
			}
		})
	}
}
