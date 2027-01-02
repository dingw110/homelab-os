package main

import (
	"net"
	"strings"
	"time"
)

type lanV6 struct {
	mac       string
	reachable bool
}

func readLANv6() map[string]lanV6 {
	b, e := cmdOutputTimeout(3*time.Second, "ip", "-6", "neigh", "show", "dev", "br-lan")
	if e != nil {
		return nil
	}
	return parseLANv6(string(b))
}

func parseLANv6(raw string) map[string]lanV6 {
	out := map[string]lanV6{}
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || strings.Contains(line, "FAILED") || strings.Contains(line, "INCOMPLETE") {
			continue
		}
		ip := net.ParseIP(f[0])
		if !ip.IsGlobalUnicast() || ip.To4() != nil {
			continue
		}
		for i := 1; i+1 < len(f); i++ {
			if f[i] == "lladdr" && validStation(f[i+1]) {
				out[ip.String()] = lanV6{strings.ToUpper(f[i+1]), liveNeighbor(f[len(f)-1])}
				break
			}
		}
	}
	return out
}

func liveNeighbor(state string) bool {
	return state == "REACHABLE" || state == "DELAY" || state == "PROBE"
}

func ensureLocalClient(byMAC map[string]*ClientTelemetry, aps map[string]apClientInfo, staticMACs map[string]string, mac string) *ClientTelemetry {
	if c := byMAC[mac]; c != nil {
		return c
	}
	name, fixed := staticMACs[mac]
	c := &ClientTelemetry{MAC: mac, Hostname: name, FixedIP: fixed, Interface: "br-lan", Band: "wired", UplinkNode: "router"}
	if ap, ok := aps[mac]; ok {
		c.Interface, c.Band, c.UplinkNode = ap.Ifname, ap.Band, ap.UplinkNode
		if c.Hostname == "" {
			c.Hostname = ap.Hostname
		}
		c.Online = ap.Online
	}
	byMAC[mac] = c
	return c
}

func mergeLocalIdentities(byMAC map[string]*ClientTelemetry, aps map[string]apClientInfo, v6 map[string]lanV6, conns map[string]int, staticMACs map[string]string, reachable map[string]bool) {
	best := map[string]leaselessNeighbor{}
	for ip, n := range v6 {
		_, fixed := staticMACs[n.mac]
		ap, known := aps[n.mac]
		next := leaselessNeighbor{ip: ip, conns: conns[ip], rank: leaselessRank(n.reachable, ap.Online, known, conns[ip])}
		live := next.rank > 0
		if !live && !fixed && !known && byMAC[n.mac] == nil {
			continue
		}
		c := ensureLocalClient(byMAC, aps, staticMACs, n.mac)
		if n.reachable {
			reachable[n.mac] = true
		}
		if prev, ok := best[n.mac]; (c.IP == "" || strings.Contains(c.IP, ":")) && (!ok || next.betterThan(prev)) {
			best[n.mac] = next
			c.IP = ip
		}
		c.Online = c.Online || live
	}
	// Local association and departure evidence takes precedence over both address families.
	for mac, ap := range aps {
		if ap.UplinkNode == localAPNode && (ap.Online || byMAC[mac] != nil) && validStation(mac) {
			c := ensureLocalClient(byMAC, aps, staticMACs, mac)
			c.Interface, c.Band, c.UplinkNode = ap.Ifname, ap.Band, ap.UplinkNode
			c.Online = ap.Online
		}
	}
	counts := clientConnCounts(conns, func(ip string) string { return v6[ip].mac })
	for _, c := range byMAC {
		c.Conns = counts(c)
	}
}

// Count all IPv6 addresses once per MAC and only the selected IPv4 address.
func clientConnCounts(perIP map[string]int, lookup func(string) string) func(*ClientTelemetry) int {
	v6 := map[string]int{}
	for ip, n := range perIP {
		if strings.Contains(ip, ":") {
			if mac := lookup(canonicalIPString(ip)); mac != "" {
				v6[mac] += n
			}
		}
	}
	return func(c *ClientTelemetry) int {
		n := v6[c.MAC]
		if !strings.Contains(c.IP, ":") {
			n += perIP[c.IP]
		}
		return n
	}
}

// applyIPv6NeighborsAndSwap adds IPv6 aliases and atomically publishes the identity maps.
func applyIPv6NeighborsAndSwap(
	a *Agent,
	byMAC map[string]*ClientTelemetry,
	nextIPToName, nextIPToMac, nextMacToIPv4 map[string]string,
	nextIPConflicts map[string]bool, neighbors map[string]lanV6,
) {
	a.clients.mu.Lock()
	defer a.clients.mu.Unlock()
	if neighbors != nil {
		for ip6, n := range neighbors {
			mac6 := n.mac
			nextIPToMac[ip6] = mac6
			if alias, ok := a.clients.aliases[mac6]; ok && alias != "" {
				nextIPToName[ip6] = alias
			} else if c, ok := byMAC[mac6]; ok && c.Hostname != "" {
				nextIPToName[ip6] = c.Hostname
			}
		}
		a.clients.lastIPv6OK = time.Now()
	} else if time.Since(a.clients.lastIPv6OK) <= 35*time.Second {
		for ip, mac := range a.clients.ipToMac {
			if strings.Contains(ip, ":") {
				nextIPToMac[ip] = mac
				nextIPToName[ip] = a.clients.ipToName[ip]
			}
		}
	}

	a.clients.ipToName = nextIPToName
	a.clients.ipToMac = nextIPToMac
	a.clients.macToIPv4 = nextMacToIPv4
	a.clients.ipConflicts = nextIPConflicts
}
