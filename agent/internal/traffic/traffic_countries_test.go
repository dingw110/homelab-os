package traffic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestCountryBudgetAndSpecialAddresses(t *testing.T) {
	calls := 0
	r := &countryResolver{budget: countryLookupBudget, lookup: func(ip netip.Addr) string {
		calls++
		if ip == netip.MustParseAddr("1.1.1.1") {
			return "CLOUDFLARE"
		}
		if ip.Is6() {
			return "ZZ"
		}
		return "JP"
	}}
	special := []netip.Addr{
		netip.MustParseAddr("::1"),
		netip.AddrFrom4([4]byte{10, 0, 0, 1}),
		netip.MustParseAddr("100.64.1.5"),
		netip.MustParseAddr("198.18.0.2"),
		netip.AddrFrom16([16]byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff, 192, 168, 1, 1}),
		netip.MustParseAddr("fd12::1"),
		netip.MustParseAddr("fe80::1"),
		netip.MustParseAddr("224.0.0.1"),
	}
	for _, addr := range special {
		if r.resolve(addr) != "" {
			t.Fatal(addr)
		}
	}
	if calls != 0 || r.resolve(netip.MustParseAddr("1.1.1.1")) != "" {
		t.Fatal("special IP reached resolver")
	}
	if r.resolve(netip.MustParseAddr("2400::1")) != "" || r.resolve(netip.MustParseAddr("::ffff:8.8.8.8")) != "JP" {
		t.Fatal("mapped addresses")
	}
	for i := 0; i < countryCacheSize+100; i++ {
		r.resolve(netip.AddrFrom4([4]byte{8, 9, byte(i >> 8), byte(i)}))
	}
	if calls != countryLookupBudget || r.resolve(netip.MustParseAddr("8.8.8.8")) != "JP" || r.resolve(netip.MustParseAddr("2400::1")) != "" {
		t.Fatal("cache hit, miss or budget")
	}
	r.budget = countryCacheSize + 100
	for i := 0; i < countryCacheSize+100; i++ {
		r.resolve(netip.AddrFrom4([4]byte{8, 10, byte(i >> 8), byte(i)}))
	}
	if len(r.cache) != countryCacheSize {
		t.Fatal("unbounded cache")
	}
	path := filepath.Join(t.TempDir(), "corrupt")
	if err := os.WriteFile(path, []byte("invalid"), 0600); err != nil || readCountryDB(path) != nil {
		t.Fatal("invalid database")
	}
}

func TestCountriesBeforeRankingAndAfterRestart(t *testing.T) {
	var round atomic.Int32
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := round.Load()
		if n == 0 {
			fmt.Fprint(w, `{"connections":[],"downloadTotal":1}`)
			return
		}
		fmt.Fprintf(w, `{"connections":[
    {"id":"direct","chains":["DIRECT"],"download":%d,"metadata":{"destinationIP":"8.8.8.8"}},
    {"id":"node","chains":["US-Exit"],"download":%d,"metadata":{"destinationIP":"8.8.8.8"}},
    {"id":"blocked","chains":["REJECT"],"download":100,"metadata":{"destinationIP":"8.8.8.8"}},
    {"id":"unassigned","chains":[],"download":100,"metadata":{"destinationIP":"8.8.8.8"}},
    {"id":"fake","chains":["US-Exit"],"download":100,"metadata":{"destinationIP":"198.18.0.1"}},
    {"id":"name","chains":["US-Exit"],"download":100,"metadata":{"host":"example.org"}}
   ],"downloadTotal":%d}`, 10*n, 20*n, 400+30*n)
	}))
	defer core.Close()
	d := t.TempDir()
	tc := NewCollectorWithMode(d, false)
	tc.countries.Store(&countryResolver{lookup: func(ip netip.Addr) string { return "JP" }})
	deps := PollDeps{
		FetchConnections: func() (*http.Response, error) {
			return core.Client().Get(core.URL + "/connections")
		},
	}
	for n := int32(0); n < 3; n++ {
		round.Store(n)
		tc.LastPoll = time.Now().Add(-2 * time.Second)
		tc.PollOnce(deps)
	}
	sum := func(c *Collector, client, proxy string) CountryStats {
		var x struct {
			Countries CountryStats `json:"countries"`
		}
		if err := json.Unmarshal(c.QueryJSON(t.Context(), "1h", client, "", proxy, "", nil, nil, nil), &x); err != nil {
			t.Fatal(err)
		}
		return x.Countries
	}
	want := CountryStat{Direct: 20, Proxy: 40, Down: 60, Up: 0, Conns: 2, DirectConns: 1, ProxyConns: 1}
	if got := sum(tc, "", ""); len(got) != 1 || got["JP"] != want {
		t.Fatal(got)
	}
	var rateCheck struct {
		CountryRates map[string]CountryLiveRate `json:"countryRates"`
	}
	if err := json.Unmarshal(tc.QueryJSON(t.Context(), "1h", "", "", "", "", nil, nil, nil), &rateCheck); err != nil {
		t.Fatal(err)
	}
	if lr, ok := rateCheck.CountryRates["JP"]; !ok || lr.DownBps <= 0 || lr.ActiveConns != 2 {
		t.Fatalf("expected live country rate for JP, got %+v", rateCheck.CountryRates)
	}
	if len(sum(tc, "192.0.2.1", "")) != 0 || len(sum(tc, "", "DIRECT")) != 0 {
		t.Fatal("global stats leaked through drill-down")
	}
	bucket := NewActiveBucket(time.Now().Add(-5*time.Minute).Unix() / 60 * 60)
	bucket.Countries.add("JP", want)
	cp := cloneBucket(bucket)
	cp.Countries.add("JP", want)
	if bucket.Countries["JP"] != want || mergeBuckets(bucket, bucket).Countries["JP"] != cp.Countries["JP"] {
		t.Fatal("merge or alias")
	}
	if err := tc.AppendSealedBucket(bucket); err != nil {
		t.Fatal(err)
	}
	next := NewCollectorWithMode(d, false)
	next.Sealed[bucket.MinuteUnix] = FreezeMinute(next.Sealed[bucket.MinuteUnix])
	if got := sum(next, "", ""); got["JP"] != want {
		t.Fatal("freeze/reload", got)
	}
}

func TestCountryFromGatewayDirectFlow(t *testing.T) {
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"connections":[],"downloadTotal":1}`)
	}))
	defer core.Close()
	tc := NewCollectorWithMode(t.TempDir(), false)
	tc.countries.Store(&countryResolver{lookup: func(ip netip.Addr) string {
		if ip.String() != "8.8.8.8" {
			t.Error("expected fixture destination")
		}
		return "DE"
	}})
	var step int
	deps := PollDeps{
		FetchConnections: func() (*http.Response, error) {
			return core.Client().Get(core.URL + "/connections")
		},
		PollDirectFlows: func(_ map[string]string, _ map[DirectFlowKey]struct{}, now time.Time) []DirectFlowEntry {
			step++
			if step == 1 {
				return []DirectFlowEntry{{
					Key: "k1", ClientMAC: "02:00:00:00:01:AA", SourceIP: "192.0.2.10",
					DestinationIP: "8.8.8.8", DestinationPort: 443, Network: "TCP",
					FirstSeen: now, IsNew: true, IsActive: true,
				}}
			}
			return []DirectFlowEntry{{
				Key: "k1", ClientMAC: "02:00:00:00:01:AA", SourceIP: "192.0.2.10",
				DestinationIP: "8.8.8.8", DestinationPort: 443, Network: "TCP",
				FirstSeen: now, DeltaDown: 40, DeltaUp: 20, TotalDown: 240, TotalUp: 120, IsActive: true,
			}}
		},
	}
	for i := 0; i < 2; i++ {
		tc.LastPoll = time.Now().Add(-2 * time.Second)
		tc.PollOnce(deps)
	}
	res, _ := tc.Query(t.Context(), "1h", "", "", "", "", nil, nil, nil)
	if got := res["countries"].(CountryStats)["DE"]; got.Direct != 60 || got.Proxy != 0 {
		t.Fatal(got)
	}
}

// The panel shows where the destination server is. The flag in a node's name
// tells where the exit is, so it must not stand in for it.
func TestProxyExitIsNotTheDestinationRegion(t *testing.T) {
	var round atomic.Int32
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := round.Load()
		if n == 0 {
			fmt.Fprint(w, `{"connections":[],"downloadTotal":1}`)
			return
		}
		fmt.Fprintf(w, `{"connections":[
			{"id":"p1","chains":["🇺🇸 US1 Reality","Proxy"],"download":%d,"metadata":{"host":"api.example.com","destinationIP":"198.18.0.5"}}
		],"downloadTotal":%d}`, 50*n, 50*n)
	}))
	defer core.Close()
	tc := NewCollectorWithMode(t.TempDir(), false)
	deps := PollDeps{
		FetchConnections: func() (*http.Response, error) {
			return core.Client().Get(core.URL + "/connections")
		},
	}
	for n := int32(0); n < 3; n++ {
		round.Store(n)
		tc.LastPoll = time.Now().Add(-2 * time.Second)
		tc.PollOnce(deps)
	}
	res, _ := tc.Query(t.Context(), "1h", "", "", "", "", nil, nil, nil)
	if got := res["countries"].(CountryStats); len(got) != 0 {
		t.Fatalf("exit node located the destination: %+v", got)
	}
	topDomains := res["topDomains"].([]TrafficRankRow)
	if len(topDomains) != 1 || topDomains[0].Country != "" {
		t.Fatalf("exit node located the domain: %+v", topDomains)
	}
}

func TestInferDomainCountryCIDRPrefix(t *testing.T) {
	r := &countryResolver{
		lookup: func(ip netip.Addr) string {
			if ip == netip.MustParseAddr("203.0.113.0") {
				return "JP"
			}
			return ""
		},
	}
	if got := inferDomainCountry("203.0.113.0/24", "", r); got != "JP" {
		t.Fatalf("inferDomainCountry(/24) = %q, want JP", got)
	}
}
