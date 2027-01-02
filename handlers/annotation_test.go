package handlers

import (
	"strings"
	"testing"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/zint"
	"zgo.at/zstd/ztest"
	"zgo.at/zstd/ztime"
)

func TestAPIAnnotations(t *testing.T) {
	ctx := ztime.WithNow(gctest.DB(t), ztime.FromString("2026-06-20 14:42:00"))
	req := func(method, path, body string, perm zint.Bitflag64, wantCode int) string {
		t.Helper()
		r, rr := newAPITest(ctx, t, method, path, strings.NewReader(body), perm)
		newBackend(ctx).ServeHTTP(rr, r)
		ztest.Code(t, rr, wantCode)
		return rr.Body.String()
	}
	list := func(query, want string) {
		t.Helper()
		have := req("GET", "/api/v0/annotations"+query, "", goatcounter.APIPermStats, 200)
		if d := ztest.Diff(have, want, ztest.DiffJSON); d != "" {
			t.Error(d)
		}
	}
	const (
		read  = goatcounter.APIPermStats
		write = goatcounter.APIPermSiteUpdate
		first = `{"id": 1, "day": "2026-06-18", "text": "Release", "created_at": "2026-06-20T14:42:00Z"}`
		other = `{"id": 2, "day": "2026-06-10", "text": "Newsletter", "created_at": "2026-06-20T14:42:00Z"}`
	)

	list("", `{"annotations": []}`)
	req("PUT", "/api/v0/annotations", `{"day": "2026-06-18", "text": " Release "}`, write, 200)
	req("PUT", "/api/v0/annotations", `{"day": "2026-06-10", "text": "Newsletter"}`, write, 200)
	list("", `{"annotations": [`+other+`, `+first+`]}`)
	list("?start=2026-06-11&end=2026-06-18", `{"annotations": [`+first+`]}`)
	list("?start=2026-06-19", `{"annotations": []}`)

	req("PUT", "/api/v0/annotations", `{"day": "2026-06-18", "text": "x"}`, read, 403)
	req("PUT", "/api/v0/annotations", `{"day": "2026-06-18", "text": " "}`, write, 400)
	req("PUT", "/api/v0/annotations", `{"day": "18 June", "text": "x"}`, write, 400)
	req("PUT", "/api/v0/annotations", `{"day": "2026-06-18", "text": "`+strings.Repeat("x", 501)+`"}`, write, 400)
	req("DELETE", "/api/v0/annotations/1", "", read, 403)

	// Other sites can't see or delete it.
	{
		ctx := gctest.Site(ctx, t, nil, nil)
		var a goatcounter.Annotation
		if err := a.Delete(ctx, 1); !ztest.ErrorContains(err, "not found") {
			t.Error(err)
		}
	}

	req("DELETE", "/api/v0/annotations/1", "", write, 200)
	req("DELETE", "/api/v0/annotations/1", "", write, 404)
	list("", `{"annotations": [`+other+`]}`)
}
