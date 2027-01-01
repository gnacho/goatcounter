package goatcounter

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"zgo.at/errors"
	"zgo.at/zdb"
	"zgo.at/zstd/zint"
	"zgo.at/zstd/ztime"
)

// Acquisition channels.
const (
	ChannelDirect   = "direct"
	ChannelSearch   = "search"
	ChannelAI       = "ai"
	ChannelSocial   = "social"
	ChannelEmail    = "email"
	ChannelCampaign = "campaign"
	ChannelReferral = "referral"
	ChannelInternal = "internal"
)

// Known sources by channel. This matches the domain and all subdomains.
var channelHosts = map[string]string{
	"chatgpt.com":             ChannelAI,
	"openai.com":              ChannelAI,
	"claude.ai":               ChannelAI,
	"perplexity.ai":           ChannelAI,
	"gemini.google.com":       ChannelAI,
	"bard.google.com":         ChannelAI,
	"notebooklm.google.com":   ChannelAI,
	"copilot.microsoft.com":   ChannelAI,
	"copilot.cloud.microsoft": ChannelAI,
	"deepseek.com":            ChannelAI,
	"mistral.ai":              ChannelAI,
	"grok.com":                ChannelAI,
	"meta.ai":                 ChannelAI,
	"you.com":                 ChannelAI,
	"phind.com":               ChannelAI,
	"poe.com":                 ChannelAI,
	"kimi.com":                ChannelAI,

	"bing.com":             ChannelSearch,
	"duckduckgo.com":       ChannelSearch,
	"ecosia.org":           ChannelSearch,
	"qwant.com":            ChannelSearch,
	"startpage.com":        ChannelSearch,
	"search.brave.com":     ChannelSearch,
	"kagi.com":             ChannelSearch,
	"baidu.com":            ChannelSearch,
	"naver.com":            ChannelSearch,
	"seznam.cz":            ChannelSearch,
	"sogou.com":            ChannelSearch,
	"so.com":               ChannelSearch,
	"ask.com":              ChannelSearch,
	"search.marginalia.nu": ChannelSearch,
	"mojeek.com":           ChannelSearch,
	"lens.google.com":      ChannelSearch,

	"reddit.com":           ChannelSocial,
	"com.reddit.frontpage": ChannelSocial,
	"facebook.com":         ChannelSocial,
	"fb.com":               ChannelSocial,
	"fb.me":                ChannelSocial,
	"instagram.com":        ChannelSocial,
	"threads.net":          ChannelSocial,
	"threads.com":          ChannelSocial,
	"twitter.com":          ChannelSocial,
	"x.com":                ChannelSocial,
	"t.co":                 ChannelSocial,
	"linkedin.com":         ChannelSocial,
	"lnkd.in":              ChannelSocial,
	"com.linkedin.android": ChannelSocial,
	"youtube.com":          ChannelSocial,
	"youtu.be":             ChannelSocial,
	"tiktok.com":           ChannelSocial,
	"pinterest.com":        ChannelSocial,
	"tumblr.com":           ChannelSocial,
	"vk.com":               ChannelSocial,
	"bsky.app":             ChannelSocial,
	"mastodon.social":      ChannelSocial,
	"fosstodon.org":        ChannelSocial,
	"discord.com":          ChannelSocial,
	"t.me":                 ChannelSocial,
	"web.telegram.org":     ChannelSocial,
	"web.whatsapp.com":     ChannelSocial,
	"lobste.rs":            ChannelSocial,
	"news.ycombinator.com": ChannelSocial,
	"quora.com":            ChannelSocial,

	"outlook.live.com":      ChannelEmail,
	"outlook.office.com":    ChannelEmail,
	"outlook.office365.com": ChannelEmail,
	"mail.proton.me":        ChannelEmail,
	"mail.google.com":       ChannelEmail,
}

// Known sources by name: the names we group referrers as, and values that are
// commonly used in utm_source.
var channelNames = map[string]string{
	"chatgpt":    ChannelAI,
	"openai":     ChannelAI,
	"claude":     ChannelAI,
	"perplexity": ChannelAI,
	"gemini":     ChannelAI,
	"copilot":    ChannelAI,
	"deepseek":   ChannelAI,
	"grok":       ChannelAI,

	"google":     ChannelSearch,
	"yandex":     ChannelSearch,
	"yahoo":      ChannelSearch,
	"baidu":      ChannelSearch,
	"bing":       ChannelSearch,
	"duckduckgo": ChannelSearch,

	"hacker news":        ChannelSocial,
	"telegram messenger": ChannelSocial,
	"telegram":           ChannelSocial,
	"slack chat":         ChannelSocial,
	"facebook":           ChannelSocial,
	"fb":                 ChannelSocial,
	"instagram":          ChannelSocial,
	"ig":                 ChannelSocial,
	"twitter":            ChannelSocial,
	"linkedin":           ChannelSocial,
	"reddit":             ChannelSocial,
	"youtube":            ChannelSocial,
	"tiktok":             ChannelSocial,
	"whatsapp":           ChannelSocial,
	"mastodon":           ChannelSocial,

	"email":      ChannelEmail,
	"e-mail":     ChannelEmail,
	"mail":       ChannelEmail,
	"newsletter": ChannelEmail,
}

// Channel gets the acquisition channel for a referrer.
//
// AI assistants, search engines, etc. are recognized even if they're set as a
// campaign, as e.g. ChatGPT adds "utm_source=chatgpt.com" to links. The
// exception is a link with utm_campaign, which someone must have added on
// purpose.
func Channel(site *Site, ref, scheme string, hasCampaign bool) string {
	ref = strings.ToLower(strings.TrimSpace(ref))
	if hasCampaign && channelNames[ref] != ChannelEmail {
		return ChannelCampaign
	}
	if ref == "" {
		return ChannelDirect
	}
	if c, ok := channelNames[ref]; ok {
		return c
	}

	host, _, _ := strings.Cut(ref, "/")
	if scheme != RefSchemeCampaign && isInternal(site, host) {
		return ChannelInternal
	}
	for h := host; h != ""; {
		if c, ok := channelHosts[h]; ok {
			return c
		}
		_, h, _ = strings.Cut(h, ".")
	}
	if scheme == RefSchemeCampaign {
		return ChannelCampaign
	}
	return ChannelReferral
}

// Report if this host is the site itself. Many people don't set the LinkDomain, so
// also get it from a custom domain such as stats.example.com.
func isInternal(site *Site, host string) bool {
	if site == nil {
		return false
	}
	host = strings.TrimPrefix(host, "www.")
	if site.LinkDomain != "" {
		d, _, _ := strings.Cut(strings.ToLower(site.LinkDomainURL(false)), "/")
		return host == strings.TrimPrefix(d, "www.")
	}
	if site.Cname == nil {
		return false
	}
	d := strings.ToLower(*site.Cname)
	for _, p := range []string{"stats.", "stat.", "analytics.", "goatcounter.", "gc.", "count."} {
		if strings.HasPrefix(d, p) {
			d = d[len(p):]
			break
		}
	}
	return host == strings.TrimPrefix(d, "www.")
}

// The first pageview of every session in the given time period.
//
// Hits without session aren't included, as there is no way to know what was the
// first one.
const sessionFirst = `
	first as (
		select * from (
			select
				hits.path_id, hits.ref_id, hits.campaign, hits.session,
				row_number() over (partition by hits.session order by hits.created_at, hits.hit_id) as n
			from hits
			join paths on paths.path_id = hits.path_id
			where
				hits.site_id = :site and hits.created_at >= :start and hits.created_at <= :end and
				paths.event = 0 and hits.session is not null and hits.session != :no_session
		) x
		where n = 1 and :filter
	)`

type sessionRef struct {
	Ref         string `db:"ref"`
	RefScheme   string `db:"ref_scheme"`
	HasCampaign int    `db:"has_campaign"`
	Count       int    `db:"count"`
}

func listSessionRefs(ctx context.Context, rng ztime.Range, pathFilter PathFilter) ([]sessionRef, error) {
	filterSQL, filterParams := pathFilter.SQL(ctx)
	var refs []sessionRef
	err := zdb.Select(ctx, &refs, `/* listSessionRefs */
		with `+sessionFirst+`,
		y as (
			select ref_id, case when campaign is null then 0 else 1 end as has_campaign, count(*) as count
			from first
			group by 1, 2
		)
		select coalesce(refs.ref, '') as ref, coalesce(refs.ref_scheme, 'o') as ref_scheme, has_campaign, count
		from y
		left join refs on refs.ref_id = y.ref_id`,
		filterParams, map[string]any{
			"site":       MustGetSite(ctx).ID,
			"start":      rng.Start,
			"end":        rng.End,
			"filter":     filterSQL,
			"no_session": zint.Uint128{},
		})
	return refs, err
}

// ListChannels lists the number of sessions per acquisition channel.
//
// This uses the referrer of the first page in a session; any pages after that
// usually have the site itself as the referrer.
func (h *HitStats) ListChannels(ctx context.Context, rng ztime.Range, pathFilter PathFilter, limit, offset int) error {
	refs, err := listSessionRefs(ctx, rng, pathFilter)
	if err != nil {
		return errors.Wrap(err, "HitStats.ListChannels")
	}
	var (
		site   = MustGetSite(ctx)
		counts = make(map[string]int)
	)
	for _, r := range refs {
		counts[Channel(site, r.Ref, r.RefScheme, r.HasCampaign == 1)] += r.Count
	}
	h.fromCounts(counts, limit, offset)
	return nil
}

// ListChannel lists the referrers for one channel.
func (h *HitStats) ListChannel(ctx context.Context, channel string, rng ztime.Range, pathFilter PathFilter, limit, offset int) error {
	refs, err := listSessionRefs(ctx, rng, pathFilter)
	if err != nil {
		return errors.Wrap(err, "HitStats.ListChannel")
	}
	var (
		site   = MustGetSite(ctx)
		counts = make(map[string]int)
	)
	for _, r := range refs {
		if Channel(site, r.Ref, r.RefScheme, r.HasCampaign == 1) == channel {
			counts[r.Ref] += r.Count
		}
	}
	h.fromCounts(counts, limit, offset)
	return nil
}

func (h *HitStats) fromCounts(counts map[string]int, limit, offset int) {
	h.More, h.Stats = false, make([]HitStat, 0, len(counts))
	for k, n := range counts {
		h.Stats = append(h.Stats, HitStat{Name: k, Count: n})
	}
	slices.SortFunc(h.Stats, func(a, b HitStat) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Name, b.Name))
	})
	h.Stats = h.Stats[min(max(offset, 0), len(h.Stats)):]
	if len(h.Stats) > limit {
		h.More, h.Stats = true, h.Stats[:limit]
	}
}
