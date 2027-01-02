package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func routerSample(t *testing.T, file string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/router/" + file)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRouterFixtures(t *testing.T) {
	var methods []string
	run := func(cmd string, args ...string) ([]byte, error) {
		switch cmd {
		case "ubus":
			if len(args) != 4 || args[0] != "call" || args[1] != "qmodem" || args[3] != `{"config_section":"2_1"}` {
				t.Fatal("unexpected qmodem arguments")
			}
			methods = append(methods, args[2])
			return routerSample(t, "qmodem-"+args[2]+".json"), nil
		case "uci":
			b := routerSample(t, "uci-"+args[1]+".txt")
			if args[1] == "wireless" {
				return []byte(strings.ReplaceAll(string(b), "key=''", "key='secret-test'")), nil
			}
			// Synthetic static lease.
			return append(b, []byte("\ndhcp.example=host\ndhcp.example.mac='02:00:00:00:00:02'\ndhcp.example.ip='192.0.2.2'\n")...), nil
		case "iw":
			return routerSample(t, "iw-dev.txt"), nil
		case "iwinfo":
			return routerSample(t, "iwinfo-phy0-ap0-assoclist.txt"), nil
		}
		t.Fatal(cmd)
		return nil, nil
	}
	s := collectRouter(&config.ModemConfig{Backend: "qmodem", Section: "2_1"}, run, routerSample(t, "dhcp-leases.txt"), time.Unix(1798722645, 0))
	if strings.Join(methods, ",") != "cell_info,base_info,sim_info,get_lockband,get_network_prefer,get_stats,dial_status" {
		t.Fatal(methods)
	}
	m := s.Modem
	if m == nil || m.Temperature == nil || *m.Temperature != 43.5 || len(m.Carriers) != 2 || !m.Carriers[1].CA || m.Carriers[0].Signal["RSRP"] != "-87" || m.Carriers[0].Signal["BAND"] != "41 / 28" {
		t.Fatal("missing primary or aggregated carrier readings")
	}
	if len(m.Failed) > 0 || len(m.Bands["NR"]) == 0 || len(m.Prefer) != 2 || m.Running == nil || !*m.Running || m.RX == nil || m.TX == nil || *m.RX != 70110815 || *m.TX != 453327612 {
		t.Fatalf("unexpected modem results, failed methods %v", m.Failed)
	}
	if len(s.Wifi) != 2 || s.Wifi[0].Iface != "phy0-ap0" || !s.Wifi[1].Enabled {
		t.Fatalf("unexpected Wi-Fi readings for %d radios", len(s.Wifi))
	}
	if s.DHCP.Start != "100" || s.DHCP.Limit != "150" || s.DHCP.LeaseTime != "12h" || len(s.DHCP.Active) != 1 || len(s.DHCP.Static) != 1 {
		t.Fatal("unexpected DHCP pool or lease counts")
	}
	b, _ := json.Marshal(s)
	for _, private := range []string{"cell id", "physical cell id", "arfcn", "tac", "100000001", "101 / 102", "99999991", "99999992", "000001", "secret-test", "dns_redirect", "password", "000000000001234", `"imei"`, "imsi", "iccid", "phone"} {
		if strings.Contains(strings.ToLower(string(b)), private) {
			t.Fatal(private)
		}
	}
}

func TestRouterDisabledAndErrors(t *testing.T) {
	calls := 0
	run := func(cmd string, args ...string) ([]byte, error) {
		if cmd == "ubus" {
			calls++
		}
		return nil, errors.New("secret-test")
	}
	for _, cfg := range []*config.ModemConfig{config.Default().Modem, {Backend: "other", Section: "2_1"}, {Backend: "qmodem", Section: "bad/"}} {
		site := config.Default()
		site.Modem = cfg
		site.Normalize()
		if collectRouter(site.Modem, run, nil, time.Now()).Modem != nil || calls != 0 {
			t.Fatal("unexpected modem polling")
		}
	}
	m := readModem("2_1", run)
	if len(m.Failed) != 7 || m.Running != nil || m.TX != nil {
		t.Fatalf("unexpected modem results, failed methods %v", m.Failed)
	}
	if !m.decodeCells([]byte(`{"modem_info":[{"key":"NR5G-SA RSRP","value":-94},{"key":"SS-RSRP","value":-91},{"key":"IMEI","value":"secret-test"}]}`)) || len(m.Carriers) != 2 || m.Carriers[0].Signal["RSRP"] != "-94" || m.Carriers[1].Signal["SS-RSRP"] != "-91" {
		t.Fatal("SA signal missing")
	}
	b, _ := json.Marshal(m)
	if strings.Contains(string(b), "secret-test") {
		t.Fatal("private data exposed")
	}
}

func TestRouterStatusReadOnly(t *testing.T) {
	a := rhcNewAgent(t, "")
	a.routerStatus.at = time.Now()
	a.routerStatus.data.DHCP.Start = "123"
	mux := http.NewServeMux()
	a.registerRoutes(mux)
	request := func(method string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/api/v1/router/status", nil))
		return w
	}
	for _, method := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		if w := request(method); w.Code != 405 || !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), "method_not_allowed") {
			t.Fatal(method)
		}
	}
	if w := request("GET"); w.Code != 200 || !strings.Contains(w.Body.String(), "123") || strings.Contains(w.Body.String(), "modem") {
		t.Fatal("invalid cached response")
	}
	a.routerStatus.flight = &routerFlight{done: make(chan struct{}), err: context.DeadlineExceeded}
	close(a.routerStatus.flight.done)
	if w := request("GET"); w.Code != 200 || !strings.Contains(w.Body.String(), "123") {
		t.Fatal("valid cache bypassed")
	}
	a.routerStatus.at = time.Time{}
	if w := request("GET"); w.Code != 503 || !json.Valid(w.Body.Bytes()) || !strings.Contains(w.Body.String(), "service_unavailable") {
		t.Fatal("missing JSON collection error")
	}
}

func TestRouterIdentities(t *testing.T) {
	const mac = "02:00:00:00:00:01"
	// Synthetic iwinfo station connected without an IPv4 lease.
	aps := parseLocalStations("02:00:00:00:00:02  -52 dBm / -95 dBm (SNR 43)  20 ms ago\n RX: 120 MBit/s", RadioTelemetry{Iface: "phy0-ap0", Band: "2.4 GHz"})
	v6 := parseLANv6(string(routerSample(t, "ip-6-neigh.txt")))
	clients := map[string]*ClientTelemetry{mac: {MAC: mac, IP: "198.51.100.146", Hostname: "device-1"}}
	mergeIPv4NeighborLines(string(routerSample(t, "ip-neigh.txt")), clients, nil, aps, nil, config.Default())
	mergeLocalIdentities(clients, aps, v6, nil, nil, map[string]bool{})
	if len(clients) != 2 || len(v6) != 3 || !clients[mac].Online || clients[mac].IP != "198.51.100.146" || aps["02:00:00:00:00:02"].SignalDbm != -52 {
		t.Fatal("lost station or dual-stack client")
	}
	a := rhcNewAgent(t, "")
	names, macs := map[string]string{}, map[string]string{}
	applyIPv6NeighborsAndSwap(a, clients, names, macs, map[string]string{}, nil, v6)
	if macs["2001:db8:1::11"] != mac || names["2001:db8:2::11"] != "device-1" {
		t.Fatal("missing IPv6 mapping")
	}
}

func TestRouterCacheLifetime(t *testing.T) {
	var cache routerStatusCache
	viewer, cancel := context.WithCancel(t.Context())
	started, release := make(chan struct{}), make(chan struct{})
	collect := func(ctx context.Context) routerSnapshot {
		close(started)
		<-release
		if ctx.Err() != nil {
			t.Error("viewer canceled collection")
		}
		return routerSnapshot{DHCP: dhcpStatus{Start: "42"}}
	}
	result := make(chan error, 1)
	go func() { _, err := cache.get(viewer, t.Context(), collect); result <- err }()
	<-started
	cancel()
	if !errors.Is(<-result, context.Canceled) {
		t.Fatal("aborted viewer did not return")
	}
	close(release)
	got, err := cache.get(t.Context(), t.Context(), collect)
	if err != nil || got.DHCP.Start != "42" {
		t.Fatal("second viewer lost snapshot")
	}
	cache.at = time.Now().Add(-11 * time.Second)
	got, err = cache.get(t.Context(), t.Context(), func(context.Context) routerSnapshot { return routerSnapshot{DHCP: dhcpStatus{Start: "43"}} })
	if err != nil || got.DHCP.Start != "43" {
		t.Fatal("expired snapshot not refreshed")
	}
	cache.at = time.Time{}
	_, err = cache.get(t.Context(), viewer, func(context.Context) routerSnapshot { return routerSnapshot{} })
	if err == nil || !cache.at.IsZero() || cache.data.DHCP.Start != "43" {
		t.Fatal("failed refresh poisoned cache")
	}
}

func TestRouterCarriersAndPartialFailure(t *testing.T) {
	var m modemStatus
	if !m.decodeCells(routerSample(t, "qmodem-synthetic-lte.json")) || len(m.Carriers) != 2 || m.Carriers[0].Signal["RSRP"] != "-91" || m.Carriers[1].Signal["BAND"] != "7" || m.Carriers[1].Signal["RSRP"] != "-101" {
		t.Fatal("repeated LTE metrics merged")
	}
	n := readModem("demo", func(_ string, args ...string) ([]byte, error) {
		switch args[2] {
		case "cell_info":
			return routerSample(t, "qmodem-synthetic-nsa.json"), nil
		case "get_stats":
			return nil, errors.New("offline")
		default:
			return routerSample(t, "qmodem-"+args[2]+".json"), nil
		}
	})
	if strings.Join(n.Failed, ",") != "get_stats" || n.RX != nil || n.Running == nil || len(n.Carriers) != 2 {
		t.Fatal("partial failure discarded data")
	}
	lte, nr := n.Carriers[0], n.Carriers[1]
	if lte.Technology != "LTE" || lte.Signal["RSSI"] != "-76" || lte.Signal["RSRP"] != "-90" || nr.Technology != "NR5G-NSA" || nr.Signal["RSRP"] != "-97" || nr.Signal["SS-RSRP"] != "-98" || len(nr.Signal) != 2 {
		t.Fatal("LTE and NSA readings mixed")
	}
}

func TestRouterRadioAndDHCP(t *testing.T) {
	for _, flag := range []string{"ignore='1'", "dhcpv4='disabled'"} {
		run := func(cmd string, args ...string) ([]byte, error) {
			switch cmd + " " + strings.Join(args, " ") {
			case "uci show dhcp":
				return []byte("dhcp.lan=dhcp\ndhcp.lan." + flag + "\n"), nil
			case "uci show wireless":
				return []byte(strings.ReplaceAll(string(routerSample(t, "uci-wireless.txt")), "example-ssid-1", "家")), nil
			case "iw dev":
				return []byte(strings.ReplaceAll(string(routerSample(t, "iw-dev.txt")), "example-ssid-1", `\xe5\xae\xb6`)), nil
			default:
				t.Fatalf("unexpected radio query %s", cmd)
			}
			return nil, errors.New("unavailable")
		}
		s := collectRouter(nil, run, nil, time.Now())
		if s.DHCP.Enabled == nil || *s.DHCP.Enabled || len(s.Wifi) != 2 || s.Wifi[0].Iface != "phy0-ap0" {
			t.Fatalf("disabled DHCP or escaped SSID mismatch (%s)", flag)
		}
	}
}

func TestRouterIPv6Evidence(t *testing.T) {
	const mac = "02:00:00:00:00:01"
	for _, state := range []string{"STALE", "DELAY", "PROBE", "REACHABLE"} {
		v6 := parseLANv6("2001:db8::1 lladdr " + mac + " " + state)
		rows := map[string]*ClientTelemetry{}
		mergeLocalIdentities(rows, nil, v6, nil, nil, map[string]bool{})
		if (rows[mac] != nil) != (state != "STALE") {
			t.Fatalf("unexpected row for %s", state)
		}
		rows = map[string]*ClientTelemetry{}
		mergeLocalIdentities(rows, nil, v6, nil, map[string]string{mac: "demo"}, map[string]bool{})
		c := rows[mac]
		if c == nil || c.Online != (state != "STALE") || !c.FixedIP || c.Hostname != "demo" || c.Band != "wired" || c.UplinkNode != "router" {
			t.Fatalf("incorrect static identity for %s", state)
		}
	}
}

func TestRouterPlaceholderCarrierBoundary(t *testing.T) {
	var m modemStatus
	if !m.decodeCells([]byte(`{"modem_info":[{"key":"Band","value":"-"},{"key":"RSRP","value":-90},{"key":"Band","value":78},{"key":"RSRP","value":-97}]}`)) || len(m.Carriers) != 2 {
		t.Fatal("expected two carriers")
	}
	first, second := m.Carriers[0].Signal, m.Carriers[1].Signal
	if len(first) != 1 || first["RSRP"] != "-90" || second["BAND"] != "78" || second["RSRP"] != "-97" {
		t.Fatal("band crossed carrier boundary")
	}
}

func TestRouterZeroPreference(t *testing.T) {
	var m modemStatus
	if !m.decodePrefer([]byte(`{"network_prefer":{"3G":0,"4G":"0","5G":"0"}}`)) || len(m.Prefer) != 0 || m.decodePrefer([]byte(`{}`)) {
		t.Fatal("empty preferences confused with missing response")
	}
}

func TestRouterDepartedStation(t *testing.T) {
	const mac = "02:00:00:00:00:01"
	now := time.Unix(1700000000, 0)
	departed := now.Add(time.Second)
	after := departed.Add(apFresh + time.Second)
	station := ""
	run := func(name string, args ...string) ([]byte, error) {
		if len(args) == 0 {
			return []byte(localInfoSample), nil
		}
		if args[0] == "wlan0" {
			return []byte(station), nil
		}
		return nil, nil
	}
	site := config.Default()
	site.LANSubnet = "192.0.2.0/24"
	site.Normalize()
	for _, tc := range []struct {
		ip     string
		leased bool
	}{
		{"2001:db8::1", false}, {"192.0.2.1", false}, {"192.0.2.1", true},
	} {
		var a Agent
		poll := func(at time.Time) {
			a.wireless.apClients = a.wireless.local.read(at, run).clients
		}
		var raw []byte
		if tc.leased {
			raw = []byte("1700003600 " + mac + " 192.0.2.1 demo *")
		}
		conns := map[string]int{tc.ip: 3}
		line := tc.ip + " dev br-lan lladdr " + mac + " STALE"
		client := func(at, modified time.Time) ClientTelemetry {
			t.Helper()
			rows, leased, aps := a.wireless.readDHCPLeases(raw, at, modified, nil, conns)
			var v6 map[string]lanV6
			reach := map[string]bool{}
			var failed map[string]bool
			if strings.Contains(tc.ip, ":") {
				v6 = parseLANv6(line)
			} else {
				reach, failed, _ = mergeIPv4NeighborLines(line, rows, nil, aps, conns, site)
			}
			mergeLocalIdentities(rows, aps, v6, conns, nil, reach)
			best := selectBestClientsByIP(rows, aps, leased, reach, failed)
			list, _, _, _ := buildClientsAndIPv4Maps(&a, rows, best, aps, reach)
			if len(list) != 1 || list[0].MAC != mac || list[0].Conns != 3 {
				t.Fatalf("%+v: %+v", tc, list)
			}
			return list[0]
		}
		station = mac + " -50 dBm"
		poll(now)
		connected := client(now, now)
		if !connected.Online || connected.Band == "" || connected.Band == "wired" {
			t.Fatal(connected)
		}
		station = ""
		for _, at := range []time.Time{departed, after} {
			poll(at)
			if _, ok := a.wireless.apClients[mac]; ok != at.Equal(departed) {
				t.Fatal("unexpected grace lifetime")
			}
			if c := client(at, at); c.Online || c.Band != connected.Band || c.Interface != connected.Interface {
				t.Fatalf("%+v at %v: %+v", tc, at, c)
			}
		}
		if tc.leased {
			raw = []byte("1700007200 " + mac + " 192.0.2.1 demo *")
			if client(after, departed).Online {
				t.Fatal("lease not newer than departure")
			}
			raw = []byte("1700010800 " + mac + " 192.0.2.1 demo *")
		} else {
			station = mac + " -50 dBm"
			poll(after.Add(time.Second))
		}
		if c := client(after.Add(time.Second), after); !c.Online || len(a.wireless.local.departed) != 0 {
			t.Fatalf("fresh evidence ignored: %+v %+v", tc, c)
		}
	}
}

func TestRouterDepartureBounds(t *testing.T) {
	var cache localWiFiCache
	now := time.Unix(1700000000, 0)
	station := "02:00:00:00:00:01 -50 dBm"
	run := func(name string, args ...string) ([]byte, error) {
		if len(args) == 0 {
			return []byte(localInfoSample), nil
		}
		if args[0] == "wlan0" {
			return []byte(station), nil
		}
		return nil, nil
	}
	cache.read(now, run)
	var batch strings.Builder
	for i := 0; i < 256; i++ {
		fmt.Fprintf(&batch, "02:00:00:00:01:%02X -50 dBm\n", i)
	}
	station = batch.String()
	cache.read(now.Add(time.Second), run)
	station = ""
	last := now.Add(2 * time.Second)
	cache.read(last, run)
	if _, found := cache.departed["02:00:00:00:00:01"]; found || len(cache.departed) != 256 {
		t.Fatal("oldest departure not evicted", len(cache.departed))
	}
	cache.read(last.Add(24*time.Hour), run)
	if len(cache.departed) != 0 {
		t.Fatal("expired departures retained")
	}
}
