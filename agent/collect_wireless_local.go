package main

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

var (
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
			r.SSID = strings.TrimPrefix(s, "ssid ")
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
	var mac string
	for _, line := range strings.Split(raw, "\n") {
		s := strings.TrimSpace(line)
		if m := localStation.FindStringSubmatch(s); m != nil {
			mac = strings.ToUpper(m[2])
			clients[mac] = apClientInfo{Online: true, Ifname: r.Iface, SSID: r.SSID, Band: r.Band, UplinkNode: config.RouterNode}
		} else if mac == "" || !strings.HasPrefix(s, "signal:") {
			continue
		}
		if m := localSignal.FindStringSubmatch(s); m != nil {
			c := clients[mac]
			c.SignalDbm, _ = strconv.Atoi(m[1])
			clients[mac] = c
		}
	}
	return clients
}

func collectLocalWiFi(parent context.Context) ([]RadioTelemetry, map[string]apClientInfo) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	_, err := exec.LookPath("iwinfo")
	return readLocalWiFi(err != nil, func(name string, args ...string) ([]byte, error) {
		return sysx.Command(ctx, name, args...).Output()
	})
}

func readLocalWiFi(iw bool, run func(string, ...string) ([]byte, error)) ([]RadioTelemetry, map[string]apClientInfo) {
	var raw []byte
	var err error
	if iw {
		raw, err = run("iw", "dev")
	} else {
		raw, err = run("iwinfo")
	}
	if err != nil {
		return nil, nil
	}
	radios := parseLocalRadios(string(raw), iw)
	var fallback map[string]RadioTelemetry
	clients := make(map[string]apClientInfo)
	healthy := radios[:0]
	for _, r := range radios {
		if !iw && (r.SSID == "" || r.WidthMHz == 0) {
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
		var out []byte
		if iw {
			out, err = run("iw", "dev", r.Iface, "station", "dump")
		} else {
			out, err = run("iwinfo", r.Iface, "assoclist")
		}
		if err != nil {
			continue
		}
		stations := parseLocalStations(string(out), r)
		r.ClientsCount = len(stations)
		healthy = append(healthy, r)
		for mac, c := range stations {
			clients[mac] = c
		}
	}
	if len(healthy) == 0 {
		return nil, nil
	}
	return healthy, clients
}
