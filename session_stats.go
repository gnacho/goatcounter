package goatcounter

import (
	"context"

	"zgo.at/errors"
	"zgo.at/zdb"
	"zgo.at/zstd/zint"
	"zgo.at/zstd/ztime"
)

// SessionStats is an overview of all sessions in a time period.
type SessionStats struct {
	// Number of sessions with at least one pageview.
	Sessions int `db:"sessions" json:"sessions"`

	// Sessions with just one pageview, and no events.
	Bounces int `db:"bounces" json:"bounces"`

	// Number of pageviews in all sessions, without events.
	Pageviews int `db:"pageviews" json:"pageviews"`
}

// All pageviews in a session, numbered from the start and end.
//
// Hits without session aren't included, as there is no way to know what was the
// first or last one.
const sessionPages = `
	pages as (
		select
			hits.path_id, hits.session, paths.event,
			row_number() over (partition by hits.session, paths.event order by hits.created_at, hits.hit_id)           as from_start,
			row_number() over (partition by hits.session, paths.event order by hits.created_at desc, hits.hit_id desc) as from_end,
			count(*)     over (partition by hits.session) as total
		from hits
		join paths on paths.path_id = hits.path_id
		where
			hits.site_id = :site and hits.created_at >= :start and hits.created_at <= :end and
			hits.session is not null and hits.session != :no_session
	)`

// Get the session statistics. The path filter applies to the first page of the
// session.
func (s *SessionStats) Get(ctx context.Context, rng ztime.Range, pathFilter PathFilter) error {
	filterSQL, filterParams := pathFilter.SQL(ctx)
	err := zdb.Get(ctx, s, `/* SessionStats.Get */
		with `+sessionPages+`,
		first as (select session, total from pages where event = 0 and from_start = 1 and :filter)
		select
			(select count(*) from first)                 as sessions,
			(select count(*) from first where total = 1) as bounces,
			(select count(*) from pages where event = 0 and session in (select session from first)) as pageviews`,
		filterParams, map[string]any{
			"site":       MustGetSite(ctx).ID,
			"start":      rng.Start,
			"end":        rng.End,
			"filter":     filterSQL,
			"no_session": zint.Uint128{},
		})
	return errors.Wrap(err, "SessionStats.Get")
}

// ListEntries lists the first pages of sessions.
func (h *HitStats) ListEntries(ctx context.Context, rng ztime.Range, pathFilter PathFilter, limit, offset int) error {
	return errors.Wrap(h.listSessionPages(ctx, "from_start", rng, pathFilter, limit, offset), "HitStats.ListEntries")
}

// ListExits lists the last pages of sessions.
func (h *HitStats) ListExits(ctx context.Context, rng ztime.Range, pathFilter PathFilter, limit, offset int) error {
	return errors.Wrap(h.listSessionPages(ctx, "from_end", rng, pathFilter, limit, offset), "HitStats.ListExits")
}

func (h *HitStats) listSessionPages(ctx context.Context, col zdb.SQL, rng ztime.Range, pathFilter PathFilter, limit, offset int) error {
	filterSQL, filterParams := pathFilter.SQL(ctx)
	err := zdb.Select(ctx, &h.Stats, `/* HitStats.listSessionPages */
		with `+sessionPages+`,
		x as (
			select path_id, count(*) as count, sum(case when total = 1 then 1 else 0 end) as bounces
			from pages
			where event = 0 and :col = 1 and :filter
			group by path_id
			order by count desc, path_id
			limit :limit offset :offset
		)
		select x.path_id as id, paths.path as name, x.count, x.bounces
		from x
		join paths on paths.path_id = x.path_id
		order by x.count desc, x.path_id`,
		filterParams, map[string]any{
			"site":       MustGetSite(ctx).ID,
			"start":      rng.Start,
			"end":        rng.End,
			"filter":     filterSQL,
			"no_session": zint.Uint128{},
			"col":        col,
			"limit":      limit + 1,
			"offset":     offset,
		})
	if len(h.Stats) > limit {
		h.More = true
		h.Stats = h.Stats[:limit]
	}
	return err
}
