package goatcounter_test

import (
	"testing"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
)

func TestPathFilterNot(t *testing.T) {
	ctx := gctest.DB(t)
	gctest.StoreHits(ctx, t, false,
		Hit{Path: "/foo", Title: "bar", FirstVisit: true},
		Hit{Path: "/bar", Title: "foo", FirstVisit: true},
		Hit{Path: "/other", Title: "other", FirstVisit: true})

	tests := []struct{ query, want string }{
		{"foo", "/bar /foo"},
		{"foo :not", "/other"},
		{"foo :not in:path", "/bar /other"},
		{"foo :not in:title", "/foo /other"},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			f, err := PathFilterFromQuery(ctx, tt.query)
			if err != nil {
				t.Fatal(err)
			}
			filter, params := f.SQL(ctx)
			var paths []string
			err = zdb.Select(ctx, &paths, `select path from paths where :filter order by path`,
				params, map[string]any{"filter": filter})
			if err != nil {
				t.Fatal(err)
			}
			var have string
			for i, p := range paths {
				if i > 0 {
					have += " "
				}
				have += p
			}
			if have != tt.want {
				t.Errorf("\nhave: %s\nwant: %s", have, tt.want)
			}
		})
	}
}
