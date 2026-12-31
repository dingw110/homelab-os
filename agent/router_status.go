package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/gateway"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/sysx"
)

type routerStatusCache struct {
	mu     sync.Mutex
	flight *routerFlight
	at     time.Time
	data   routerSnapshot
}

type routerSnapshot struct {
	Modem *modemStatus `json:"modem,omitempty"`
	Wifi  []wifiStatus `json:"wifi"`
	DHCP  dhcpStatus   `json:"dhcp"`
}

type wifiStatus struct {
	Radio   string `json:"radio"`
	Iface   string `json:"iface"`
	Enabled bool   `json:"enabled"`
}

type leaseStatus struct {
	MAC  string `json:"mac"`
	IP   string `json:"ip"`
	Name string `json:"name"`
}

type dhcpStatus struct {
	Enabled   *bool         `json:"enabled"`
	Start     string        `json:"start"`
	Limit     string        `json:"limit"`
	LeaseTime string        `json:"leaseTime"`
	Static    []leaseStatus `json:"static"`
	Active    []leaseStatus `json:"active"`
}

func (a *Agent) handleRouterStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	data, err := a.routerStatus.get(r.Context(), a.agentBaseContext(), a.collectStatus)
	if err != nil {
		writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "router status unavailable")
		return
	}
	writeJSON(w, data)
}

type routerFlight struct {
	done chan struct{}
	data routerSnapshot
	err  error
}

func (c *routerStatusCache) get(viewer, lifetime context.Context, collect func(context.Context) routerSnapshot) (routerSnapshot, error) {
	c.mu.Lock()
	if time.Since(c.at) < 10*time.Second {
		data := c.data
		c.mu.Unlock()
		return data, nil
	}
	if err := viewer.Err(); err != nil {
		c.mu.Unlock()
		return routerSnapshot{}, err
	}
	f := c.flight
	if f == nil {
		f = &routerFlight{done: make(chan struct{})}
		c.flight = f
		go c.refresh(f, lifetime, collect)
	}
	c.mu.Unlock()
	select {
	case <-viewer.Done():
		return routerSnapshot{}, viewer.Err()
	case <-f.done:
		return f.data, f.err
	}
}

// The agent owns the refresh. Each viewer can stop waiting independently.
func (c *routerStatusCache) refresh(f *routerFlight, lifetime context.Context, collect func(context.Context) routerSnapshot) {
	defer recoverTask("router_status")
	defer func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if f.err == nil {
			c.data, c.at = f.data, time.Now()
		}
		c.flight = nil
		close(f.done)
	}()
	f.err = errors.New("router collection interrupted")
	ctx, cancel := context.WithTimeout(lifetime, 12*time.Second)
	defer cancel()
	f.data = collect(ctx)
	f.err = ctx.Err()
}

func (a *Agent) collectStatus(ctx context.Context) routerSnapshot {
	// A hung modem may not use up the time of the Wi-Fi and DHCP reads.
	modemCtx, stop := context.WithTimeout(ctx, 7*time.Second)
	defer stop()
	local, modem := commandWithin(ctx, 2*time.Second), commandWithin(modemCtx, 2*time.Second)
	run := func(name string, args ...string) ([]byte, error) {
		if name == "ubus" {
			return modem(name, args...)
		}
		return local(name, args...)
	}
	leases, _ := os.ReadFile("/tmp/dhcp.leases")
	return collectRouter(a.siteConfig().Modem, run, leases, time.Now())
}

// commandWithin runs local commands, each with its own time limit.
func commandWithin(ctx context.Context, limit time.Duration) localCommand {
	return func(name string, args ...string) ([]byte, error) {
		child, stop := context.WithTimeout(ctx, limit)
		defer stop()
		return sysx.Command(child, name, args...).Output()
	}
}

func collectRouter(cfg *config.ModemConfig, run localCommand, leases []byte, now time.Time) routerSnapshot {
	var s routerSnapshot
	if cfg != nil {
		s.Modem = readModem(cfg.Section, run)
	}
	s.DHCP = readDHCP(run)
	s.DHCP.Active = parseLeases(leases, now)
	s.Wifi = readWifiStatus(run)
	return s
}

func readDHCP(run localCommand) dhcpStatus {
	var d dhcpStatus
	b, err := run("uci", "show", "dhcp")
	if err != nil {
		return d
	}
	secs, ok := inventoryConfig(b, "dhcp")
	if !ok {
		return d
	}
	d.Static = []leaseStatus{}
	for _, sec := range secs {
		o := sec.options
		switch sec.kind {
		case "dhcp":
			if o["interface"] == "lan" || sec.id == "lan" {
				enabled := gateway.DHCPv4Enabled(o)
				d.Enabled = &enabled
				d.Start = o["start"]
				d.Limit = o["limit"]
				d.LeaseTime = o["leasetime"]
			}
		case "host":
			for _, mac := range strings.Fields(o["mac"]) {
				if validStation(mac) {
					d.Static = append(d.Static, leaseStatus{strings.ToUpper(mac), o["ip"], o["name"]})
				}
			}
		}
	}
	return d
}

func readWifiStatus(run localCommand) []wifiStatus {
	b, e := run("uci", "show", "wireless")
	if e != nil {
		return nil
	}
	secs, ok := inventoryConfig(b, "wireless")
	if !ok {
		return nil
	}
	devices := map[string]map[string]string{}
	for _, sec := range secs {
		if sec.kind == "wifi-device" {
			devices[sec.id] = sec.options
		}
	}
	raw, e := run("iw", "dev")
	radios := parseLocalRadios(string(raw), true)
	if e != nil || len(radios) == 0 {
		raw, _ = run("iwinfo")
		radios = parseLocalRadios(string(raw), false)
	}
	var rows []wifiStatus
	for _, sec := range secs {
		o := sec.options
		if sec.kind != "wifi-iface" || o["mode"] != "ap" {
			continue
		}
		id := o["device"]
		d := devices[id]
		band := map[string]string{"2g": "2.4 GHz", "5g": "5 GHz", "6g": "6 GHz"}[d["band"]]
		row := wifiStatus{
			Radio: id, Iface: sec.id,
			Enabled: d != nil && d["disabled"] != "1" && o["disabled"] != "1",
		}
		if r := matchRadio(radios, band, o["ssid"], o["ifname"]); row.Enabled && r != nil {
			row.Iface = r.Iface
		}
		rows = append(rows, row)
	}
	return rows
}

func matchRadio(radios []RadioTelemetry, band, ssid, ifname string) *RadioTelemetry {
	var match *RadioTelemetry
	for i, r := range radios {
		if r.Band != band || ifname != "" && ifname != r.Iface {
			continue
		}
		if r.SSID != "" && r.SSID != "unknown" && r.SSID != ssid {
			continue
		}
		if match != nil {
			return nil
		}
		match = &radios[i]
	}
	return match
}
