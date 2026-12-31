package main

import (
	"errors"
	"strings"
	"testing"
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
		if len(clients) != 1 || c.SignalDbm != -53 || c.SSID != "Sample" || !c.Online {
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
	radios, clients := readLocalWiFi(false, func(name string, args ...string) ([]byte, error) {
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
	if calls != 1 || len(radios) != 2 || radios[0].SSID != "example-ssid" || radios[0].WidthMHz != 80 ||
		radios[1].SSID != "example-ssid-two" || radios[1].WidthMHz != 20 ||
		clients["02:00:00:00:00:01"].SSID != "example-ssid" {
		t.Fatal(calls, radios, clients)
	}
}

func TestLocalWiFiAssocFailure(t *testing.T) {
	for _, failed := range []string{"wlan0", "wlan1", "all"} {
		radios, clients := readLocalWiFi(false, func(name string, args ...string) ([]byte, error) {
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
		if failed == "all" {
			if radios != nil || clients != nil {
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
