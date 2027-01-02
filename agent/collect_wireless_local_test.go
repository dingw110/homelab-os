package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func TestLocalWiFiParsers(t *testing.T) {
	for _, tc := range []struct {
		iw               bool
		radios, stations string
	}{
		{false, `wlan0    ESSID: "Sample"
          Mode: Master  Channel: 36 (5.180 GHz)
          Tx-Power: 18 dBm  Noise: -94 dBm`,
			`02:00:00:00:00:01  -53 dBm / -94 dBm (SNR 41)  10 ms ago`},
		{true, `phy#0
 Interface wlan0
  ssid Sample
  type AP
  channel 36 (5180 MHz), width: 80 MHz, center1: 5210 MHz
 Interface wlan1
  type managed
  channel 1 (2412 MHz), width: 20 MHz`,
			`Station 02:00:00:00:00:01 (on wlan0)
 signal: -53 [-55, -56] dBm
 signal avg: -62 dBm`},
	} {
		radios := parseLocalRadios(tc.radios, tc.iw)
		if len(radios) != 1 || radios[0].Band != "5 GHz" || radios[0].Channel != 36 || radios[0].Iface != "wlan0" {
			t.Fatal(radios)
		}
		clients := parseLocalStations(tc.stations, radios[0])
		c := clients["02:00:00:00:00:01"]
		if len(clients) != 1 || c.Band != "5g" || c.SignalDbm != -53 || c.SSID != "Sample" || !c.Online {
			t.Fatal(clients)
		}
	}
}

func TestLocalWiFiHTModes(t *testing.T) {
	for mode, want := range map[string]int{
		"HT20": 20, "HT40": 40, "HT40+": 40, "VHT80": 80, "VHT160": 160,
		"VHT80+80": 160, "HE80": 80, "EHT160": 160, "EHT320": 320, "unknown": 0,
	} {
		raw := "wlan0    ESSID: unknown\nMode: Master  Channel: 36 (5.180 GHz)  HT Mode: " + mode
		got := parseLocalRadios(raw, false)
		if len(got) != 1 || got[0].SSID != "" || got[0].WidthMHz != want {
			t.Errorf("%s: got %+v, want empty SSID and %d MHz", mode, got, want)
		}
	}
}

const localInfoSample = `wlan0    ESSID: unknown
 Mode: Master  Channel: 36 (5.180 GHz)
wlan1    ESSID: example-ssid-two
 Mode: Master  Channel: 1 (2.412 GHz)  HT Mode: HT20`

func TestLocalWiFiFallback(t *testing.T) {
	calls := 0
	poll := new(localWiFiCache).read(time.Now(), func(name string, args ...string) ([]byte, error) {
		switch strings.TrimSpace(name + " " + strings.Join(args, " ")) {
		case "iwinfo":
			return []byte(localInfoSample), nil
		case "iw dev":
			calls++
			return []byte(`Interface wlan1
 type AP
 ssid example-other
 channel 1 (2412 MHz), width: 40 MHz
Interface wlan0
 type AP
 ssid example-ssid
 channel 36 (5180 MHz), width: 80 MHz, center1: 5210 MHz`), nil
		case "iwinfo wlan0 assoclist":
			return []byte("02:00:00:00:00:01  -53 dBm"), nil
		case "iwinfo wlan1 assoclist":
			return nil, nil
		}
		t.Fatalf("unexpected command %s %v", name, args)
		return nil, nil
	})
	radios, clients := poll.radios, poll.clients
	if calls != 1 || len(radios) != 2 || radios[0].SSID != "example-ssid" || radios[0].WidthMHz != 80 ||
		radios[1].SSID != "example-ssid-two" || radios[1].WidthMHz != 20 ||
		clients["02:00:00:00:00:01"].SSID != "example-ssid" {
		t.Fatal(calls, radios, clients)
	}
}

func TestLocalWiFiAssocFailure(t *testing.T) {
	for _, failed := range []string{"wlan0", "wlan1", "all"} {
		poll := new(localWiFiCache).read(time.Now(), func(name string, args ...string) ([]byte, error) {
			if name == "iw" {
				return nil, errors.New("iw unavailable")
			}
			if len(args) == 0 {
				return []byte(localInfoSample), nil
			}
			if failed == "all" || args[0] == failed {
				return nil, errors.New("assoclist failed")
			}
			return []byte("02:00:00:00:00:01  -53 dBm"), nil
		})
		radios, clients := poll.radios, poll.clients
		if len(poll.stationOK) != 2 || poll.stationOK[failed] {
			t.Fatal(poll)
		}
		if failed == "all" {
			if poll.ok || len(radios) != 0 || len(clients) != 0 {
				t.Fatal(radios, clients)
			}
			continue
		}
		if len(radios) != 1 || radios[0].Iface == failed || radios[0].ClientsCount != 1 || len(clients) != 1 ||
			clients["02:00:00:00:00:01"].Ifname != radios[0].Iface {
			t.Fatal(failed, radios, clients)
		}
		if failed == "wlan1" && (radios[0].SSID != "" || radios[0].WidthMHz != 0) {
			t.Fatal(radios)
		}
	}
}

func TestLocalWiFiDiscoveryFallback(t *testing.T) {
	for _, failure := range []error{nil, errors.New("iwinfo failed")} {
		p := new(localWiFiCache).read(time.Now(), func(name string, args ...string) ([]byte, error) {
			if name == "iwinfo" {
				return nil, failure
			}
			if name != "iw" {
				t.Fatal(name)
			}
			if len(args) == 1 {
				return []byte("Interface wlan0\ntype AP\nchannel 36 (5180 MHz), width: 80 MHz"), nil
			}
			if strings.Join(args, " ") != "dev wlan0 station dump" {
				t.Fatal(args)
			}
			return []byte("Station 02:00:00:00:00:01"), nil
		})
		if !p.ok || len(p.clients) != 1 || len(p.radios) != 1 {
			t.Fatal(p)
		}
	}
}

func TestLocalWiFiCacheAndGrace(t *testing.T) {
	var cache localWiFiCache
	discovers, details, stations := 0, 0, 0
	fail := false
	run := func(name string, args ...string) ([]byte, error) {
		if name == "iw" {
			details++
			return nil, nil
		}
		if len(args) == 0 {
			discovers++
			return []byte(localInfoSample), nil
		}
		stations++
		if args[0] == "wlan0" {
			if fail {
				return nil, errors.New("station query failed")
			}
			return []byte("02:00:00:00:00:01 -50 dBm"), nil
		}
		return nil, nil
	}
	now := time.Now()
	p := cache.read(now, run)
	if len(p.clients) != 1 || len(p.radios) != 2 || p.radios[0].ClientsCount != 1 {
		t.Fatal(p)
	}
	fail = true
	for i := 1; i < 6; i++ {
		p = cache.read(now.Add(time.Duration(i)*10*time.Second), run)
		if !p.ok || len(p.clients) != 1 || p.stationOK["wlan0"] || !p.stationOK["wlan1"] {
			t.Fatal(p)
		}
	}
	if discovers != 1 || details != 1 || stations != 12 {
		t.Fatal(discovers, details, stations)
	}
	p = cache.read(now.Add(apFresh+time.Second), run)
	if len(p.clients) != 0 || discovers != 2 || details != 2 {
		t.Fatal(p, discovers, details)
	}
}

func TestLocalWiFiOff(t *testing.T) {
	var cache localWiFiCache
	now := time.Now()
	for i := 0; i < 4; i++ {
		p := cache.read(now.Add(time.Duration(i)*time.Second), func(string, ...string) ([]byte, error) { return nil, nil })
		if !p.ok || len(p.clients)+len(p.radios) != 0 {
			t.Fatal(p)
		}
	}
	if cache.read(now.Add(time.Minute), func(string, ...string) ([]byte, error) { return nil, errors.New("failed") }).ok {
		t.Fatal("failure reported as off")
	}
}

func TestLocalStationMetrics(t *testing.T) {
	for _, raw := range []string{
		"02:00:00:00:00:01 -53 dBm / -94 dBm (SNR 41)\nRX: 433.3 MBit/s\nTX: 866.7 MBit/s",
		"Station 02:00:00:00:00:01\nsignal: -53 dBm\nnoise: -94 dBm\ntx bitrate: 866.7 MBit/s\nrx bitrate: 433.3 MBit/s",
	} {
		c := parseLocalStations(raw, RadioTelemetry{})["02:00:00:00:00:01"]
		if c.SNR != 41 || c.NoiseDbm != -94 || c.LinkSpeedMbps != 866 || c.UplinkNode != localAPNode {
			t.Fatal(c)
		}
	}
}

func TestRadioQuotedSSID(t *testing.T) {
	for raw, want := range map[string]string{`unknown`: "", `"unknown"`: "unknown", `"sample"test"`: `sample"test`} {
		var r RadioTelemetry
		applyRadioInfoLine(&r, "wlan0 ESSID: "+raw)
		if r.SSID != want {
			t.Fatal(raw, r.SSID)
		}
	}
}

func TestLocalWiFiSharedRefresh(t *testing.T) {
	dir := t.TempDir()
	installWirelessTestEnv(t, config.Default(), dir)
	t.Setenv("PATH", dir)
	log := filepath.Join(dir, "calls")
	t.Setenv("TEST_LOG", log)
	script := `#!/bin/sh
echo "$*" >> "$TEST_LOG"
case "$*" in
 "") echo 'wlan0 ESSID: "sample"'
     echo 'Mode: Master Channel: 36 (5.180 GHz) HT Mode: HT20' ;;
 "wlan0 assoclist") echo "02:00:00:00:00:01 -50 dBm" ;;
 *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "iwinfo"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	a := &Agent{life: agentLifecycle{ctx: context.Background()}}
	a.refreshAPClients()
	radios, _ := a.refreshRadios(false)
	if len(radios) != 1 || radios[0].ClientsCount != 1 || len(a.wireless.apClients) != 1 {
		t.Fatal(radios, a.wireless.apClients)
	}
	a.refreshAPClients()
	if b, err := os.ReadFile(log); err != nil || string(b) != "\nwlan0 assoclist\nwlan0 assoclist\n" {
		t.Fatalf("unexpected commands %q: %v", b, err)
	}
}
