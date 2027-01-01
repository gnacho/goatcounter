package cron

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"zgo.at/errors"
	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/pkg/log"
	"zgo.at/zdb"
	"zgo.at/zstd/ztime"
)

const (
	alertOutage    = "outage"
	alertSpike     = "spike"
	alertDrop      = "drop"
	alertRecovered = "recovered"

	// Number of visits we need to expect before reporting an outage. With less
	// than this it's too likely that it's just a quiet period.
	alertMinOutage = 20

	// Minimum number of visits in a day, and how many times more or less it
	// should be than usual before reporting a spike or drop.
	alertMinDay = 50
	alertFactor = 3

	// Need at least this many previous weeks to compare with, and look at most
	// this many weeks back.
	alertMinWeeks = 3
	alertMaxWeeks = 4

	alertDay  = 24
	alertWeek = 7 * 24
)

type (
	// Alert that was sent, stored as JSON in the store table. The key is the
	// site ID, or 0 for all sites combined.
	alertState map[goatcounter.SiteID]alertSent
	alertSent  struct {
		Kind string    `json:"kind"`
		Seen time.Time `json:"seen"` // Last time this was still the case.
	}

	// Result of comparing the traffic to previous weeks.
	alertResult struct {
		Kind     string
		Hours    int // Number of hours we looked at.
		Observed int
		Usual    int // Lowest of the previous weeks, or highest for spikes.
	}

	// Visits per hour.
	alertCounts map[time.Time]int
)

// TrafficAlerts sends a message to the -alert-url if a site stops receiving
// visits, or if it gets a lot more or fewer visits than usual.
func TrafficAlerts(ctx context.Context) error {
	if goatcounter.Config(ctx).AlertURL == "" {
		return nil
	}

	now := ztime.Now(ctx).UTC().Truncate(time.Hour)
	var rows []struct {
		SiteID goatcounter.SiteID `db:"site_id"`
		Hour   time.Time          `db:"hour"`
		Total  int                `db:"total"`
	}
	err := zdb.Select(ctx, &rows, `
		select site_id, hour, sum(total) as total from hit_counts
		where hour >= ? and hour < ?
		group by site_id, hour`,
		now.Add(-(alertMaxWeeks+1)*alertWeek*time.Hour), now)
	if err != nil {
		return errors.Wrap(err, "cron.trafficAlerts")
	}

	var sites goatcounter.Sites
	err = sites.UnscopedList(ctx)
	if err != nil {
		return errors.Wrap(err, "cron.trafficAlerts")
	}
	active := make(map[goatcounter.SiteID]struct{}, len(sites))
	for _, s := range sites {
		active[s.ID] = struct{}{}
	}

	var (
		all    = make(alertCounts)
		counts = make(map[goatcounter.SiteID]alertCounts)
	)
	for _, r := range rows {
		if _, ok := active[r.SiteID]; !ok {
			continue
		}
		h := r.Hour.UTC()
		if counts[r.SiteID] == nil {
			counts[r.SiteID] = make(alertCounts)
		}
		counts[r.SiteID][h] += r.Total
		all[h] += r.Total
	}

	old, err := loadAlerts(ctx)
	if err != nil {
		return errors.Wrap(err, "cron.trafficAlerts")
	}
	// Start with a new map so that deleted sites are removed.
	state := make(alertState)

	// Check all sites combined first: if the server is unreachable then this
	// will notice it much faster than looking at every site, and we don't want
	// to send a message for every site.
	first := now
	for _, s := range sites {
		if s.FirstHitAt.Before(first) {
			first = s.FirstHitAt
		}
	}
	if len(sites) > 1 {
		r := all.check(first, now)
		if r.Kind != alertOutage {
			r.Kind = ""
		}
		checkAlert(ctx, old, state, 0, "all sites", all, r, now)
	}

	for _, s := range sites {
		if state[0].Kind == alertOutage {
			if o, ok := old[s.ID]; ok {
				state[s.ID] = o
			}
			continue
		}
		c := counts[s.ID]
		checkAlert(ctx, old, state, s.ID, s.Display(ctx), c, c.check(s.FirstHitAt, now), now)
	}

	return errors.Wrap(saveAlerts(ctx, state), "cron.trafficAlerts")
}

// Send a message if there is something new to report, and record it in state. If
// sending fails then it's not recorded, so it will be tried again the next time.
func checkAlert(
	ctx context.Context, old, state alertState, id goatcounter.SiteID, name string,
	counts alertCounts, r alertResult, now time.Time,
) {
	send := func(msg string) bool {
		err := sendAlert(ctx, name+": "+msg)
		if err != nil {
			log.Module("cron").Error(ctx, err, "site", id)
		}
		return err == nil
	}

	prev, ok := old[id]
	recent := ok && now.Sub(prev.Seen) <= alertDay*time.Hour

	if prev.Kind == alertOutage && r.Kind != alertOutage {
		// Can no longer be an outage because the previous weeks are also empty.
		if counts.sum(now, 1) == 0 {
			state[id] = prev
			return
		}
		if !send("receiving visits again") {
			state[id] = prev
			return
		}
		state[id] = alertSent{Kind: alertRecovered, Seen: now}
		return
	}

	switch {
	case r.Kind == "":
		if recent { // Don't send it again if it's just going back and forth a bit.
			state[id] = prev
		}
		return
	case r.Kind == prev.Kind && (recent || r.Kind == alertOutage):
		state[id] = alertSent{Kind: r.Kind, Seen: now}
		return
	case r.Kind == alertDrop && prev.Kind == alertRecovered && recent:
		state[id] = prev // Already know about this.
		return
	}

	if send(r.String()) {
		state[id] = alertSent{Kind: r.Kind, Seen: now}
	} else if ok {
		state[id] = prev
	}
}

func (r alertResult) String() string {
	switch r.Kind {
	case alertOutage:
		return fmt.Sprintf("no visits in the last %d hours; usually at least %d", r.Hours, r.Usual)
	case alertSpike:
		return fmt.Sprintf("%d visits in the last %d hours; usually at most %d", r.Observed, r.Hours, r.Usual)
	case alertDrop:
		return fmt.Sprintf("%d visits in the last %d hours; usually at least %d", r.Observed, r.Hours, r.Usual)
	}
	return ""
}

// Number of visits in the n hours before end.
func (c alertCounts) sum(end time.Time, n int) int {
	var t int
	for i := 1; i <= n; i++ {
		t += c[end.Add(-time.Duration(i)*time.Hour)]
	}
	return t
}

// Compare the traffic up to now with the same hours in the previous weeks.
//
// This uses the lowest and highest of the previous weeks, rather than an
// average, as a single popular day is enough to make everything after that look
// like a drop.
func (c alertCounts) check(first, now time.Time) alertResult {
	prev := func(n int) (low, high int, ok bool) {
		var weeks int
		for i := 1; i <= alertMaxWeeks; i++ {
			end := now.Add(-time.Duration(i) * alertWeek * time.Hour)
			if end.Add(-time.Duration(n) * time.Hour).Before(first) {
				break
			}
			s := c.sum(end, n)
			if weeks == 0 {
				low, high = s, s
			}
			low, high = min(low, s), max(high, s)
			weeks++
		}
		return low, high, weeks >= alertMinWeeks
	}

	var quiet int
	for quiet < alertWeek && c[now.Add(-time.Duration(quiet+1)*time.Hour)] == 0 {
		quiet++
	}
	if quiet >= 2 {
		if low, _, ok := prev(quiet); ok && low >= alertMinOutage {
			return alertResult{Kind: alertOutage, Hours: quiet, Usual: low}
		}
	}

	r := alertResult{Hours: alertDay, Observed: c.sum(now, alertDay)}
	low, high, ok := prev(alertDay)
	switch {
	case !ok:
	case r.Observed >= alertMinDay && r.Observed >= high*alertFactor:
		r.Kind, r.Usual = alertSpike, high
	case low >= alertMinDay && r.Observed*alertFactor <= low:
		r.Kind, r.Usual = alertDrop, low
	}
	return r
}

var alertClient = http.Client{Timeout: 10 * time.Second}

func sendAlert(ctx context.Context, msg string) error {
	r, err := http.NewRequestWithContext(ctx, "POST", goatcounter.Config(ctx).AlertURL, strings.NewReader(msg))
	if err != nil {
		return errors.New("sendAlert: invalid -alert-url") // Error may include password.
	}
	r.Header.Set("Content-Type", "text/plain; charset=utf-8")
	r.Header.Set("User-Agent", "GoatCounter/"+goatcounter.Version)
	r.Header.Set("Title", "GoatCounter") // Used by ntfy

	resp, err := alertClient.Do(r)
	if err != nil {
		return errors.Wrap(err, "sendAlert")
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return errors.Errorf("sendAlert: unexpected response: %s", resp.Status)
	}
	return nil
}

func loadAlerts(ctx context.Context) (alertState, error) {
	var (
		s     = make(alertState)
		value string
	)
	err := zdb.Get(ctx, &value, `select value from store where key='traffic-alerts'`)
	if zdb.ErrNoRows(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	return s, json.Unmarshal([]byte(value), &s)
}

func saveAlerts(ctx context.Context, s alertState) error {
	j, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return zdb.Exec(ctx, `insert into store (key, value) values ('traffic-alerts', ?)
		on conflict (key) do update set value = excluded.value`, string(j))
}
