package main

import (
	"homelab-agent/internal/config"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestOpenClashRulesReadOnly(t *testing.T) {
	a := rhcNewAgent(t, "http://example.com")
	a.life.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.Method != "GET" || r.URL.Path != "/rules" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		http.ServeFile(w, r, "testdata/openclash/mihomo-rules.json")
		return w.Result(), nil
	})
	a.life.site = config.Default()
	mux := http.NewServeMux()
	a.registerRoutes(mux)
	for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/mihomo/rules", nil))
		body := rec.Body.String()
		if method == "GET" {
			if rec.Code != 200 || strings.Count(body, "\"proxy\"") != 20 || strings.Contains(body, "hitCount") || !strings.Contains(body, "host-10.example.com") {
				t.Fatalf("unexpected rule response, status %d", rec.Code)
			}
		} else if rec.Code != 405 {
			t.Fatal(method, rec.Code)
		}
	}
}

func TestOpenClashStageOneDefaults(t *testing.T) {
	site := config.Default()
	if !site.IsProxyReadOnly() || site.WANReconnect != "off" || site.ProxyDelayTest != "off" || site.CronWrites || site.MCPEnabled || site.PublicIPLookup {
		t.Fatal("unexpected stage one capabilities")
	}
}

func TestOpenClashEnrichment(t *testing.T) {
	const mac = "02:00:00:00:00:01"
	ips := map[string]string{"2001:db8::1": mac, "2001:db8::2": mac}
	flows := []MihomoFlow{{SourceIP: "2001:db8:0::1"}}
	if attachFlowMACs(flows, ips)[0].SourceMAC != mac || flows[0].SourceMAC != "" {
		t.Fatal("flow identity or cache isolation failed")
	}
	counts := clientConnCounts(map[string]int{"2001:db8::1": 2, "2001:db8::2": 3, "192.0.2.1": 4}, func(ip string) string { return ips[ip] })
	if counts(&ClientTelemetry{IP: "2001:db8::1", MAC: mac}) != 5 || counts(&ClientTelemetry{IP: "192.0.2.1", MAC: mac}) != 9 {
		t.Fatal("connection counts duplicated or lost")
	}
	if proxyCoreName(true) != "OpenClash (mihomo)" {
		t.Fatal("cached online state ignored")
	}
}

func TestOpenClashRSSFallback(t *testing.T) {
	var names []string
	rss := readCoreRSS(func(name string) ([]byte, error) {
		names = append(names, name)
		if name == "mihomo" {
			return nil, os.ErrNotExist
		}
		return []byte("123"), nil
	}, func(path string) ([]byte, error) {
		if path != "/proc/123/status" {
			t.Fatal("unexpected RSS path")
		}
		return []byte("VmRSS: 2048 kB"), nil
	})
	if rss != 2 || strings.Join(names, ",") != "mihomo,clash" {
		t.Fatal("missing clash RSS fallback")
	}
}

func TestOpenClashRulesUpstreamError(t *testing.T) {
	a := rhcNewAgent(t, "http://example.com")
	a.life.httpClient.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		w.WriteHeader(503)
		return w.Result(), nil
	})
	mux := http.NewServeMux()
	a.registerRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/mihomo/rules", nil))
	if w.Code != 502 || !strings.Contains(w.Body.String(), "upstream_error") {
		t.Fatal("missing structured upstream failure")
	}
}
