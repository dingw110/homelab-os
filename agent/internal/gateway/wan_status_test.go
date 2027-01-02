package gateway

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func TestWANStatusAndAssignment(t *testing.T) {
	for _, tc := range []struct{ proto, device, l3 string }{
		{"dhcp", "eth1", "eth1"},
		{"static", "eth2.10", "eth2.10"},
		{"pppoe", "eth3", "pppoe-wan"},
	} {
		t.Run(tc.proto, func(t *testing.T) {
			raw := fmt.Sprintf(`{"interface":"wan","up":true,"proto":%q,"device":%q,"l3_device":%q,"ipv4-address":[{"address":"192.0.2.5"}]}`, tc.proto, tc.device, tc.l3)
			wan := ParseUplink([]byte(`{"interface":[`+raw+`]}`), nil)
			if wan.Port() != tc.device || wan.L3Device != tc.l3 || wan.IPv4() != "192.0.2.5" || wan.Proto != tc.proto {
				t.Fatal(wan)
			}
			dump := fmt.Sprintf(`{"interface":[
    {"interface":"wan6","up":true,"l3_device":%q,"ipv6-prefix":[{"address":"2001:db8:2::","mask":56}]},
    {"interface":"wan_6","up":true,"l3_device":"other","ipv6-prefix":[{"address":"2001:db8:1::","mask":56}]},
    {"interface":"lan","up":true,"l3_device":"br-lan","ipv4-address":[{"address":"192.0.2.1"}]},%s]}`, tc.l3, raw)
			got := ParseWANAssignment([]byte(dump), "boot/2", nil)
			if got.IP != wan.IPv4() || got.Prefix != "2001:db8:2::/56" {
				t.Fatal(got)
			}
		})
	}
}

func TestMissingWANStatus(t *testing.T) {
	for _, raw := range []string{`{"interface":[{"interface":"wan","device":"eth0","up":true,`, `{}`, `{"interface":[{"interface":"wan","up":false,"l3_device":"eth1","ipv4-address":[{"address":"192.0.2.2"}]}]}`} {
		if wan := ParseUplink([]byte(raw), nil); wan.IPv4() != "" || wan.Port() == "eth0" {
			t.Fatal(wan)
		}
	}
}

func TestResolveUplink(t *testing.T) {
	const (
		route   = `,"route":[{"target":"0.0.0.0","mask":0}]`
		wan     = `{"interface":"wan","up":true,"proto":"static","device":"eth1","l3_device":"eth1"` + route + `}`
		wanDown = `{"interface":"wan","up":false,"proto":"dhcp","device":"eth1"}`
		usb     = `{"interface":"USB","up":true,"proto":"dhcp","device":"wwan0_1","l3_device":"wwan0_1","metric":10` + route + `}`
		usbDown = `{"interface":"USB","up":false,"proto":"dhcp","device":"wwan0_1"}`
		lan     = `{"interface":"lan","up":true,"proto":"static","l3_device":"br-lan","route":[{"target":"192.0.2.0","mask":24}]}`
		vpn     = `{"interface":"vpn","up":true,"proto":"wireguard","l3_device":"vpn"` + route + `}`
		policy  = `{"interface":"alt","up":true,"proto":"dhcp","l3_device":"eth3","route":[{"target":"0.0.0.0","mask":0,"table":100}]}`
		cheap   = `{"interface":"wanb","up":true,"proto":"dhcp","l3_device":"eth2","metric":50,"route":[{"target":"0.0.0.0","mask":0,"metric":5}]}`
	)
	peer := strings.Replace(usb, `"metric":10`, `"metric":0`, 1)
	alt := strings.Replace(wan, "wan", "zzz", 1)
	for _, tc := range []struct {
		name, configured, pulled string
		nics                     []string
		want                     string
	}{
		{"equal prefers configured", "USB", "", []string{wan, peer}, "USB"},
		{"equal prefers wan", "", "", []string{peer, wan}, "wan"},
		{"equal stable forward", "", "", []string{alt, peer}, "USB"},
		{"equal stable reversed", "", "", []string{peer, alt}, "USB"},
		{"configured wins over a better route", "USB", "", []string{wan, usb}, "USB"},
		{"configured down follows the route", "USB", "", []string{usbDown, wan}, "wan"},
		{"configured unplugged follows the route", "wan", "eth1", []string{wan, usb}, "USB"},
		{"configured unplugged without another uplink", "wan", "eth1", []string{wan, lan}, "wan"},
		{"configured missing without a route", "USB", "", []string{lan}, "USB"},
		{"detects the only route", "", "", []string{lan, wanDown, usb}, "USB"},
		{"ignores an unplugged static wan", "", "eth1", []string{wan, usb}, "USB"},
		{"lowest interface metric", "", "", []string{usb, wan}, "wan"},
		{"route metric beats interface metric", "", "", []string{usb, cheap}, "wanb"},
		{"skips tunnels and policy tables", "", "", []string{vpn, policy, usb}, "USB"},
		{"falls back to wan", "", "", []string{lan, wanDown}, "wan"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			nics := parseNetifdDump([]byte(`{"interface":[` + strings.Join(tc.nics, ",") + `]}`))
			if len(nics) != len(tc.nics) {
				t.Fatal("fixture did not parse")
			}
			got := resolveUplink(nics, &config.SiteConfig{WANInterface: tc.configured}, func(dev string) bool { return dev != "" && dev == tc.pulled })
			if got.Name != tc.want {
				t.Fatalf("got %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestDetectedUplinkAssignment(t *testing.T) {
	dump := `{"interface":[
 {"interface":"wan","up":false,"device":"eth1","proto":"dhcp"},
 {"interface":"wan6","up":true,"l3_device":"eth1","ipv6-prefix":[{"address":"2001:db8:9::","mask":64}]},
 {"interface":"USB","up":true,"proto":"dhcp","l3_device":"wwan0_1","ipv4-address":[{"address":"192.0.2.5"}],"route":[{"target":"0.0.0.0","mask":0}]},
 {"interface":"USBv6","up":true,"proto":"dhcpv6","l3_device":"wwan0_1","ipv6-prefix":[{"address":"2001:db8:5::","mask":64}]}]}`
	got := ParseWANAssignment([]byte(dump), "boot/3", nil)
	if got.IP != "192.0.2.5" || got.Prefix != "2001:db8:5::/64" {
		t.Fatal(got)
	}
}

func TestCellularUplink(t *testing.T) {
	for _, tc := range []struct {
		wan  WANStatus
		want bool
	}{
		{WANStatus{Proto: "dhcp", L3Device: "wwan0_1"}, true},
		{WANStatus{Proto: "dhcp", L3Device: "rmnet_mhi0"}, true},
		{WANStatus{Proto: "qmi", L3Device: "usb0"}, true},
		{WANStatus{Name: "USB", Proto: "dhcp", L3Device: "usb0"}, false}, // could be a tethered phone
		{WANStatus{Name: "wan", Proto: "pppoe", L3Device: "pppoe-wan"}, false},
	} {
		if tc.wan.Cellular() != tc.want {
			t.Errorf("%+v: want %v", tc.wan, tc.want)
		}
	}
}

func TestDHCPExposure(t *testing.T) {
	data := []byte(`table inet fw4 {
 chain input {
 type filter hook input priority filter; policy drop;
 iifname "eth1" tcp dport 443 accept
 iifname "eth0" tcp dport 80 accept
 }
 }`)
	rows, known := KernelExposure(data, "eth1")
	if !known || len(rows) != 1 || rows[0].ExternalPort != "443" {
		t.Fatal(rows, known)
	}
	if _, known := KernelExposure(data, ""); known {
		t.Fatal("missing WAN must leave exposure unknown")
	}
}

func TestAddressChangeWithoutPPPoERedial(t *testing.T) {
	journal := WANJournal{Dir: t.TempDir()}
	now := time.Now()
	first := WANAssignment{Protocol: "dhcp", IP: "192.0.2.1", Session: "boot/1"}
	if _, err := journal.Observe(now, first); err != nil {
		t.Fatal(err)
	}
	next := WANAssignment{Protocol: "dhcp", IP: "192.0.2.2", Session: "boot/2"}
	if _, err := journal.Observe(now.Add(time.Minute), next); err != nil {
		t.Fatal(err)
	}
	if len(journal.today) != 2 || journal.today[1].Redial || !journal.today[1].NewIP {
		t.Fatal(journal.today)
	}
}
