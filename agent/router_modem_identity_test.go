package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
)

const syntheticIMEI = "000000000001234"

func TestModemIdentityParsing(t *testing.T) {
	var m modemStatus
	if !m.decodeBase(routerSample(t, "qmodem-base_info.json")) || !m.decodeSIM(routerSample(t, "qmodem-sim_info.json")) {
		t.Fatal("fixture rejected")
	}
	if m.Manufacturer != "Quectel" || m.Name != "RM551E-GL" || m.Revision != "RM551EGL00AAR01A01M8G" || m.IMEITail != "1234" || m.Temperature == nil || *m.Temperature != 43.5 {
		t.Fatalf("identity: %+v", m)
	}
	var flat modemStatus
	if !flat.decodeBase([]byte(`{"manufacturer":"TD Tech","name":"MT5700M-CN","revision":"-","temperature":"41\u00b0C"}`)) ||
		flat.Manufacturer != "TD Tech" || flat.Name != "MT5700M-CN" || flat.Revision != "" || flat.Temperature == nil || *flat.Temperature != 41 {
		t.Fatalf("flat reply: %+v", flat)
	}
	// An identifier in the wrong field, a serial number or markup must not reach the status.
	var odd modemStatus
	odd.decodeBase([]byte(`{"name":"` + syntheticIMEI + `","revision":"<b>x</b>","manufacturer":{"a":1},"serial":"SN-TEST"}`))
	for _, imei := range []string{"", "1234", syntheticIMEI + "9", "00000000000123X"} {
		odd.decodeSIM([]byte(`{"modem_info":[{"key":"IMEI","value":"` + imei + `"}]}`))
	}
	if b, _ := json.Marshal(odd); odd.Name+odd.Revision+odd.Manufacturer+odd.IMEITail != "" || strings.Contains(string(b), "SN-TEST") {
		t.Fatalf("unsafe identity accepted: %s", b)
	}
	for _, bad := range []string{"", "null", "[]", `{"modem_info":1}`} {
		if odd.decodeBase([]byte(bad)) || odd.decodeSIM([]byte(bad)) {
			t.Fatalf("accepted %q", bad)
		}
	}
}

// imeiAgent serves the full handler chain with a fake ubus that logs every method it is asked for.
func imeiAgent(t *testing.T, password string) (a *Agent, h http.Handler, calls func() []string) {
	t.Helper()
	installTestSite(t)
	bin := t.TempDir()
	samples, err := filepath.Abs("testdata/router")
	if err != nil {
		t.Fatal(err)
	}
	calledFile := filepath.Join(bin, "calls")
	script := "#!/bin/sh\necho \"$1 $2 $3\" >> '" + calledFile + "'\nexec cat '" + samples + "/qmodem-'\"$3\"'.json'\n"
	if err := os.WriteFile(filepath.Join(bin, "ubus"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	a = rhcNewAgent(t, "")
	a.life.site.Modem = &config.ModemConfig{Backend: "qmodem", Section: "2_1"}
	if password != "" {
		cfg, err := auth.BuildConfig(password, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(cfg)
		if err := os.WriteFile(filepath.Join(a.life.cfg.DataDir, "auth.json"), raw, 0o600); err != nil {
			t.Fatal(err)
		}
		a.sub.auth = newAuthManager(a.life.cfg.DataDir)
	}
	return a, a.routes(), func() []string {
		b, _ := os.ReadFile(calledFile)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

func consoleRequest(h http.Handler, method, path string, setup func(*http.Request)) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "http://console.example"+path, nil)
	req.RemoteAddr = "192.0.2.50:43210"
	req.Header.Set("Origin", "http://console.example")
	if setup != nil {
		setup(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestModemIMEIEndpoint(t *testing.T) {
	const path = "/api/v1/router/imei"
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(previous) })

	a, h, calls := imeiAgent(t, "Synthetic!2026")
	cfg := a.sub.auth.currentConfig(time.Now())
	session, err := a.sub.auth.mgr().SignSessionToken(cfg, time.Now(), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	signedIn := func(r *http.Request) { r.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: session}) }
	_, secret, err := a.sub.auth.mgr().CreateToken(cfg, "reader", []string{auth.ScopeRead}, nil, 1, time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if rec := consoleRequest(h, http.MethodGet, path, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if rec := consoleRequest(h, http.MethodGet, path, func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+secret) }); rec.Code != http.StatusForbidden {
		t.Fatalf("API token: %d", rec.Code)
	}
	for _, method := range []string{"HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"} {
		for _, p := range []string{path, "/api/v1/router/status"} {
			if rec := consoleRequest(h, method, p, signedIn); rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s: %d", method, p, rec.Code)
			}
		}
	}
	if got := calls(); len(got) != 1 || got[0] != "" {
		t.Fatalf("rejected requests reached the modem: %v", got)
	}
	// Every reveal reads the modem again, and nothing may keep the reply.
	for n := 1; n <= 2; n++ {
		rec := consoleRequest(h, http.MethodGet, path, signedIn)
		if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" || strings.TrimSpace(rec.Body.String()) != `{"imei":"`+syntheticIMEI+`"}` {
			t.Fatalf("reveal: %d %v %s", rec.Code, rec.Header(), rec.Body)
		}
		if got := calls(); len(got) != n || got[n-1] != "call qmodem sim_info" {
			t.Fatalf("modem calls: %v", got)
		}
	}
	for _, p := range []string{"/api/v1/router/status", "/api/v1/telemetry"} {
		rec := consoleRequest(h, http.MethodGet, p, signedIn)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), syntheticIMEI) {
			t.Fatalf("%s: status %d or full IMEI in the payload", p, rec.Code)
		}
		if p != "/api/v1/router/status" {
			continue
		}
		for _, field := range []string{`"manufacturer":"Quectel"`, `"name":"RM551E-GL"`, `"revision":"RM551EGL00AAR01A01M8G"`, `"imeiTail":"1234"`} {
			if !strings.Contains(rec.Body.String(), field) {
				t.Fatalf("status lacks %s", field)
			}
		}
	}
	allowed := []string{"cell_info", "base_info", "sim_info", "get_lockband", "get_network_prefer", "get_stats", "dial_status"}
	for _, call := range calls() {
		if method, ok := strings.CutPrefix(call, "call qmodem "); !ok || !slices.Contains(allowed, method) {
			t.Errorf("ubus call outside the read-only list: %q", call)
		}
	}
	if strings.Contains(logs.String(), syntheticIMEI) {
		t.Fatal("IMEI in the log")
	}
	err = filepath.WalkDir(a.life.cfg.DataDir, func(file string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(file)
		if bytes.Contains(b, []byte(syntheticIMEI)) {
			t.Errorf("IMEI stored in %s", filepath.Base(file))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	a.life.site.Modem = nil
	if rec := consoleRequest(h, http.MethodGet, path, signedIn); rec.Code != http.StatusNotFound {
		t.Fatalf("no modem: %d", rec.Code)
	}
}

func TestModemIMEINeedsPassword(t *testing.T) {
	_, h, calls := imeiAgent(t, "")
	rec := consoleRequest(h, http.MethodGet, "/api/v1/router/imei", nil)
	if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), syntheticIMEI) || calls()[0] != "" {
		t.Fatalf("open console revealed the IMEI: %d", rec.Code)
	}
}

// The router surface is two GET endpoints. Extending it must be a deliberate change here.
func TestRouterRoutesStayReadOnly(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	route := regexp.MustCompile(`HandleFunc\("([A-Z]+ )?(/api/v1/(?:router|modem|qmodem)[^"]*)"`)
	var found []string
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range route.FindAllStringSubmatch(string(b), -1) {
			found = append(found, match[2])
		}
	}
	slices.Sort(found)
	if want := []string{"/api/v1/router/imei", "/api/v1/router/status"}; !slices.Equal(found, want) {
		t.Fatalf("router routes %v, want %v", found, want)
	}
}
