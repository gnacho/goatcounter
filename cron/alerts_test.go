package cron_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/cron"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
	"zgo.at/zstd/ztime"
)

func TestTrafficAlerts(t *testing.T) {
	now := time.Date(2026, 6, 30, 12, 0, 0, 0, time.UTC)

	ctx := gctest.DB(t)
	cron.Start(ctx)
	t.Cleanup(func() { cron.Stop() })

	var (
		msgs   []string
		status = 200
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if _, pass, _ := r.BasicAuth(); pass != "secret" {
			t.Errorf("wrong auth: %q", r.Header.Get("Authorization"))
		}
		msgs = append(msgs, string(b))
		w.WriteHeader(status)
	}))
	defer srv.Close()
	goatcounter.Config(ctx).AlertURL = strings.Replace(srv.URL, "http://", "http://:secret@", 1)

	ctx2 := gctest.Site(ctx, t, nil, nil)
	one, two := goatcounter.MustGetSite(ctx), goatcounter.MustGetSite(ctx2)

	// Store n visits per hour in the given number of hours before end.
	store := func(s *goatcounter.Site, end time.Time, hours, n int) {
		t.Helper()
		for i := 1; i <= hours; i++ {
			err := zdb.Exec(ctx, `insert into hit_counts (site_id, path_id, hour, total) values (?, 1, ?, ?)
				on conflict (site_id, path_id, hour) do update set total = excluded.total`,
				s.ID, end.Add(-time.Duration(i)*time.Hour), n)
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	run := func(at time.Time, want ...string) {
		t.Helper()
		msgs = nil
		err := cron.TrafficAlerts(ztime.WithNow(ctx, at))
		if err != nil {
			t.Fatal(err)
		}
		if h, w := strings.Join(msgs, "\n"), strings.Join(want, "\n"); h != w {
			t.Errorf("at %s\nhave: %s\nwant: %s", at, h, w)
		}
	}

	err := zdb.Exec(ctx, `update sites set first_hit_at=?`, now.AddDate(0, 0, -60))
	if err != nil {
		t.Fatal(err)
	}
	store(one, now, 40*24, 4)
	store(two, now, 40*24, 4)
	n1, n2 := one.Display(ctx), two.Display(ctx)

	run(now) // Nothing wrong

	// One site has no visits: not enough to be sure after 4 hours.
	store(two, now.Add(24*time.Hour), 24, 4)
	run(now.Add(4 * time.Hour))
	status = 500
	run(now.Add(5*time.Hour), n1+": no visits in the last 5 hours; usually at least 20")
	status = 200 // Sent again after error, and then only once.
	run(now.Add(6*time.Hour), n1+": no visits in the last 6 hours; usually at least 24")
	run(now.Add(7 * time.Hour))

	// Starts working again; the visits in the last day are still low, but that
	// shouldn't be reported as well.
	store(one, now.Add(24*time.Hour), 1, 1)
	run(now.Add(24*time.Hour), n1+": receiving visits again")
	store(one, now.Add(25*time.Hour), 1, 4)
	store(two, now.Add(25*time.Hour), 1, 4)
	run(now.Add(25 * time.Hour))

	// All sites: just one message, and sooner.
	store(one, now.Add(72*time.Hour), 48, 4)
	store(two, now.Add(72*time.Hour), 48, 4)
	run(now.Add(72 * time.Hour))
	run(now.Add(75*time.Hour), "all sites: no visits in the last 3 hours; usually at least 24")
	run(now.Add(90 * time.Hour))
	store(one, now.Add(91*time.Hour), 19, 4)
	store(two, now.Add(91*time.Hour), 19, 4)
	run(now.Add(91*time.Hour), "all sites: receiving visits again")

	// Spike and drop.
	store(one, now.Add(120*time.Hour), 24, 12)
	store(two, now.Add(120*time.Hour), 24, 1)
	run(now.Add(120*time.Hour),
		n1+": 288 visits in the last 24 hours; usually at most 96",
		n2+": 24 visits in the last 24 hours; usually at least 96")
	run(now.Add(121 * time.Hour))

	// Not enough data to compare with.
	err = zdb.Exec(ctx, `delete from store where key='traffic-alerts'`)
	if err != nil {
		t.Fatal(err)
	}
	err = zdb.Exec(ctx, `update sites set first_hit_at=?`, now.AddDate(0, 0, -10))
	if err != nil {
		t.Fatal(err)
	}
	run(now.Add(120 * time.Hour))

	// Disabled
	goatcounter.Config(ctx).AlertURL = ""
	err = zdb.Exec(ctx, `update sites set first_hit_at=?`, now.AddDate(0, 0, -60))
	if err != nil {
		t.Fatal(err)
	}
	run(now.Add(120 * time.Hour))
}
