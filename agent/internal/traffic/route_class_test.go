package traffic

import (
	"net/netip"
	"testing"
	"time"
)

func routeConn(id, src, host string, down, up uint64, chains ...string) LiveConnection {
	c := LiveConnection{ID: id, Download: down, Upload: up, Chains: chains, Rule: "Match"}
	c.Metadata.SourceIP, c.Metadata.Host, c.Metadata.Network = src, host, "tcp"
	return c
}

// recordRoutes establishes a baseline, then records one sample of new connections.
func recordRoutes(t *testing.T, conns []LiveConnection, flows []DirectFlowEntry, totalDown, totalUp uint64) *Collector {
	t.Helper()
	tc := NewCollectorWithMode(t.TempDir(), true)
	start := time.Now()
	tc.RecordConnections(PollDeps{}, start.Add(-2*time.Second), ConnectionSnapshot{}, true)
	deps := PollDeps{PollDirectFlows: func(map[string]string, map[DirectFlowKey]struct{}, time.Time) []DirectFlowEntry { return flows }}
	tc.RecordConnections(deps, start, ConnectionSnapshot{DownloadTotal: totalDown, UploadTotal: totalUp, Connections: conns}, true)
	return tc
}

func queryRoutes(t *testing.T, tc *Collector) (map[string]RouteRow, map[string]any, map[string]any) {
	t.Helper()
	res, _ := tc.Query(t.Context(), "1h", "", "", "", "", nil, nil, nil)
	rows := map[string]RouteRow{}
	for _, r := range res["routes"].([]RouteRow) {
		key := r.ID
		if r.Group != "" {
			key += ":" + r.Group
		}
		rows[key] = r
	}
	return rows, res["summary"].(map[string]any), res
}

func TestRouteBreakdown(t *testing.T) {
	const client = "192.0.2.10"
	tc := recordRoutes(t, []LiveConnection{
		routeConn("direct", client, "a.invalid", 100, 10, "DIRECT", "Domestic"),
		routeConn("node1", client, "b.invalid", 200, 20, "Node 1", "Video", "Main"),
		routeConn("node2", client, "c.invalid", 300, 30, "Node 2", "Video"),
		routeConn("node3", client, "d.invalid", 40, 4, "Node 3"),
		routeConn("reject", client, "e.invalid", 5, 1, "REJECT", "Ads"),
		routeConn("drop", client, "f.invalid", 6, 1, "REJECT-DROP"),
		routeConn("empty", client, "g.invalid", 7, 1),
		routeConn("blank", client, "h.invalid", 8, 1, ""),
	}, []DirectFlowEntry{
		{Key: "k", SourceIP: client, DestinationIP: "192.0.2.80", Host: "i.invalid", Network: "TCP", DeltaDown: 1000, DeltaUp: 100, TotalDown: 1000, TotalUp: 100, IsNew: true, IsActive: true},
		{Key: "u", SourceIP: client, DestinationIP: "192.0.2.81", Host: "j.invalid", Network: "UDP", DeltaDown: 50, DeltaUp: 5, TotalDown: 50, TotalUp: 5, IsNew: true, IsActive: true, Undetermined: true},
	}, 666+4000, 68+400)

	rows, summary, res := queryRoutes(t, tc)
	want := map[string][2]uint64{
		RouteClash: {110, 1}, RouteBypass: {1100, 1},
		"exit:Video": {550, 2}, "exit:Node 3": {44, 1},
		RouteBlocked: {13, 2}, RouteUndetermined: {17, 2}, RouteUnsourced: {55, 1},
	}
	var total uint64
	for key, r := range rows {
		total += r.Total
		if key == RouteShortLived {
			if r.Down != 4000 || r.Up != 400 || r.Conns != nil {
				t.Errorf("short-lived traffic: %+v", r)
			}
			continue
		}
		if w, ok := want[key]; !ok || r.Conns == nil || r.Total != w[0] || uint64(*r.Conns) != w[1] {
			t.Errorf("%s: got %+v, want %v", key, r, w)
		}
	}
	if len(rows) != len(want)+1 {
		t.Errorf("rows: %+v", rows)
	}
	if sum := summary["totalDown"].(uint64) + summary["totalUp"].(uint64); total != sum {
		t.Errorf("breakdown adds up to %d, period total is %d", total, sum)
	}
	if summary["directDown"] != uint64(1100) || summary["proxyDown"] != uint64(540) || summary["otherDown"] != uint64(5+6+7+8+50+4000) {
		t.Errorf("summary: %+v", summary)
	}
	if summary["directConns"] != uint32(2) || summary["proxyConns"] != uint32(3) || summary["otherConns"] != uint32(5) || summary["totalConns"] != uint32(10) {
		t.Errorf("connections: %+v", summary)
	}
	if res["dataUpdatedAt"].(int64) == 0 {
		t.Error("no update time")
	}
	cs := tc.Current.Clients[client]
	if cs.DirectDown != 1100 || cs.ProxyDown != 540 || cs.OtherDown != 76 {
		t.Errorf("device: %+v", cs)
	}

	live := tc.LatestSummary()
	if live.UndeterminedConnections != 1 || live.DirectBytes != 110+1100 || live.ProxyBytes != 594 {
		t.Errorf("live: %d %v %v", live.UndeterminedConnections, live.DirectBytes, live.ProxyBytes)
	}
	for _, f := range live.Flows {
		if f.ID == "gw:u" && (f.Egress != UnknownEgress || f.RulePayload != unsourcedPayload) || f.ID == "empty" && f.Egress != UnknownEgress {
			t.Errorf("flow: %+v", f)
		}
	}

	// A drill-down has no breakdown of its own, but keeps its total complete.
	res, _ = tc.Query(t.Context(), "1h", client, "", "", "", nil, nil, nil)
	if _, ok := res["routes"]; ok || res["summary"].(map[string]any)["totalDown"] != uint64(1716) {
		t.Errorf("device query: %+v", res["summary"])
	}
	res, _ = tc.Query(t.Context(), "1h", "", "", "REJECT", "", nil, nil, nil)
	if s := res["summary"].(map[string]any); s["otherDown"] != uint64(5) || s["directDown"] != uint64(0) {
		t.Errorf("blocked exit counted as direct: %+v", s)
	}
}

func TestRowsBeforeTheSplitKeepTheirTotal(t *testing.T) {
	rows := routeRows(ClassStats{RouteClash: {Down: 10, Conns: 1}, RouteProxy: {Down: 5}, "exit:A": {Down: 5}}, 25, 0, 40, 0)
	got := map[string]uint64{}
	for _, r := range rows {
		got[r.ID] += r.Total
		if (r.ID == routeDirect || r.ID == RouteProxy) && r.Conns != nil {
			t.Errorf("%s: connections were never split", r.ID)
		}
	}
	if got[RouteClash] != 10 || got[routeDirect] != 30 || got[routeExit] != 5 || got[RouteProxy] != 20 {
		t.Fatal(got)
	}
}

func TestShortLivedTrafficBelongsToNoRoute(t *testing.T) {
	bk, tick := NewActiveBucket(0), newTrafficTickState()
	tick.proxyDown, tick.directDown, tick.unassignedDown = 600, 300, 100
	reconcileMihomoTotalsLocked(bk, 5000, 70, tick)
	if bk.DirectDown+bk.ProxyDown+bk.DirectUp+bk.ProxyUp != 0 || bk.Classes[RouteShortLived] != (ByteCounter{Down: 4000, Up: 70}) {
		t.Fatalf("%+v %+v", bk.Classes, bk)
	}
	reconcileMihomoTotalsLocked(bk, 10, 0, tick)
	if bk.Classes[RouteShortLived].Down != 4000 {
		t.Fatal("counter behind the samples must not wrap around")
	}
}

func TestRemoteDestinationLocatesOnlyDirect(t *testing.T) {
	conn := func(dst, remote string, chains ...string) LiveConnection {
		c := routeConn(remote+dst, "192.0.2.10", "app.invalid", 1, 0, chains...)
		c.Metadata.DestinationIP, c.Metadata.RemoteDestination = dst, remote
		return c
	}
	cases := []struct {
		name string
		conn LiveConnection
		want string
	}{
		{"no destination", conn("", "203.0.113.5", "DIRECT"), "JP"},
		{"fake-ip", conn("198.18.0.9", "203.0.113.5", "DIRECT", "Group"), "JP"},
		{"with port", conn("", "203.0.113.5:443", "DIRECT"), "JP"},
		{"IPv6 with port", conn("fdfe:dcba:9876::5", "[2001:db8::5]:443", "DIRECT"), "DE"},
		{"IPv6 in brackets", conn("", "[2001:db8::5]", "DIRECT"), "DE"},
		{"real destination wins", conn("198.51.100.7", "203.0.113.5", "DIRECT"), "US"},
		{"host name", conn("", "server.invalid", "DIRECT"), ""},
		{"private", conn("", "fd00::5", "DIRECT"), ""},
		{"proxied", conn("", "203.0.113.5", "Node", "Group"), ""},
		{"proxied fake-ip", conn("198.18.0.9", "203.0.113.5", "Node"), ""},
		{"blocked", conn("", "203.0.113.5", "REJECT"), ""},
		{"no chain", conn("", "203.0.113.5"), ""},
	}
	for _, c := range cases {
		geo := &countryResolver{budget: 10, lookup: func(ip netip.Addr) string {
			switch ip.String() {
			case "203.0.113.5":
				return "JP"
			case "2001:db8::5":
				return "DE"
			case "198.51.100.7":
				return "US"
			}
			t.Errorf("%s: looked up %s", c.name, ip)
			return ""
		}}
		s := ConnectionSnapshot{Connections: []LiveConnection{c.conn}}
		normalizeAndIndexMihomoConns(&s, geo)
		if got := s.Connections[0].country; got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestUDPSessionKeyHasNoDestination(t *testing.T) {
	udp := routeConn("u", "192.0.2.10", "", 1, 1, "Node")
	udp.Metadata.Network, udp.Metadata.SourcePort = "udp", 5000
	tcp := routeConn("t", "192.0.2.10", "", 1, 1, "Node")
	tcp.Metadata.SourcePort = 5001
	s := ConnectionSnapshot{Connections: []LiveConnection{udp, tcp}}
	tuples := normalizeAndIndexMihomoConns(&s, nil)
	if _, ok := tuples[DirectFlowKey{Proto: 17, Src: netip.MustParseAddr("192.0.2.10"), Sport: 5000}]; !ok || len(tuples) != 1 {
		t.Fatal(tuples)
	}
}

func TestMixedRows(t *testing.T) {
	a, b := "192.0.2.10", "192.0.2.11"
	tc := recordRoutes(t, []LiveConnection{
		routeConn("1", a, "both.invalid", 100, 0, "DIRECT"),
		routeConn("2", a, "both.invalid", 100, 0, "Node", "Group"),
		routeConn("3", b, "ads.invalid", 1, 0, "REJECT"),
		routeConn("4", b, "ads.invalid", 100, 0, "Node", "Group"),
		routeConn("5", b, "none.invalid", 1, 0),
	}, nil, 0, 0)
	res, _ := tc.Query(t.Context(), "1h", "", "", "", "", nil, nil, nil)
	find := func(list, key string) TrafficRankRow {
		for _, r := range res[list].([]TrafficRankRow) {
			if r.Key == key {
				return r
			}
		}
		t.Fatalf("%s has no %s", list, key)
		return TrafficRankRow{}
	}
	if r := find("topDomains", "both.invalid"); !r.Mixed {
		t.Errorf("domain: %+v", r)
	}
	if r := find("topRules", "Match"); !r.Mixed {
		t.Errorf("rule: %+v", r)
	}
	if r := find("topClients", a); !r.Mixed || r.IsProxy {
		t.Errorf("device on both routes: %+v", r)
	}
	// Blocked attempts do not make a proxied row mixed.
	if r := find("topDomains", "ads.invalid"); r.Mixed || !r.IsProxy || r.Egress != "Node" {
		t.Errorf("blocked and proxied: %+v", r)
	}
	if r := find("topClients", b); r.Mixed || !r.IsProxy {
		t.Errorf("proxied device: %+v", r)
	}
	if r := find("topDomains", "none.invalid"); r.IsProxy || r.Mixed || r.Egress != UnknownEgress {
		t.Errorf("no chain: %+v", r)
	}
	if r := find("topProxies", "DIRECT"); r.IsProxy {
		t.Errorf("direct exit: %+v", r)
	}

	// One minute direct, another proxied: mixed across minutes, frozen or not.
	x, y := NewActiveBucket(0), NewActiveBucket(60)
	x.Domains["d"] = &DomainBucketStat{Down: 1, Egress: "DIRECT"}
	y.Domains["d"] = &DomainBucketStat{Down: 1, Egress: "Node", IsProxy: true}
	merged := mergeBuckets(x, y)
	if !merged.Domains["d"].Mixed {
		t.Error("merge lost the direct half")
	}
	if hr := buildHourlyRollup(0, []*TrafficMinuteBucket{FreezeMinute(merged)}); !hr.TopDomains[0].Mixed {
		t.Error("frozen minute lost the mixed mark")
	}
}

func TestLiveRatesOneClientKey(t *testing.T) {
	const ip = "192.0.2.10"
	for _, mac := range []string{"", "02:00:00:00:00:10"} {
		tc := recordRoutes(t, nil, nil, 0, 0)
		tick := newTrafficTickState()
		tc.recordMihomoConnsLocked(ConnectionSnapshot{Connections: []LiveConnection{routeConn("a", ip, "a.invalid", 10, 2, "DIRECT")}}, false, map[string]string{ip: mac}, tick)
		recordDirectFlowsLocked(tc.Current, []DirectFlowEntry{{SourceIP: ip, ClientMAC: mac, DeltaDown: 20, DeltaUp: 3}}, tick)
		key := mac
		if key == "" {
			key = ip
		}
		if len(tick.clientDown) != 1 || len(tick.clientUp) != 1 || tick.clientDown[key] != 30 || tick.clientUp[key] != 5 {
			t.Fatalf("down=%v up=%v", tick.clientDown, tick.clientUp)
		}
	}
}
