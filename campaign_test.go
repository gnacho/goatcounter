package goatcounter_test

import (
	"testing"

	. "zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
)

// Sites can have campaigns with the same name.
func TestCampaignSites(t *testing.T) {
	ctx1 := gctest.DB(t)
	ctx2 := gctest.Site(ctx1, t, nil, nil)
	id1, id2 := MustGetSite(ctx1).ID, MustGetSite(ctx2).ID
	if id1 == id2 {
		t.Fatal("same site")
	}

	// Two visits each, as the campaign is only cached after the second.
	for range 2 {
		gctest.StoreHits(ctx1, t, false, Hit{Path: "/a", Query: "utm_campaign=news", FirstVisit: true})
	}
	for range 2 {
		gctest.StoreHits(ctx2, t, false, Hit{Path: "/a", Query: "utm_campaign=news", FirstVisit: true})
	}

	var n int
	err := zdb.Get(ctx1, &n, `select count(*) from campaign_stats
		join campaigns using (campaign_id) where campaign_stats.site_id != campaigns.site_id`)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d rows use the campaign of another site", n)
	}

	err = zdb.Get(ctx1, &n, `select coalesce(sum(count), 0) from campaign_stats`)
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Errorf("%d visits in campaign_stats, want 4", n)
	}
}
