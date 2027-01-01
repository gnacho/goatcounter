package goatcounter_test

import (
	"fmt"
	"testing"
	"time"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/ztime"
)

func TestTopRefsPagination(t *testing.T) {
	ctx := gctest.DB(t)
	now := time.Date(2020, 6, 18, 12, 0, 0, 0, time.UTC)

	var hits []Hit
	for i := range 55 {
		p := fmt.Sprintf("/p%02d", i)
		hits = append(hits,
			Hit{Path: p, Ref: fmt.Sprintf("https://r%02d.com", i), FirstVisit: true, CreatedAt: now},
			Hit{Path: p, Ref: "https://same.com", FirstVisit: true, CreatedAt: now})
	}
	gctest.StoreHits(ctx, t, false, hits...)
	rng := ztime.NewRange(now.Add(-24 * time.Hour)).To(now.Add(24 * time.Hour))

	tests := []struct {
		name string
		want int
		list func(s *HitStats, offset int) error
	}{
		{"ListTopRefs", 56, func(s *HitStats, offset int) error {
			return s.ListTopRefs(ctx, rng, PathFilter{}, 10, offset)
		}},
		{"ListTopRef", 55, func(s *HitStats, offset int) error {
			return s.ListTopRef(ctx, "same.com", rng, PathFilter{}, 10, offset)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			seen := make(map[string]struct{})
			for offset := 0; offset < 100; offset += 10 {
				var s HitStats
				if err := tt.list(&s, offset); err != nil {
					t.Fatal(err)
				}
				if len(s.Stats) > 10 {
					t.Fatalf("offset %d: %d rows with limit 10", offset, len(s.Stats))
				}
				for _, st := range s.Stats {
					if _, ok := seen[st.Name]; ok {
						t.Errorf("offset %d: duplicate %q", offset, st.Name)
					}
					seen[st.Name] = struct{}{}
				}
				if !s.More {
					break
				}
			}
			if len(seen) != tt.want {
				t.Errorf("got %d rows, want %d", len(seen), tt.want)
			}
		})
	}
}
