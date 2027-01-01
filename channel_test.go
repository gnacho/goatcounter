package goatcounter_test

import (
	"testing"
	"time"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zstd/zint"
	"zgo.at/zstd/zjson"
	"zgo.at/zstd/ztest"
	"zgo.at/zstd/ztime"
)

func TestChannel(t *testing.T) {
	site := &Site{LinkDomain: "https://www.example.com"}
	tests := []struct {
		ref, scheme string
		campaign    bool
		want        string
	}{
		{"", "o", false, ChannelDirect},
		{"", "o", true, ChannelCampaign},
		{"chatgpt.com", "c", false, ChannelAI},
		{"chat.openai.com", "o", false, ChannelAI},
		{"www.perplexity.ai", "h", false, ChannelAI},
		{"gemini", "c", false, ChannelAI},
		{"gemini.google.com", "h", false, ChannelAI},
		{"Google", "g", false, ChannelSearch},
		{"www.bing.com/search", "h", false, ChannelSearch},
		{"www.reddit.com/r/claude", "h", false, ChannelSocial},
		{"com.reddit.frontpage", "o", false, ChannelSocial},
		{"Email", "g", false, ChannelEmail},
		{"newsletter", "c", true, ChannelEmail},
		{"google", "c", true, ChannelCampaign},
		{"Summer sale", "c", false, ChannelCampaign},
		{"example.com/page", "h", false, ChannelInternal},
		{"blog.example.com", "h", false, ChannelReferral},
		{"notreddit.com", "h", false, ChannelReferral},
		{"blog.example.org/chatgpt.com", "h", false, ChannelReferral},
	}
	for _, tt := range tests {
		if have := Channel(site, tt.ref, tt.scheme, tt.campaign); have != tt.want {
			t.Errorf("%q %q %t: have %q, want %q", tt.ref, tt.scheme, tt.campaign, have, tt.want)
		}
	}
}

func TestChannelInternalCname(t *testing.T) {
	cname := "stats.blog.example.com"
	for ref, want := range map[string]string{
		"blog.example.com/x":   ChannelInternal,
		"www.blog.example.com": ChannelInternal,
		"example.com":          ChannelReferral,
	} {
		if have := Channel(&Site{Cname: &cname}, ref, "h", false); have != want {
			t.Errorf("%q: have %q, want %q", ref, have, want)
		}
	}
}

func TestListChannels(t *testing.T) {
	ctx := gctest.DB(t)
	site := MustGetSite(ctx)
	site.Settings.Collect.Set(CollectHits)
	if err := site.Update(ctx); err != nil {
		t.Fatal(err)
	}
	now := ztime.Now(ctx).Add(-10 * time.Minute)
	s := func(n uint64) zint.Uint128 { return zint.Uint128{1, n} }

	gctest.StoreHits(ctx, t, false,
		// Only the first page counts, regardless of the order we store it in.
		Hit{Session: s(1), Path: "/b", Ref: "https://example.com/a", CreatedAt: now.Add(time.Minute)},
		Hit{Session: s(1), Path: "/a", Query: "utm_source=chatgpt.com", CreatedAt: now},
		Hit{Session: s(2), Path: "/a", Ref: "https://www.perplexity.ai", CreatedAt: now},
		Hit{Session: s(3), Path: "/a", Ref: "https://www.google.nl", CreatedAt: now},
		Hit{Session: s(4), Path: "event", Event: true, Ref: "https://www.google.nl", CreatedAt: now},
		Hit{Session: s(4), Path: "/b", CreatedAt: now.Add(time.Second)},
		Hit{Session: s(5), Path: "/b", CreatedAt: now.Add(-48 * time.Hour)})

	rng := ztime.NewRange(now.Add(-1 * time.Hour)).To(now.Add(1 * time.Hour))
	check := func(have HitStats, err error, want string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		if d := ztest.Diff(zjson.MustMarshalString(have), want, ztest.DiffJSON); d != "" {
			t.Error(d)
		}
	}

	var have HitStats
	err := have.ListChannels(ctx, rng, PathFilter{}, 10, 0)
	check(have, err, `{"more": false, "stats": [
		{"name": "ai", "count": 2}, {"name": "direct", "count": 1}, {"name": "search", "count": 1}]}`)

	err = have.ListChannels(ctx, rng, PathFilter{}, 1, 1)
	check(have, err, `{"more": true, "stats": [{"name": "direct", "count": 1}]}`)

	err = have.ListChannel(ctx, "ai", rng, PathFilter{}, 10, 0)
	check(have, err, `{"more": false, "stats": [
		{"name": "chatgpt.com", "count": 1}, {"name": "www.perplexity.ai", "count": 1}]}`)

	ids, err := FindPathIDs(ctx, []string{"/b"})
	if err != nil {
		t.Fatal(err)
	}
	err = have.ListChannels(ctx, rng, PathFilterFromIDs(ids), 10, 0)
	check(have, err, `{"more": false, "stats": [{"name": "direct", "count": 1}]}`)
}
