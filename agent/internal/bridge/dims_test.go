package bridge

import (
	"context"
	"fmt"
	"testing"
	"time"

	"homelab-agent/internal/store"
	"homelab-agent/internal/traffic"
)

// attributedMinute holds more domains, rules and exits than the per-device
// tables keep, and traffic that no device row carries.
func attributedMinute(ts int64) *traffic.TrafficMinuteBucket {
	bk := traffic.NewActiveBucket(ts)
	bk.Classes = traffic.ClassStats{
		traffic.RouteClash:        {Down: 100, Conns: 1},
		traffic.RouteBypass:       {Down: 50, Conns: 1},
		traffic.RouteProxy:        {Down: 6000, Conns: 60},
		"exit:Video":              {Down: 6000, Conns: 60},
		traffic.RouteBlocked:      {Up: 7, Conns: 2},
		traffic.RouteUndetermined: {Down: 3, Conns: 1},
		traffic.RouteUnsourced:    {Down: 4, Conns: 1},
		traffic.RouteShortLived:   {Down: 900, Up: 90},
	}
	bk.DirectDown, bk.ProxyDown, bk.Conns, bk.TCPConns = 150, 6000, 66, 66
	bk.Countries = traffic.CountryStats{
		"JP": {Proxy: 4000, Down: 4000, Conns: 40, ProxyConns: 40},
		"CN": {Direct: 150, Down: 150, Conns: 2, DirectConns: 2},
	}
	const client = "192.0.2.10"
	bk.Clients[client] = &traffic.ClientBucketStat{DirectDown: 150, ProxyDown: 6000, OtherDown: 7, OtherUp: 7, Conns: 66, TCPConns: 66}
	domains := map[string]*traffic.DomainBucketStat{
		"both.invalid": {Down: 100, Conns: 2, Egress: "DIRECT", Rule: "Match", IsProxy: true, Mixed: true},
	}
	for i := range 60 {
		egress, rule := fmt.Sprintf("Node %02d", i), fmt.Sprintf("Domain (%02d)", i)
		domains[fmt.Sprintf("d%02d.invalid", i)] = &traffic.DomainBucketStat{Down: 100, Conns: 1, Egress: egress, Rule: rule, IsProxy: true}
		bk.Proxies[egress] = &traffic.ProxyBucketStat{Down: 100, Conns: 1, IsProxy: true, Chain: "Video → " + egress}
		bk.Rules[rule] = &traffic.RuleBucketStat{Down: 100, Conns: 1, Egress: egress, IsProxy: true}
	}
	bk.Proxies["REJECT"] = &traffic.ProxyBucketStat{Up: 7, Conns: 2}
	bk.Rules["Match"] = &traffic.RuleBucketStat{Down: 100, Conns: 2, Egress: "DIRECT", IsProxy: true, Mixed: true}
	bk.Rules["Ads"] = &traffic.RuleBucketStat{Up: 7, Conns: 2, Egress: "REJECT"}
	bk.Domains, bk.ClientDomains[client] = domains, domains
	return bk
}

func summaryOf(t *testing.T, tc *traffic.Collector, window string) (map[string]any, map[string]traffic.RouteRow, map[string]any) {
	t.Helper()
	res, _ := tc.Query(t.Context(), window, "", "", "", "", nil, nil, nil)
	if res["ok"] != true {
		t.Fatalf("%s: %+v", window, res)
	}
	rows := map[string]traffic.RouteRow{}
	for _, r := range res["routes"].([]traffic.RouteRow) {
		rows[r.ID] = r
	}
	return res["summary"].(map[string]any), rows, res
}

func TestAttributionSurvivesRestart(t *testing.T) {
	db := InitStore(t.TempDir())
	defer CloseStore(db)
	h := Host{DB: db, Traffic: traffic.NewCollectorWithMode(t.TempDir(), true)}
	ts := time.Now().Truncate(time.Minute).Add(-5 * time.Minute).Unix()
	if err := SyncSealedBucket(h, attributedMinute(ts)); err != nil {
		t.Fatal(err)
	}
	Hydrate(t.Context(), h)
	sum, rows, res := summaryOf(t, h.Traffic, "1h")
	if sum["totalDown"] != uint64(150+6000+3+4+900) || sum["totalUp"] != uint64(97) || sum["directDown"] != uint64(150) || sum["totalConns"] != uint32(66) {
		t.Errorf("totals: %+v", sum)
	}
	if rows["exit"].Group != "Video" || rows["exit"].Down != 6000 || rows[traffic.RouteShortLived].Total != 990 || rows[traffic.RouteBlocked].Total != 7 {
		t.Errorf("breakdown: %+v", rows)
	}
	if sum["uniqueRules"] != 62 || sum["uniqueProxies"] != 61 {
		t.Errorf("rules %v, exits %v", sum["uniqueRules"], sum["uniqueProxies"])
	}
	if jp := res["countries"].(traffic.CountryStats)["JP"]; jp.Proxy != 4000 || jp.ProxyConns != 40 {
		t.Errorf("region: %+v", jp)
	}
	for _, r := range res["topDomains"].([]traffic.TrafficRankRow) {
		if r.Mixed != (r.Key == "both.invalid") {
			t.Errorf("mixed mark: %+v", r)
		}
	}
	if c := res["topClients"].([]traffic.TrafficRankRow); len(c) != 1 || c[0].Total != 6164 || !c[0].Mixed {
		t.Errorf("device: %+v", c)
	}
}

func TestAttributionSurvivesHourlyCompaction(t *testing.T) {
	db := InitStore(t.TempDir())
	defer CloseStore(db)
	h := Host{DB: db}
	now := time.Now()
	hour := now.Add(-30 * time.Hour).Truncate(time.Hour)
	for i := range 2 {
		if err := SyncSealedBucket(h, attributedMinute(hour.Unix()+int64(i)*60)); err != nil {
			t.Fatal(err)
		}
	}
	// Rolls the minutes up into an hour and prunes them, being older than a day.
	if _, err := db.Maintain(context.Background(), now); err != nil {
		t.Fatal(err)
	}
	if left, err := db.LoadTrafficDims(t.Context(), store.GranularityMinute, 0, 0); err != nil || len(left) != 0 {
		t.Fatalf("minute sums were not pruned: %d %v", len(left), err)
	}
	hours, err := LoadHourlyRollups(t.Context(), db, hour.Unix(), hour.Unix()+3600)
	if err != nil || len(hours) != 1 {
		t.Fatal(hours, err)
	}
	hr := hours[0]
	if hr.DirectDown != 300 || hr.ProxyDown != 12000 || hr.Conns != 132 || hr.Classes[traffic.RouteShortLived].Down != 1800 || hr.Classes["exit:Video"].Down != 12000 {
		t.Errorf("hour: %+v", hr.Classes)
	}
	if len(hr.Rules) != 62 || len(hr.Proxies) != 61 {
		t.Errorf("rules %d, exits %d", len(hr.Rules), len(hr.Proxies))
	}
	if r := hr.Rules["Match"]; r == nil || !r.Mixed || r.Down != 200 {
		t.Errorf("mixed rule: %+v", r)
	}
	if r := hr.Rules["Ads"]; r == nil || r.Mixed || r.IsProxy || r.Egress != "REJECT" {
		t.Errorf("blocked rule: %+v", r)
	}
	if jp := hr.Countries["JP"]; jp.Proxy != 8000 || jp.Conns != 80 || jp.ProxyConns != 80 {
		t.Errorf("region: %+v", jp)
	}

	// The long window after a restart reads these hours back.
	h.Traffic = traffic.NewCollectorWithMode(t.TempDir(), true)
	WireHooks(h)
	Hydrate(t.Context(), h)
	sum, rows, res := summaryOf(t, h.Traffic, "7d")
	if sum["totalDown"] != uint64(2*(150+6000+3+4+900)) || rows[traffic.RouteBypass].Down != 100 || rows["exit"].Down != 12000 || sum["uniqueRules"] != 62 {
		t.Errorf("7d: %+v %+v", sum, rows)
	}
	if res["countries"].(traffic.CountryStats)["CN"].DirectConns != 4 {
		t.Errorf("7d regions: %+v", res["countries"])
	}
}

// An hour recorded half by a version without route classes must not lose that half.
func TestHourWithPartialAttribution(t *testing.T) {
	db := InitStore(t.TempDir())
	defer CloseStore(db)
	h := Host{DB: db}
	hour := time.Now().Add(-5 * time.Hour).Truncate(time.Hour)
	old := attributedMinute(hour.Unix())
	old.Classes = nil
	for _, bk := range []*traffic.TrafficMinuteBucket{old, attributedMinute(hour.Unix() + 60)} {
		if err := SyncSealedBucket(h, bk); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Maintain(t.Context(), time.Now()); err != nil {
		t.Fatal(err)
	}
	hours, err := LoadHourlyRollups(t.Context(), db, hour.Unix(), 0)
	if err != nil || len(hours) != 1 {
		t.Fatal(hours, err)
	}
	if hr := hours[0]; hr.ProxyDown != 12000 || hr.DirectDown != 300 || hr.Rules != nil || hr.Proxies != nil {
		t.Errorf("%d %d %v", hr.ProxyDown, hr.DirectDown, hr.Rules)
	}
}
