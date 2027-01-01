package goatcounter

import (
	"context"
	"fmt"
	"strings"

	"zgo.at/errors"
	"zgo.at/zdb"
	"zgo.at/zstd/zint"
	"zgo.at/zstd/ztime"
	"zgo.at/zvalidate"
)

// Maximum number of steps in a funnel, and number of goals for a site.
const (
	maxFunnelSteps = 10
	maxGoals       = 50
)

type (
	// Goal is something people can do on a site, as one or more steps that need
	// to be done in order.
	Goal struct {
		Name string `json:"name"`

		// Path or event name for every step; "*" matches any text.
		Steps []string `json:"steps"`
	}

	// Funnel shows how many sessions reached every step.
	Funnel struct {
		// Total number of sessions, including those that didn't do any step.
		Sessions int          `json:"sessions"`
		Steps    []FunnelStep `json:"steps"`
	}
	FunnelStep struct {
		Path  string `json:"path"`
		Count int    `json:"count"` // Sessions that did this and all previous steps.
	}
)

func validateSteps(v *zvalidate.Validator, key string, steps []string) {
	if len(steps) == 0 || len(steps) > maxFunnelSteps {
		v.Appendf(key, "must have between 1 and %d steps", maxFunnelSteps)
	}
	for _, s := range steps {
		if strings.Trim(s, "* ") == "" {
			v.Append(key, "step can't be empty or match everything")
		}
		if len(s) > 2048 {
			v.Append(key, "step is too long")
		}
	}
}

var escapeLike = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`, `*`, `%`)

// Get the number of sessions that did all the steps in order. Other pages may be
// visited in between steps.
func (f *Funnel) Get(ctx context.Context, rng ztime.Range, steps []string) error {
	v := NewValidate(ctx)
	validateSteps(&v, "steps", steps)
	if v.HasErrors() {
		return v
	}

	// The materialized is needed to prevent SQLite from running the window
	// function again for every step.
	var (
		with = []string{`h as materialized (
			select session, path_id,
				row_number() over (partition by session order by created_at, hit_id) as pos
			from hits
			where
				site_id = :site and created_at >= :start and created_at <= :end and
				session is not null and session != :no_session
		)`}
		sel    = []string{`select 0 as step, count(distinct session) as count from h`}
		params = map[string]any{
			"site":       MustGetSite(ctx).ID,
			"start":      rng.Start,
			"end":        rng.End,
			"no_session": zint.Uint128{},
		}
	)
	for i, s := range steps {
		n := i + 1
		join := ""
		if n > 1 {
			join = fmt.Sprintf(`join s%[1]d on s%[1]d.session = h.session and h.pos > s%[1]d.pos`, n-1)
		}
		with = append(with, fmt.Sprintf(`s%[1]d as materialized (
			select h.session, min(h.pos) as pos
			from h
			%[2]s
			where h.path_id in (
				select path_id from paths where site_id = :site and lower(path) like lower(:step%[1]d) escape '\')
			group by h.session
		)`, n, join))
		sel = append(sel, fmt.Sprintf(`select %[1]d as step, count(*) as count from s%[1]d`, n))
		params[fmt.Sprintf("step%d", n)] = escapeLike.Replace(strings.TrimSpace(s))
	}

	var rows []struct {
		Step  int `db:"step"`
		Count int `db:"count"`
	}
	err := zdb.Select(ctx, &rows, "/* Funnel.Get */\nwith "+strings.Join(with, ",\n")+"\n"+
		strings.Join(sel, "\nunion all\n"), params)
	if err != nil {
		return errors.Wrap(err, "Funnel.Get")
	}

	f.Steps = make([]FunnelStep, len(steps))
	for i := range steps {
		f.Steps[i].Path = steps[i]
	}
	for _, r := range rows {
		if r.Step == 0 {
			f.Sessions = r.Count
		} else {
			f.Steps[r.Step-1].Count = r.Count
		}
	}
	return nil
}
