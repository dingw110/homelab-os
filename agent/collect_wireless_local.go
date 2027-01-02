package main

import (
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/config"
)

const localAPNode = "local-ap"

var (
	iwEscape     = regexp.MustCompile(`\\x[[:xdigit:]]{2}`)
	localNoise   = regexp.MustCompile(`(?:/|noise:)\s*(-[0-9]+)\s*dBm`)
	localSNR     = regexp.MustCompile(`(?i)snr[: ]+([0-9]+)`)
	localRate    = regexp.MustCompile(`(?i)^(?:rx|tx)(?: bitrate)?:\s*([0-9.]+)\s*M(?:Bit/s|bps)`)
	localHeader  = regexp.MustCompile(`^(\S+)\s+ESSID:`)
	localChannel = regexp.MustCompile(`^channel (\d+) \((\d+) MHz\), width: (\d+) MHz`)
	localStation = regexp.MustCompile(`^(Station )?([[:xdigit:]]{2}(:[[:xdigit:]]{2}){5})(\s|$)`)
	localSignal  = regexp.MustCompile(`(-\d+)\s*(\[[^]]*\]\s*)?dBm`)
)

func parseLocalRadios(raw string, iw bool) []RadioTelemetry {
	var radios []RadioTelemetry
	var r RadioTelemetry
	var ap bool
	finish := func() {
		if !ap || r.Channel <= 0 || !config.ValidInterfaceName(r.Iface) {
			return
		}
		if ghz, err := strconv.ParseFloat(strings.TrimSuffix(r.FreqGHz, " GHz"), 64); err == nil && ghz >= 5.925 && ghz <= 7.125 {
			r.Band = "6 GHz"
		}
		radios = append(radios, r)
	}
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if iw && strings.HasPrefix(s, "Interface ") {
			finish()
			ap = false
			r = RadioTelemetry{Iface: strings.TrimPrefix(s, "Interface ")}
			continue
		}
		if !iw {
			if m := localHeader.FindStringSubmatch(s); m != nil {
				finish()
				ap = false
				r = RadioTelemetry{Iface: m[1]}
			}
			applyRadioInfoLine(&r, s)
			if strings.HasPrefix(s, "Mode: Master") {
				ap = true
			}
			continue
		}
		switch {
		case s == "type AP":
			ap = true
		case strings.HasPrefix(s, "ssid "):
			r.SSID = iwEscape.ReplaceAllStringFunc(strings.TrimPrefix(s, "ssid "), func(escape string) string {
				n, _ := strconv.ParseUint(escape[2:], 16, 8)
				return string([]byte{byte(n)})
			})
		case strings.HasPrefix(s, "txpower "):
			if power, err := strconv.ParseFloat(strings.Fields(s)[1], 64); err == nil {
				r.TxPowerDbm = int(power)
			}
		case strings.HasPrefix(s, "channel "):
			if m := localChannel.FindStringSubmatch(s); m != nil {
				r.Channel, _ = strconv.Atoi(m[1])
				freq, _ := strconv.Atoi(m[2])
				r.FreqGHz = strconv.FormatFloat(float64(freq)/1000, 'f', 3, 64) + " GHz"
				r.WidthMHz, _ = strconv.Atoi(m[3])
				r.Band = "5 GHz"
				if freq < 3000 {
					r.Band = "2.4 GHz"
				}
			}
		}
	}
	finish()
	return radios
}

func parseLocalStations(raw string, r RadioTelemetry) map[string]apClientInfo {
	clients := make(map[string]apClientInfo)
	// Client consumers have two RF buckets. Keep the exact frequency on the radio.
	band := ""
	switch r.Band {
	case "5 GHz", "6 GHz":
		band = "5g"
	case "2.4 GHz":
		band = "2.4g"
	}
	var mac string
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		header := localStation.FindStringSubmatch(s)
		if header != nil {
			mac = strings.ToUpper(header[2])
			clients[mac] = apClientInfo{Online: true, Ifname: r.Iface, SSID: r.SSID, Band: band, UplinkNode: localAPNode}
		}
		if mac == "" {
			continue
		}
		c := clients[mac]
		if strings.HasPrefix(s, "signal:") || header != nil {
			if m := localSignal.FindStringSubmatch(s); m != nil {
				c.SignalDbm, _ = strconv.Atoi(m[1])
			}
		}
		if m := localNoise.FindStringSubmatch(s); m != nil {
			c.NoiseDbm, _ = strconv.Atoi(m[1])
		}
		if m := localSNR.FindStringSubmatch(s); m != nil {
			c.SNR, _ = strconv.Atoi(m[1])
		}
		if c.SNR == 0 && c.NoiseDbm < c.SignalDbm && c.SignalDbm < 0 {
			c.SNR = c.SignalDbm - c.NoiseDbm
		}
		// The client model has one PHY rate. Use the faster reported direction.
		if m := localRate.FindStringSubmatch(s); m != nil {
			if rate, err := strconv.ParseFloat(m[1], 64); err == nil {
				c.LinkSpeedMbps = max(c.LinkSpeedMbps, int(rate))
			}
		}
		clients[mac] = c
	}
	return clients
}

type localCommand func(string, ...string) ([]byte, error)
type stationDeparture struct {
	at      time.Time
	station apClientInfo
	lease   leaseStamp
}

type localWiFiCache struct {
	departed        map[string]stationDeparture
	leases          map[string]leaseStamp
	radios          []RadioTelemetry
	discovered      time.Time
	iw              bool
	stateObservedAt map[string]time.Time
	clients         map[string]apClientInfo
}
type localPoll struct {
	radios    []RadioTelemetry
	clients   map[string]apClientInfo
	stationOK map[string]bool
	ok        bool
}

func discoverLocalRadios(run localCommand) ([]RadioTelemetry, bool, bool) {
	raw, err := run("iwinfo")
	radios := parseLocalRadios(string(raw), false)
	if err != nil || len(radios) == 0 {
		dev, iwErr := run("iw", "dev")
		if iwErr != nil {
			return nil, false, err == nil && errors.Is(iwErr, exec.ErrNotFound)
		}
		return parseLocalRadios(string(dev), true), true, true
	}
	var fallback map[string]RadioTelemetry
	for i := range radios {
		r := &radios[i]
		if r.SSID != "" && r.WidthMHz != 0 {
			continue
		}
		if fallback == nil {
			fallback = make(map[string]RadioTelemetry)
			if dev, err := run("iw", "dev"); err == nil {
				for _, ap := range parseLocalRadios(string(dev), true) {
					fallback[ap.Iface] = ap
				}
			}
		}
		if r.SSID == "" {
			r.SSID = fallback[r.Iface].SSID
		}
		if r.WidthMHz == 0 {
			r.WidthMHz = fallback[r.Iface].WidthMHz
		}
	}
	return radios, false, true
}

// A successful empty inventory means Wi-Fi is off. A failed discovery must
// neither clear the station cache immediately nor refresh its expiry.
func (cache *localWiFiCache) read(now time.Time, run localCommand) localPoll {
	p := localPoll{clients: make(map[string]apClientInfo), stationOK: make(map[string]bool)}
	discovered := true
	if cache.discovered.IsZero() || now.Sub(cache.discovered) >= time.Minute {
		cache.radios, cache.iw, discovered = discoverLocalRadios(run)
		if discovered {
			cache.discovered = now
		}
	}
	p.ok = discovered && len(cache.radios) == 0
	observedAt := make(map[string]time.Time)
	for _, r := range cache.radios {
		var out []byte
		var err error
		if cache.iw {
			out, err = run("iw", "dev", r.Iface, "station", "dump")
		} else {
			out, err = run("iwinfo", r.Iface, "assoclist")
		}
		p.stationOK[r.Iface] = err == nil
		if err != nil {
			continue
		}
		p.ok = true
		stations := parseLocalStations(string(out), r)
		r.ClientsCount = len(stations)
		p.radios = append(p.radios, r)
		for mac, c := range stations {
			delete(cache.departed, mac)
			p.clients[mac] = c
			observedAt[mac] = now
		}
	}
	for mac, c := range cache.clients {
		if _, seen := p.clients[mac]; seen {
			continue
		}
		last := cache.stateObservedAt[mac]
		healthy, exists := p.stationOK[c.Ifname]
		// Start grace once on confirmed departure. Failed polls retain the last state.
		if c.Online && (healthy || (!exists && discovered)) {
			c.Online = false
			last = now
			if cache.departed == nil {
				cache.departed = make(map[string]stationDeparture)
			}
			cache.departed[mac] = stationDeparture{now, c, cache.leases[mac]}
		}
		if now.Sub(last) <= apFresh {
			p.clients[mac] = c
			observedAt[mac] = last
		}
	}
	for mac, d := range cache.departed {
		if now.Sub(d.at) >= 24*time.Hour {
			delete(cache.departed, mac)
		}
	}
	for len(cache.departed) > 256 {
		var oldest string
		for mac, d := range cache.departed {
			if oldest == "" || d.at.Before(cache.departed[oldest].at) {
				oldest = mac
			}
		}
		delete(cache.departed, oldest)
	}
	cache.stateObservedAt, cache.clients = observedAt, p.clients
	return p
}
