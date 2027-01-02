package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func TestLocalClientBands(t *testing.T) {
	a := &Agent{life: agentLifecycle{site: config.Default()}}
	var clients []ClientTelemetry
	for i, tc := range []struct{ channel, label, band string }{
		{"1 (2412 MHz)", "2.4 GHz", "2.4g"}, {"36 (5180 MHz)", "5 GHz", "5g"}, {"5 (5975 MHz)", "6 GHz", "5g"},
	} {
		radios := parseLocalRadios("Interface phy1-ap0\ntype AP\nchannel "+tc.channel+", width: 20 MHz", true)
		if len(radios) != 1 || radios[0].Band != tc.label {
			t.Fatal(radios)
		}
		mac := fmt.Sprintf("02:00:00:00:00:%02d", i+1)
		ip := fmt.Sprintf("192.0.2.%d", i+10)
		stations := parseLocalStations("Station "+mac+"\nsignal: -55 dBm", radios[0])
		list, _, _, _ := buildClientsAndIPv4Maps(a, map[string]*ClientTelemetry{mac: {MAC: mac, IP: ip}}, map[string]string{ip: mac}, stations, nil)
		if len(list) != 1 || list[0].Band != tc.band {
			t.Fatal(list)
		}
		clients = append(clients, list[0])
	}
	raw, err := json.Marshal(clients)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("localClients=%s", raw)
}

func TestSiteExampleCapabilities(t *testing.T) {
	for file, wan := range map[string]string{"site.example.json": "wan", "site.example.5g.json": "USB"} {
		s, err := config.LoadFromFile(file)
		if err != nil {
			t.Fatal(err)
		}
		wan6 := "wan6"
		if wan == "USB" {
			wan6 = "USBv6"
		}
		if s.WANName() != wan || s.WAN6Priority(wan, wan6) == 0 || s.WANReconnect != "off" || s.ProxyDelayTest != "off" || s.CronWrites || s.MCPEnabled || s.PublicIPLookup || !s.IsProxyReadOnly() {
			t.Fatal(file)
		}
	}
}

func TestCronAndMCPDisabled(t *testing.T) {
	a := rhcNewAgent(t, "")
	mux := http.NewServeMux()
	a.registerRoutes(mux)
	for _, action := range []string{"create", "update", "toggle", "delete"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/system/crontab", strings.NewReader(`{"action":"`+action+`"}`)))
		if rec.Code != 403 {
			t.Errorf("%s: %d", action, rec.Code)
		}
	}
	for _, method := range []string{"GET", "POST"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/mcp", nil))
		if rec.Code != 404 {
			t.Fatal(rec.Code)
		}
	}
}

func TestPublicIPLookupOptIn(t *testing.T) {
	a := rhcNewAgent(t, "")
	const ip = "198.51.100.20"
	a.rates.wanISPCache = wanISPCache{IP: ip, ISP: "Example", UpdatedAt: time.Now().Unix()}
	if isp, _, _ := a.resolveWanISP(ip); isp != "" {
		t.Fatal("resolver reached while disabled")
	}
	a.life.site.PublicIPLookup = true
	if isp, _, _ := a.resolveWanISP(ip); isp != "Example" {
		t.Fatal("resolver not enabled")
	}
}

func TestReadOnlyLeafDelay(t *testing.T) {
	a := rhcNewAgent(t, "http://controller.invalid")
	a.life.site = config.Default()
	var calls []string
	a.life.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls = append(calls, r.URL.Path)
		body := ""
		switch r.URL.Path {
		case "/proxies/sample/delay":
			body = `{"delay":42}`
		case "/proxies/sample":
			body = `{"name":"sample","type":"Vmess"}`
		case "/proxies/auto":
			body = `{"name":"auto","type":"URLTest"}`
		case "/proxies/backup":
			body = `{"name":"backup","type":"Fallback","all":["sample"]}`
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	check := func(body string, want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		(proxyRoutes{a}).handleMihomoDelay(rec, httptest.NewRequest("POST", "/api/v1/mihomo/delay", strings.NewReader(body)))
		if rec.Code != want || want == 200 && !strings.Contains(rec.Body.String(), `"sample":42`) {
			t.Fatalf("%s: %d %s", body, rec.Code, rec.Body)
		}
	}
	check(`{"proxy":"sample"}`, 403)
	if len(calls) != 0 {
		t.Fatal(calls)
	}
	a.life.site.ProxyDelayTest = "leaf"
	if _, state := (gatewayBridge{a}).probeHealthTarget(t.Context(), "github.com"); state != pingUnavailable {
		t.Fatal("overview probed a group")
	}
	for _, body := range []string{`{}`, `{"group":"auto"}`, `{"group":"backup"}`, `{"group":"auto","proxy":"sample"}`, `{"proxy":"../group/auto"}`, `{"proxy":"auto"}`, `{"proxy":"backup"}`} {
		check(body, 403)
	}
	check(`{"proxy":"sample"}`, 200)
	if strings.Join(calls, ",") != "/proxies/auto,/proxies/backup,/proxies/sample,/proxies/sample/delay" {
		t.Fatal(calls)
	}
}

func TestMihomoSecretUsage(t *testing.T) {
	if arg := os.Getenv("TEST_USAGE_ARG"); arg != "" {
		os.Args = []string{"agent", arg}
		flag.CommandLine = flag.NewFlagSet("agent", flag.ExitOnError)
		main()
		return
	}
	for _, arg := range []string{"-help", "-unknown-test-flag"} {
		cmd := exec.Command(os.Args[0], "-test.run=^TestMihomoSecretUsage$")
		cmd.Env = append(os.Environ(), "TEST_USAGE_ARG="+arg, "MIHOMO_SECRET=fixture-only-marker")
		out, _ := cmd.CombinedOutput()
		if !strings.Contains(string(out), "mihomo-secret") || strings.Contains(string(out), "fixture-only-marker") {
			t.Fatal("missing usage or sensitive output")
		}
	}
}
