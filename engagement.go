package goatcounter

import (
	"context"

	"zgo.at/errors"
	"zgo.at/goatcounter/v2/pkg/log"
	"zgo.at/zdb"
	"zgo.at/zstd/ztime"
)

// Maximum time in seconds to count for one pageview; most people aren't really
// reading if a page is open for longer than this.
const maxEngagementSeconds = 1800

type (
	// Engagement is how long pages were visible, and how far people scrolled.
	//
	// This is stored as a total per page and day, and not for every visitor.
	Engagement struct {
		Total EngagementStat   `json:"total"`
		More  bool             `json:"more"`
		Paths []EngagementPath `json:"paths"`
	}
	EngagementStat struct {
		// Number of pageviews this was measured for; this is lower than the
		// total number of pageviews.
		Views int `db:"views" json:"views"`

		// Average time the page was visible in seconds.
		Seconds float64 `db:"seconds" json:"seconds"`

		// Average of the lowest point people scrolled to, as percentage of the
		// page height.
		Scroll float64 `db:"scroll" json:"scroll"`
	}
	EngagementPath struct {
		ID   PathID `db:"path_id" json:"id"`
		Path string `db:"path" json:"path"`
		EngagementStat
	}
)

// Get the engagement for all pages in the given time period.
func (e *Engagement) Get(ctx context.Context, rng ztime.Range, pathFilter PathFilter, limit, offset int) error {
	filterSQL, filterParams := pathFilter.SQL(ctx)
	user := MustGetUser(ctx)
	params := map[string]any{
		"site":   MustGetSite(ctx).ID,
		"start":  asUTCDate(user, rng.Start),
		"end":    asUTCDate(user, rng.End),
		"filter": filterSQL,
		"limit":  limit + 1,
		"offset": offset,
	}
	const avg = `
		coalesce(sum(views), 0) as views,
		coalesce(round(sum(seconds) * 1.0 / nullif(sum(views), 0), 1), 0) as seconds,
		coalesce(round(sum(scroll) * 1.0 / nullif(sum(views), 0), 1), 0) as scroll`

	err := zdb.Get(ctx, &e.Total, `/* Engagement.Get */
		select `+avg+` from engagement
		where site_id = :site and day >= :start and day <= :end and :filter`,
		filterParams, params)
	if err != nil {
		return errors.Wrap(err, "Engagement.Get")
	}

	e.Paths = []EngagementPath{}
	err = zdb.Select(ctx, &e.Paths, `/* Engagement.Get */
		with x as (
			select path_id, `+avg+` from engagement
			where site_id = :site and day >= :start and day <= :end and :filter
			group by path_id
			order by views desc, path_id
			limit :limit offset :offset
		)
		select x.*, paths.path from x
		join paths on paths.path_id = x.path_id
		order by x.views desc, x.path_id`,
		filterParams, params)
	if err != nil {
		return errors.Wrap(err, "Engagement.Get")
	}
	if len(e.Paths) > limit {
		e.More, e.Paths = true, e.Paths[:limit]
	}
	return nil
}

// AppendEngagement adds new engagement data, to be stored by
// PersistEngagement().
func (m *ms) AppendEngagement(hits ...Hit) {
	m.hitMu.Lock()
	m.engagement = append(m.engagement, hits...)
	m.hitMu.Unlock()
}

// PersistEngagement stores all engagement data. This needs to be run after
// Persist(), as it's only stored for paths that exist.
func (m *ms) PersistEngagement(ctx context.Context) error {
	m.hitMu.Lock()
	hits := m.engagement
	m.engagement = nil
	m.hitMu.Unlock()
	if len(hits) == 0 {
		return nil
	}

	type (
		key struct {
			site SiteID
			path PathID
			day  string
		}
		total struct{ views, seconds, scroll int }
	)
	grouped := make(map[key]total)
	for _, h := range hits {
		if h.Bot > 0 || h.Seconds == nil {
			continue
		}
		var site Site
		err := site.ByID(ctx, h.Site)
		if err != nil {
			if !zdb.ErrNoRows(err) {
				memlog.Error(ctx, err, "hit", h)
			}
			continue
		}

		ctx := WithSite(ctx, &site)
		err = h.Defaults(ctx, true)
		if err != nil || h.Ignore() {
			continue
		}
		path, ok := cachePaths(ctx).Get(pathCacheKey(site.ID, h.Path))
		if !ok {
			err := path.ByPath(ctx, h.Path)
			if err != nil {
				if !zdb.ErrNoRows(err) {
					memlog.Error(ctx, err, "hit", h)
				}
				continue
			}
		}

		k := key{site.ID, path.ID, h.CreatedAt.UTC().Format("2006-01-02")}
		t := grouped[k]
		if h.First {
			t.views++
		}
		t.seconds += min(max(*h.Seconds, 0), maxEngagementSeconds)
		t.scroll += min(max(h.Scroll, 0), 100)
		grouped[k] = t
	}

	ins, err := Tables.Engagement.Bulk(ctx)
	if err != nil {
		return errors.Wrap(err, "Memstore.PersistEngagement")
	}
	for k, t := range grouped {
		ins.Values(k.site, k.path, k.day, t.views, t.seconds, t.scroll)
	}
	log.Module("cron").Debug(ctx, "persisted engagement", "num", len(hits))
	return errors.Wrap(ins.Finish(), "Memstore.PersistEngagement")
}
