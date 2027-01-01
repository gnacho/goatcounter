package cron_test

import (
	"testing"
	"time"

	"zgo.at/goatcounter/v2"
	"zgo.at/goatcounter/v2/gctest"
	"zgo.at/zdb"
	"zgo.at/zstd/ztime"
)

func TestPurgeCampaignStats(t *testing.T) {
	ctx := gctest.DB(t)

	site := goatcounter.MustGetSite(ctx)
	now := time.Date(2019, 8, 31, 14, 42, 0, 0, time.UTC)
	gctest.StoreHits(ctx, t, false, []goatcounter.Hit{
		{Site: site.ID, CreatedAt: now, Path: "/purge", Query: "utm_campaign=one", FirstVisit: true},
		{Site: site.ID, CreatedAt: now, Path: "/keep", Query: "utm_campaign=two", FirstVisit: true},
	}...)

	var id goatcounter.PathID
	err := zdb.Get(ctx, &id, `select path_id from paths where path = '/purge'`)
	if err != nil {
		t.Fatal(err)
	}
	err = (&goatcounter.Hits{}).Purge(ctx, []goatcounter.PathID{id})
	if err != nil {
		t.Fatal(err)
	}

	var have goatcounter.HitStats
	err = have.ListCampaigns(ctx, ztime.NewRange(now).To(now), goatcounter.PathFilter{}, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(have.Stats) != 1 || have.Stats[0].Name != "two" {
		t.Errorf("wrong campaigns after purge: %+v", have.Stats)
	}
}
