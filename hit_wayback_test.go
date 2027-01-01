package goatcounter_test

import (
	"testing"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
)

func TestHitWaybackPath(t *testing.T) {
	tests := []struct{ path, want string }{
		{"/web/20200104233523/https://example.com/a.html", "/a.html"},
		{"/web/20200104233523/https://example.com", "/"},
		{"/web/20", "/web/20"},
		{"/web/2024-in-review", "/web/2024-in-review"},
		{"/web/2024/a-longer-article-name", "/web/2024/a-longer-article-name"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			ctx := gctest.DB(t)
			gctest.StoreHits(ctx, t, false, Hit{Path: tt.path, FirstVisit: true})
			var have []string
			if err := zdb.Select(ctx, &have, `select path from paths`); err != nil {
				t.Fatal(err)
			}
			if len(have) != 1 || have[0] != tt.want {
				t.Errorf("have: %q; want: %q", have, tt.want)
			}
		})
	}
}
