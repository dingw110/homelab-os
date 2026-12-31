package main

import (
	"encoding/json"
	"homelab-agent/internal/config"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func writableProxySite() *config.SiteConfig {
	site := *activeSite()
	site.ProxyReadOnly = new(bool)
	return &site
}

func TestProxyReadOnly(t *testing.T) {
	if !config.Default().IsProxyReadOnly() {
		t.Fatal("default must be read-only")
	}
	// Stub both the delay client's default transport and the agent's control client.
	originalTransport := http.DefaultTransport
	defer func() { http.DefaultTransport = originalTransport }()
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		payload := `{}`
		if r.URL.Path == "/group/sample/delay" {
			payload = `{"sample":42}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	orig := readNikkiCustomRulesWithVersion
	defer func() { readNikkiCustomRulesWithVersion = orig }()
	readNikkiCustomRulesWithVersion = func() ([]string, string, error) { return []string{}, "", nil }
	for _, tc := range []struct {
		raw    string
		locked bool
	}{
		{`{}`, true}, {`{"proxyReadOnly":null}`, true}, {`{"proxyReadOnly":true}`, true}, {`{"proxyReadOnly":false}`, false},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			a := rhcNewAgent(t, "")
			a.life.site = config.Default()
			if err := json.Unmarshal([]byte(tc.raw), a.life.site); err != nil {
				t.Fatal(err)
			}
			if a.siteConfig().IsProxyReadOnly() != tc.locked {
				t.Fatal("unexpected proxy read-only setting")
			}
			mux := http.NewServeMux()
			a.registerRoutes(mux)
			request := func(method, path, body string) *httptest.ResponseRecorder {
				rec := httptest.NewRecorder()
				mux.ServeHTTP(rec, httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body)))
				return rec
			}
			for _, path := range []string{
				"mihomo/select", "mihomo/mode", "mihomo/connections/close", "mihomo/rules/update",
				"nikki/action", "nikki/rules", "nikki/dns-rewrites", "service",
				"autopilot/mode", "autopilot/probe", "autopilot/lane-lock",
				"proxy-speedtest", "proxy-speedtest/stream",
			} {
				method, body := "POST", "{"
				if path == "proxy-speedtest/stream" {
					method = "GET"
				}
				if path == "service" {
					body = `{"name":"nikki","action":"invalid"}`
				}
				rec := request(method, path, body)
				if tc.locked {
					if rec.Code != 403 || !json.Valid(rec.Body.Bytes()) || !strings.Contains(rec.Body.String(), "代理处于只读模式") {
						t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
					}
				} else if rec.Code == 403 || rec.Code == 404 || rec.Code == 405 {
					t.Errorf("%s: %d %s", path, rec.Code, rec.Body)
				}
			}
			snapshot := request("POST", "system/config-restore", `{"id":"20260101-000000-abcdef","resource":"nikki"}`)
			if tc.locked && snapshot.Code != http.StatusForbidden || !tc.locked && snapshot.Code != http.StatusPreconditionRequired {
				t.Errorf("Nikki snapshot restore: %d", snapshot.Code)
			}
			puts := 0
			a.life.httpClient = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodPut {
					puts++
				}
				return http.DefaultTransport.RoundTrip(r)
			})}
			restore, ok := (streamsRoutes{a}).switchSpeedtestGroup("group", "next", "prev")
			if tc.locked {
				if ok || restore != nil || puts != 0 {
					t.Fatal("group switch allowed")
				}
			} else {
				if !ok || restore == nil || puts != 1 {
					t.Fatal("group switch blocked")
				}
				restore()
			}
			for _, path := range []string{"health", "telemetry", "telemetry?compact=1", "telemetry?history=1", "autopilot/status", "nikki/rules", "mihomo/delay"} {
				method := "GET"
				if path == "mihomo/delay" {
					method = "POST"
				}
				rec := request(method, path, `{"group":"sample"}`)
				if path == "mihomo/delay" && tc.locked {
					if rec.Code != 403 {
						t.Fatalf("locked delay: %d", rec.Code)
					}
					continue
				}
				var response struct {
					Mode     string         `json:"mode"`
					Delays   map[string]int `json:"delays"`
					ReadOnly *bool          `json:"proxyReadOnly"`
				}
				if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &response) != nil {
					t.Errorf("%s: %d", path, rec.Code)
				}
				if path == "autopilot/status" && tc.locked && response.Mode != autopilotModePaused {
					t.Fatal("stopped autopilot must report paused")
				}
				if path == "mihomo/delay" && response.Delays["sample"] != 42 {
					t.Fatal("missing delay result")
				}
				if path == "health" || strings.HasPrefix(path, "telemetry") {
					if response.ReadOnly == nil || *response.ReadOnly != tc.locked {
						t.Errorf("%s: wrong proxyReadOnly", path)
					}
				}
			}
		})
	}
}
