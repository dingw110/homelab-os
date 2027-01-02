package main

import (
	"bytes"
	"net"
	"os"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/gateway"
	"homelab-agent/internal/store"
)

func readStaticDHCPMACs() map[string]string {
	res := make(map[string]string)
	out, err := cmdOutputTimeout(4*time.Second, "uci", "show", "dhcp")
	if err != nil {
		return res
	}
	names := make(map[string]string)
	macs := make(map[string]string)
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		parts := strings.SplitN(line, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k := parts[0]
		v := strings.Trim(parts[1], `"'`)
		segs := strings.Split(k, ".")
		if len(segs) == 3 {
			sec, opt := segs[1], segs[2]
			if opt == "name" {
				names[sec] = v
			} else if opt == "mac" {
				macs[sec] = strings.ToUpper(v)
			}
		}
	}
	for sec, mac := range macs {
		res[mac] = names[sec]
	}
	return res
}

func (a *Agent) readClients(connsByIP map[string]int) []ClientTelemetry {
	staticMACs := readStaticDHCPMACs()
	info, _ := os.Stat("/tmp/dhcp.leases")
	raw, _ := os.ReadFile("/tmp/dhcp.leases")
	var modified time.Time
	if info != nil {
		modified = info.ModTime()
	}
	byMAC, hasDhcpLease, apSnapshot := a.wireless.readDHCPLeases(raw, time.Now(), modified, staticMACs, connsByIP)
	neighReachable, neighFailed, ipClaims := mergeIPv4Neighbors(byMAC, staticMACs, apSnapshot, connsByIP, a.siteConfig())
	v6 := readLANv6()
	mergeLocalIdentities(byMAC, apSnapshot, v6, connsByIP, staticMACs, neighReachable)
	nextIPConflicts := detectIPConflicts(byMAC, ipClaims)
	bestByIP := selectBestClientsByIP(byMAC, apSnapshot, hasDhcpLease, neighReachable, neighFailed)

	list, nextIPToName, nextIPToMac, nextMacToIPv4 := buildClientsAndIPv4Maps(a, byMAC, bestByIP, apSnapshot, neighReachable)
	populateRouterLocalIPs(nextIPToName, a.siteConfig().RouterDisplayName())
	applyIPv6NeighborsAndSwap(a, byMAC, nextIPToName, nextIPToMac, nextMacToIPv4, nextIPConflicts, v6)

	sort.Slice(list, func(i, j int) bool {
		if list[i].Online != list[j].Online {
			return list[i].Online
		}
		if list[i].FixedIP != list[j].FixedIP {
			return list[i].FixedIP
		}
		return ipToUint32(list[i].IP) < ipToUint32(list[j].IP)
	})
	return list
}

type leaseStamp struct {
	ip      string
	expires int64
}

func (w *agentWirelessState) readDHCPLeases(raw []byte, now, modified time.Time, staticMACs map[string]string, connsByIP map[string]int) (map[string]*ClientTelemetry, map[string]bool, map[string]apClientInfo) {
	byMAC := make(map[string]*ClientTelemetry)
	hasDhcpLease := make(map[string]bool)
	var stamps map[string]leaseStamp
	if raw != nil {
		stamps = make(map[string]leaseStamp)
	}
	leases := parseLeaseRows(raw, now, stamps)

	apSnapshot, renewed := w.snapshotAPClients(stamps, modified)
	for _, lease := range leases {
		mac := lease.MAC
		hasDhcpLease[mac] = true
		host := lease.Name
		if host == "" {
			if sn := staticMACs[mac]; sn != "" {
				host = sn
			} else if ap, ok := apSnapshot[mac]; ok && ap.Hostname != "" {
				host = ap.Hostname
			} else {
				host = lease.IP
			}
		}
		_, isFixed := staticMACs[mac]
		byMAC[mac] = &ClientTelemetry{
			MAC:        mac,
			IP:         lease.IP,
			Hostname:   host,
			FixedIP:    isFixed,
			Online:     renewed[mac] || connsByIP[lease.IP] > 0,
			Interface:  "br-lan",
			Band:       "wired",
			UplinkNode: "router",
			Conns:      connsByIP[lease.IP],
		}
	}
	return byMAC, hasDhcpLease, apSnapshot
}

func (w *agentWirelessState) snapshotAPClients(stamps map[string]leaseStamp, modified time.Time) (map[string]apClientInfo, map[string]bool) {
	w.radiosMu.Lock()
	defer w.radiosMu.Unlock()
	w.mu.Lock()
	apSnapshot := make(map[string]apClientInfo, len(w.apClients))
	for k, v := range w.apClients {
		if v.UplinkNode != localAPNode || v.Online {
			apSnapshot[k] = v
		}
	}
	w.mu.Unlock()
	cache := &w.local
	if stamps != nil {
		cache.leases = stamps
	}
	renewed := make(map[string]bool)
	for mac, d := range cache.departed {
		// dnsmasq records expiry, not issue time. A file rewrite alone
		// isn't evidence of a new lease for this particular MAC.
		if stamp, ok := stamps[mac]; ok && modified.After(d.at) && stamp != d.lease {
			delete(cache.departed, mac)
			renewed[mac] = true
			continue
		}
		if !modified.After(d.at) && !modified.IsZero() && stamps != nil {
			d.lease = stamps[mac]
			cache.departed[mac] = d
		}
		apSnapshot[mac] = d.station
	}
	return apSnapshot, renewed
}

func addIPClaim(claims map[string]map[string]struct{}, ip, mac string) {
	ip = strings.TrimSpace(ip)
	mac = strings.ToUpper(strings.TrimSpace(mac))
	if ip == "" || mac == "" {
		return
	}
	set := claims[ip]
	if set == nil {
		set = make(map[string]struct{}, 2)
		claims[ip] = set
	}
	set[mac] = struct{}{}
}

func mergeIPv4Neighbors(
	byMAC map[string]*ClientTelemetry,
	staticMACs map[string]string,
	apSnapshot map[string]apClientInfo,
	connsByIP map[string]int,
	site *config.SiteConfig,
) (map[string]bool, map[string]bool, map[string]map[string]struct{}) {
	out, err := cmdOutputTimeout(3*time.Second, "ip", "-4", "neigh", "show", "dev", "br-lan")
	if err != nil {
		claims := make(map[string]map[string]struct{}, len(byMAC))
		for mac, c := range byMAC {
			if c != nil {
				addIPClaim(claims, c.IP, mac)
			}
		}
		return make(map[string]bool), make(map[string]bool), claims
	}
	return mergeIPv4NeighborLines(string(out), byMAC, staticMACs, apSnapshot, connsByIP, site)
}

func mergeIPv4NeighborLines(
	out string,
	byMAC map[string]*ClientTelemetry,
	staticMACs map[string]string,
	apSnapshot map[string]apClientInfo,
	connsByIP map[string]int,
	site *config.SiteConfig,
) (map[string]bool, map[string]bool, map[string]map[string]struct{}) {
	neighReachable := make(map[string]bool)
	neighFailed := make(map[string]bool)
	neighFailedIP := make(map[string]bool)
	ipClaims := make(map[string]map[string]struct{}, len(byMAC))
	for mac, c := range byMAC {
		if c != nil {
			addIPClaim(ipClaims, c.IP, mac)
		}
	}
	leaseless := make(map[string]leaselessNeighbor)
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		ip := f[0]
		var mac string
		for i := 1; i < len(f); i++ {
			if f[i] == "lladdr" && i+1 < len(f) {
				mac = strings.ToUpper(f[i+1])
			}
		}
		state := f[len(f)-1]
		if state == "FAILED" || state == "INCOMPLETE" {
			neighFailedIP[ip] = true
			if mac != "" {
				neighFailed[mac] = true
				if c, ok := byMAC[mac]; ok {
					c.Online = false
				}
			} else {
				for _, c := range byMAC {
					if c.IP == ip {
						c.Online = false
					}
				}
			}
			continue
		}
		if mac == "" {
			continue
		}
		if isLANClientIP(ip, site) {
			addIPClaim(ipClaims, ip, mac)
		}
		activeReach := liveNeighbor(state)
		if activeReach {
			neighReachable[mac] = true
		}
		if c, ok := byMAC[mac]; ok {
			if activeReach || (c.Conns > 0 && !neighFailedIP[c.IP]) {
				c.Online = true
			}
			c.Conns = connsByIP[c.IP]
		} else if isLANClientIP(ip, site) {
			ap, known := apSnapshot[mac]
			next := leaselessNeighbor{ip: ip, conns: connsByIP[ip], rank: leaselessRank(activeReach, ap.Online, known, connsByIP[ip])}
			if prev, found := leaseless[mac]; (next.rank > 0 || ap.UplinkNode == localAPNode) && (!found || next.betterThan(prev)) {
				leaseless[mac] = next
			}
		}
	}
	for mac, n := range leaseless {
		host := n.ip
		_, isFixed := staticMACs[mac]
		if sn := staticMACs[mac]; sn != "" {
			host = sn
		} else if ap, ok := apSnapshot[mac]; ok && ap.Hostname != "" {
			host = ap.Hostname
		}
		byMAC[mac] = &ClientTelemetry{
			MAC:        mac,
			IP:         n.ip,
			Hostname:   host,
			FixedIP:    isFixed,
			Online:     n.rank > 0,
			Interface:  "br-lan",
			Band:       "wired",
			UplinkNode: "router",
			Conns:      n.conns,
		}
		addIPClaim(ipClaims, n.ip, mac)
	}
	return neighReachable, neighFailed, ipClaims
}

// leaselessNeighbor is a device in the neighbor table without a DHCP lease.
type leaselessNeighbor struct {
	ip          string
	conns, rank int
}

// leaselessRank says how sure it is that the device is here, 0 for not at all.
// An idle neighbor entry turns stale within a minute, so being reachable alone
// would drop quiet devices that never left.
func leaselessRank(reachable, onWiFi, knownToAP bool, conns int) int {
	switch {
	case reachable:
		return 3
	case onWiFi:
		return 2
	case !knownToAP && conns > 0:
		return 1
	}
	return 0
}

// betterThan picks one address for a device that has several.
func (n leaselessNeighbor) betterThan(o leaselessNeighbor) bool {
	if n.rank != o.rank {
		return n.rank > o.rank
	}
	if n.conns != o.conns {
		return n.conns > o.conns // a former address only has leftovers
	}
	return bytes.Compare(net.ParseIP(n.ip), net.ParseIP(o.ip)) < 0
}

// detectIPConflicts records every IPv4 address claimed by more than one distinct MAC
// across DHCP leases and IPv4 neighbor observations before selectBestClientsByIP deduplicates for display.
func detectIPConflicts(byMAC map[string]*ClientTelemetry, extraClaims ...map[string]map[string]struct{}) map[string]bool {
	claims := make(map[string]map[string]struct{}, len(byMAC))
	for mac, c := range byMAC {
		if c != nil {
			addIPClaim(claims, c.IP, mac)
		}
	}
	for _, group := range extraClaims {
		for ip, macs := range group {
			for mac := range macs {
				addIPClaim(claims, ip, mac)
			}
		}
	}
	conflicts := make(map[string]bool)
	for ip, macs := range claims {
		if len(macs) > 1 {
			conflicts[ip] = true
		}
	}
	return conflicts
}

// selectBestClientsByIP deduplicates by IP, prioritizing live reachability & AP association above static reservation.
func selectBestClientsByIP(
	byMAC map[string]*ClientTelemetry,
	apSnapshot map[string]apClientInfo,
	hasDhcpLease, neighReachable, neighFailed map[string]bool,
) map[string]string {
	scoreClient := func(mac string, c *ClientTelemetry) int {
		s := 0
		if neighReachable[mac] {
			s += 8
		}
		if ap, ok := apSnapshot[mac]; ok && ap.Online {
			s += 6
		}
		if hasDhcpLease[mac] {
			s += 4
		}
		if c.FixedIP {
			s += 3
		}
		if c.Conns > 0 {
			s += 2
		}
		if neighFailed[mac] {
			s -= 4
		}
		return s
	}
	bestByIP := make(map[string]string)
	for mac, c := range byMAC {
		if prevMAC, exists := bestByIP[c.IP]; exists {
			if scoreClient(mac, c) > scoreClient(prevMAC, byMAC[prevMAC]) {
				bestByIP[c.IP] = mac
			}
		} else {
			bestByIP[c.IP] = mac
		}
	}
	return bestByIP
}

func buildClientsAndIPv4Maps(
	a *Agent,
	byMAC map[string]*ClientTelemetry,
	bestByIP map[string]string,
	apSnapshot map[string]apClientInfo,
	neighReachable map[string]bool,
) ([]ClientTelemetry, map[string]string, map[string]string, map[string]string) {
	a.clients.mu.Lock()
	defer a.clients.mu.Unlock()

	var list []ClientTelemetry
	nextIPToName := make(map[string]string, len(byMAC)*2)
	nextIPToMac := make(map[string]string, len(byMAC)*2)
	nextMacToIPv4 := make(map[string]string, len(byMAC))

	for mac, c := range byMAC {
		if c.IP != "" && bestByIP[c.IP] != mac {
			continue
		}
		c.Model = a.clients.clientModels[mac]
		if alias, ok := a.clients.aliases[mac]; ok && alias != "" {
			c.Alias = alias
		}
		if ap, ok := apSnapshot[mac]; ok {
			c.UplinkNode = ap.UplinkNode
			c.Band = ap.Band
			c.SSID = ap.SSID
			c.SignalDbm = ap.SignalDbm
			c.NoiseDbm = ap.NoiseDbm
			c.SNR = ap.SNR
			c.LinkSpeedMbps = ap.LinkSpeedMbps
			c.RxMbps = ap.RxMbps
			c.TxMbps = ap.TxMbps
			c.TotalRxGB = ap.TotalRxGB
			c.TotalTxGB = ap.TotalTxGB
			c.UptimeSec = ap.UptimeSec
			if ap.Online {
				c.Online = true
			} else if !neighReachable[mac] && c.Conns == 0 {
				c.Online = false
			}
		} else if c.Band == "wired" {
			c.SSID = "有线直连 (ETH)"
		}
		if apNode, ok := a.siteConfig().APByMAC(mac); ok {
			if apNode.UplinkNode != "" {
				c.UplinkNode = apNode.UplinkNode
			}
			if apNode.UplinkBand != "" {
				c.Band = apNode.UplinkBand
			}
			if apNode.UplinkSSID != "" {
				c.SSID = apNode.UplinkSSID
			}
		}
		if c.IP != "" {
			if c.Alias != "" {
				nextIPToName[c.IP] = c.Alias
			} else if c.Hostname != "" {
				nextIPToName[c.IP] = c.Hostname
			}
			nextIPToMac[c.IP] = mac
			if net.ParseIP(c.IP).To4() != nil {
				nextMacToIPv4[mac] = c.IP
			}
		}
		if sp, ok := a.clients.clientSparklines[store.CanonicalClientKey(mac, c.IP)]; ok {
			c.HistoryRx = sp.Rx
			c.HistoryTx = sp.Tx
		}
		list = append(list, *c)
	}
	return list, nextIPToName, nextIPToMac, nextMacToIPv4
}

// populateRouterLocalIPs labels all router-owned local/WAN interface IPs (PPPoE WAN public IP, LAN gateway, loopback, Docker, Tailscale).
func populateRouterLocalIPs(nextIPToName map[string]string, routerLabel string) {
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			if ipNet, ok := addr.(*net.IPNet); ok && ipNet.IP != nil {
				ipStr := ipNet.IP.String()
				if ipStr != "" && nextIPToName[ipStr] == "" {
					nextIPToName[ipStr] = routerLabel
				}
			}
		}
	}
	nextIPToName["router"] = routerLabel
}

func validStation(mac string) bool {
	m, e := net.ParseMAC(mac)
	return e == nil && len(m) == 6 && m[0]&1 == 0 && m.String() != "00:00:00:00:00:00"
}

func parseLeases(raw []byte, now time.Time) []leaseStatus {
	return parseLeaseRows(raw, now, nil)
}

func parseLeaseRows(raw []byte, now time.Time, stamps map[string]leaseStamp) []leaseStatus {
	if raw == nil {
		return nil
	}
	rows := []leaseStatus{}
	gateway.VisitActiveLeases(raw, now.Unix(), func(ip, mac, name string, expires int64) {
		if validStation(mac) {
			if stamps != nil {
				stamps[mac] = leaseStamp{ip, expires}
			}
			rows = append(rows, leaseStatus{MAC: mac, IP: ip, Name: name})
		}
	})
	return rows
}

func ipToUint32(s string) uint32 {
	ip := net.ParseIP(s).To4()
	if ip == nil {
		return 0xffffffff
	}
	return uint32(ip[0])<<24 | uint32(ip[1])<<16 | uint32(ip[2])<<8 | uint32(ip[3])
}
