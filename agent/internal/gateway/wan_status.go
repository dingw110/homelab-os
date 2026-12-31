package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/sysx"
)

// WANStatus keeps the device carrying frames separate from the routed link.
// On PPPoE these are typically an Ethernet port and a PPP interface.
type WANStatus struct {
	Name      string `json:"interface"`
	Device    string `json:"device"`
	L3Device  string `json:"l3_device"`
	Proto     string `json:"proto"`
	Up        bool   `json:"up"`
	Metric    int    `json:"metric"`
	Addresses []struct {
		Address string `json:"address"`
	} `json:"ipv4-address"`
	Routes []struct {
		Target string `json:"target"`
		Mask   int    `json:"mask"`
		Metric *int   `json:"metric"`
		Table  *int   `json:"table"`
	} `json:"route"`
}

// netifdInterface is one entry of `ubus call network.interface dump`.
type netifdInterface struct {
	WANStatus
	Prefixes []struct {
		Address   string `json:"address"`
		Mask      int    `json:"mask"`
		Valid     *int64 `json:"valid"`
		Preferred *int64 `json:"preferred"`
	} `json:"ipv6-prefix"`
}

func (s WANStatus) Port() string {
	if s.Device != "" && (s.L3Device == "" || s.Proto == "pppoe") {
		return s.Device
	}
	return s.L3Device
}

func (s WANStatus) IPv4() string {
	if !s.Up || s.L3Device == "" {
		return ""
	}
	for _, item := range s.Addresses {
		ip, err := netip.ParseAddr(item.Address)
		if err == nil && ip.Is4() && ip.IsGlobalUnicast() {
			return ip.String()
		}
	}
	return ""
}

// Cellular reports a mobile data link, by its netifd protocol or kernel device name.
func (s WANStatus) Cellular() bool {
	switch s.Proto {
	case "qmi", "mbim", "ncm", "3g", "wwan", "modemmanager":
		return true
	}
	return strings.HasPrefix(s.L3Device, "wwan") || strings.HasPrefix(s.L3Device, "rmnet")
}

// defaultMetric returns the lowest metric of the IPv4 default routes in the main table.
func (s WANStatus) defaultMetric() (int, bool) {
	const mainTable = 254
	best, found := 0, false
	for _, r := range s.Routes {
		if r.Target != "0.0.0.0" || r.Mask != 0 || (r.Table != nil && *r.Table != mainTable) {
			continue
		}
		metric := s.Metric
		if r.Metric != nil {
			metric = *r.Metric
		}
		if !found || metric < best {
			best, found = metric, true
		}
	}
	return best, found
}

// A VPN may own the default route, but it runs over the uplink and is not one.
func (s WANStatus) tunnel() bool {
	switch s.Proto {
	case "wireguard", "amneziawg", "openvpn", "gre", "vti", "vxlan":
		return true
	}
	return false
}

// A static interface can keep its address and route after the cable is pulled.
func unplugged(device string) bool {
	if device == "" {
		return false
	}
	raw, err := os.ReadFile(filepath.Join("/sys/class/net", filepath.Base(device), "carrier"))
	return err == nil && strings.TrimSpace(string(raw)) == "0"
}

// resolveUplink picks the interface carrying internet traffic. The configured one wins
// while it is usable. Otherwise the best IPv4 default route decides. With neither, the
// configured (or conventional) interface is returned as netifd reports it.
func resolveUplink(nics []netifdInterface, site *config.SiteConfig, unplugged func(string) bool) WANStatus {
	usable := func(s WANStatus) bool {
		return s.Up && s.L3Device != "" && !unplugged(s.L3Device) && !unplugged(s.Device)
	}
	fallback := WANStatus{Name: site.WANName()}
	for _, nic := range nics {
		if nic.Name == fallback.Name {
			fallback = nic.WANStatus
			break
		}
	}
	if !site.AutoWAN() && usable(fallback) {
		return fallback
	}
	best, bestMetric, found := fallback, 0, false
	for _, nic := range nics {
		metric, ok := nic.defaultMetric()
		preferTie := best.Name != fallback.Name && (nic.Name == fallback.Name || nic.Name < best.Name)
		if ok && usable(nic.WANStatus) && !nic.tunnel() && (!found || metric < bestMetric || metric == bestMetric && preferTie) {
			best, bestMetric, found = nic.WANStatus, metric, true
		}
	}
	return best
}

func parseNetifdDump(raw []byte) []netifdInterface {
	var dump struct {
		Interfaces []netifdInterface `json:"interface"`
	}
	if json.Unmarshal(raw, &dump) != nil {
		return nil
	}
	return dump.Interfaces
}

// ParseUplink finds the active uplink in a netifd interface dump.
func ParseUplink(raw []byte, site *config.SiteConfig) WANStatus {
	return resolveUplink(parseNetifdDump(raw), site, unplugged)
}

func ReadWANStatus(ctx context.Context, site *config.SiteConfig) WANStatus {
	raw, err := readNetifdDump(ctx)
	if err != nil {
		return WANStatus{Name: site.WANName()}
	}
	return ParseUplink(raw, site)
}

func readNetifdDump(ctx context.Context) ([]byte, error) {
	const limit = 256 << 10
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := sysx.Command(ctx, "ubus", "call", "network.interface", "dump")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(pipe, limit))
	_ = pipe.Close()
	return raw, errors.Join(cmd.Wait(), err)
}
