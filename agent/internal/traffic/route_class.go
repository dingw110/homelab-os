package traffic

import (
	"sort"
	"strings"
	"time"
)

// What finally happened to the bytes of a period. Direct is clash plus bypass.
// Everything after proxy belongs to neither side and is reported on its own.
const (
	RouteClash        = "clash"        // OpenClash handled it and its chain ended in DIRECT
	RouteBypass       = "bypass"       // forwarded by the kernel without reaching OpenClash
	RouteProxy        = "proxy"        // left through a proxy node
	RouteBlocked      = "blocked"      // REJECT or REJECT-DROP
	RouteUndetermined = "undetermined" // OpenClash reported no chain
	RouteUnsourced    = "unsourced"    // conntrack flow not confirmed to bypass OpenClash
	RouteShortLived   = "shortlived"   // in the core's totals, but its connection was never sampled

	routeDirect     = "direct" // direct bytes recorded before the split existed
	routeExit       = "exit"
	exitClassPrefix = routeExit + ":"
	maxExitClasses  = 64

	// UnknownEgress stands in for the exit of a connection without a chain.
	UnknownEgress = "UNKNOWN"
)

// routeOf classifies a connection by the first entry of its chain, the final exit.
func routeOf(chains []string) (class, egress string) {
	if len(chains) == 0 || chains[0] == "" {
		return RouteUndetermined, UnknownEgress
	}
	return classOfEgress(chains[0]), chains[0]
}

func classOfEgress(egress string) string {
	switch egress {
	case "", UnknownEgress:
		return RouteUndetermined
	case "DIRECT":
		return RouteClash
	case "REJECT", "REJECT-DROP":
		return RouteBlocked
	}
	return RouteProxy
}

// exitGroup names the policy group that picked the node, or the node itself
// when a rule points straight at it.
func exitGroup(chains []string) string {
	if len(chains) > 1 && chains[1] != "" {
		return chains[1]
	}
	return chains[0]
}

// ClassStats holds one counter per route class, plus one per exit group under
// "exit:<group>". Exit rows repeat bytes of the proxy class.
type ClassStats map[string]ByteCounter

func (s *ClassStats) add(class string, v ByteCounter) {
	if v == (ByteCounter{}) {
		return
	}
	if *s == nil {
		*s = make(ClassStats, 8)
	}
	cur := (*s)[class]
	cur.Down += v.Down
	cur.Up += v.Up
	cur.Conns += v.Conns
	(*s)[class] = cur
}

func (s *ClassStats) addExit(group string, v ByteCounter) {
	key := exitClassPrefix + group
	// A group beyond the cap stays in the proxy class and shows as its remainder.
	if _, ok := (*s)[key]; ok || len(*s) < maxExitClasses {
		s.add(key, v)
	}
}

func (s *ClassStats) merge(other ClassStats) {
	for class, v := range other {
		s.add(class, v)
	}
}

func (s ClassStats) sum(classes ...string) ByteCounter {
	var out ByteCounter
	for _, class := range classes {
		v := s[class]
		out.Down += v.Down
		out.Up += v.Up
		out.Conns += v.Conns
	}
	return out
}

// Other sums what is neither direct nor proxied.
func (s ClassStats) Other() ByteCounter {
	return s.sum(RouteBlocked, RouteUndetermined, RouteUnsourced, RouteShortLived)
}

// Bytes returns everything the device moved, whatever the route.
func (c *ClientBucketStat) Bytes() (down, up uint64) {
	return c.ProxyDown + c.DirectDown + c.OtherDown, c.ProxyUp + c.DirectUp + c.OtherUp
}

func (c *ClientBucketStat) mixed() bool {
	return c.ProxyDown+c.ProxyUp > 0 && c.DirectDown+c.DirectUp > 0
}

func (c *ClientBucketStat) onlyProxy() bool {
	return c.ProxyDown+c.ProxyUp > 0 && c.DirectDown+c.DirectUp == 0
}

// NonProxy returns all bytes of the minute that did not leave through a proxy.
func (b *TrafficMinuteBucket) NonProxy() (down, up uint64) {
	other := b.Classes.Other()
	return b.DirectDown + other.Down, b.DirectUp + other.Up
}

// NonProxy returns all bytes of the hour that did not leave through a proxy.
func (h *HourlyTrafficRollup) NonProxy() (down, up uint64) {
	other := h.Classes.Other()
	return h.DirectDown + other.Down, h.DirectUp + other.Up
}

// RestoreClassTotals raises totals summed from device rows to those of the
// stored classes, which also cover traffic no device row could hold. It reports
// whether the classes cover the whole period.
func (b *TrafficMinuteBucket) RestoreClassTotals() bool {
	return b.Classes.raise(&b.ProxyDown, &b.ProxyUp, &b.DirectDown, &b.DirectUp, &b.Conns)
}

// RestoreClassTotals is the hourly counterpart of the minute method.
func (h *HourlyTrafficRollup) RestoreClassTotals() bool {
	return h.Classes.raise(&h.ProxyDown, &h.ProxyUp, &h.DirectDown, &h.DirectUp, &h.Conns)
}

func (s ClassStats) raise(proxyDown, proxyUp, directDown, directUp *uint64, conns *uint32) bool {
	proxy, direct := s[RouteProxy], s.sum(RouteClash, RouteBypass)
	all := proxy.Conns + direct.Conns + s.Other().Conns
	covered := all >= *conns
	*conns = max(*conns, all)
	for _, t := range []struct {
		have *uint64
		want uint64
	}{{proxyDown, proxy.Down}, {proxyUp, proxy.Up}, {directDown, direct.Down}, {directUp, direct.Up}} {
		covered = covered && t.want >= *t.have
		*t.have = max(*t.have, t.want)
	}
	return covered
}

// IsProxyEgress tells whether an exit name stands for a proxy node.
func IsProxyEgress(egress string) bool { return classOfEgress(egress) == RouteProxy }

// RouteRow is one line of the route breakdown. Conns is nil when only the bytes are known.
type RouteRow struct {
	ID    string  `json:"id"`
	Group string  `json:"group,omitempty"`
	Down  uint64  `json:"down"`
	Up    uint64  `json:"up"`
	Total uint64  `json:"total"`
	Conns *uint32 `json:"conns,omitempty"`
}

// routeRows lists the classes in display order. The rows add up to the period
// total: bytes without a finer class get a remainder row of their own.
func routeRows(s ClassStats, proxyDown, proxyUp, directDown, directUp uint64) []RouteRow {
	rows := make([]RouteRow, 0, len(s)+3)
	add := func(id, group string, v ByteCounter, conns *uint32) {
		rows = append(rows, RouteRow{ID: id, Group: group, Down: v.Down, Up: v.Up, Total: v.Down + v.Up, Conns: conns})
	}
	remainder := func(id string, down, up uint64, known ByteCounter) {
		rest := ByteCounter{Down: down - min(down, known.Down), Up: up - min(up, known.Up)}
		if rest.Down+rest.Up > 0 {
			add(id, "", rest, nil)
		}
	}
	for _, class := range []string{RouteClash, RouteBypass} {
		v := s[class]
		add(class, "", v, &v.Conns)
	}
	remainder(routeDirect, directDown, directUp, s.sum(RouteClash, RouteBypass))

	exits := make([]RouteRow, 0, 8)
	var known ByteCounter
	for key, v := range s {
		if group, ok := strings.CutPrefix(key, exitClassPrefix); ok {
			exits = append(exits, RouteRow{ID: routeExit, Group: group, Down: v.Down, Up: v.Up, Total: v.Down + v.Up, Conns: &v.Conns})
			known.Down += v.Down
			known.Up += v.Up
		}
	}
	sort.Slice(exits, func(i, j int) bool {
		if exits[i].Total != exits[j].Total {
			return exits[i].Total > exits[j].Total
		}
		return exits[i].Group < exits[j].Group
	})
	rows = append(rows, exits...)
	remainder(RouteProxy, proxyDown, proxyUp, known)

	for _, class := range []string{RouteBlocked, RouteUndetermined, RouteUnsourced} {
		v := s[class]
		add(class, "", v, &v.Conns)
	}
	add(RouteShortLived, "", s[RouteShortLived], nil)
	return rows
}

// periodTotals sums a queried period by route.
type periodTotals struct {
	ClientBucketStat
	classes ClassStats
}

// counters returns the totals of the minute in the shape used for one device.
func (b *TrafficMinuteBucket) counters() ClientBucketStat {
	other := b.Classes.Other()
	return ClientBucketStat{
		ProxyDown: b.ProxyDown, ProxyUp: b.ProxyUp, DirectDown: b.DirectDown, DirectUp: b.DirectUp,
		OtherDown: other.Down, OtherUp: other.Up,
		Conns: b.Conns, TCPConns: b.TCPConns, UDPConns: b.UDPConns, DomainsTruncated: b.DomainsTruncated,
	}
}

func (h *HourlyTrafficRollup) counters() ClientBucketStat {
	other := h.Classes.Other()
	return ClientBucketStat{
		ProxyDown: h.ProxyDown, ProxyUp: h.ProxyUp, DirectDown: h.DirectDown, DirectUp: h.DirectUp,
		OtherDown: other.Down, OtherUp: other.Up,
		Conns: h.Conns, TCPConns: h.TCPConns, UDPConns: h.UDPConns, DomainsTruncated: h.DomainsTruncated,
	}
}

func (cl HourlyClientRollup) counters() ClientBucketStat {
	return ClientBucketStat{
		ProxyDown: cl.ProxyDown, ProxyUp: cl.ProxyUp, DirectDown: cl.DirectDown, DirectUp: cl.DirectUp,
		OtherDown: cl.OtherDown, OtherUp: cl.OtherUp,
		Conns: cl.Conns, TCPConns: cl.TCPConns, UDPConns: cl.UDPConns, DomainsTruncated: cl.DomainsTruncated,
	}
}

// clientRouteStat books traffic of a single exit as a device counter.
func clientRouteStat(egress string, down, up uint64, conns uint32) ClientBucketStat {
	cs := ClientBucketStat{Conns: conns}
	switch classOfEgress(egress) {
	case RouteProxy:
		cs.ProxyDown, cs.ProxyUp = down, up
	case RouteClash:
		cs.DirectDown, cs.DirectUp = down, up
	default:
		cs.OtherDown, cs.OtherUp = down, up
	}
	return cs
}

func (c *ClientBucketStat) add(v ClientBucketStat) {
	c.ProxyDown += v.ProxyDown
	c.ProxyUp += v.ProxyUp
	c.DirectDown += v.DirectDown
	c.DirectUp += v.DirectUp
	c.OtherDown += v.OtherDown
	c.OtherUp += v.OtherUp
	c.Conns += v.Conns
	c.TCPConns += v.TCPConns
	c.UDPConns += v.UDPConns
	c.DomainsTruncated = c.DomainsTruncated || v.DomainsTruncated
}

func (p *TrafficTimelinePoint) add(v ClientBucketStat) {
	p.ProxyDown += v.ProxyDown
	p.ProxyUp += v.ProxyUp
	p.DirectDown += v.DirectDown
	p.DirectUp += v.DirectUp
	p.OtherDown += v.OtherDown
	p.OtherUp += v.OtherUp
	p.Conns += v.Conns
}

// describe writes the totals into a query response. The breakdown by route only
// exists for the whole network, not for one device or exit.
func (t *periodTotals) describe(out, summary map[string]any, breakdown bool, updatedAt time.Time) {
	summary["totalDown"], summary["totalUp"] = t.Bytes()
	summary["proxyDown"], summary["proxyUp"] = t.ProxyDown, t.ProxyUp
	summary["directDown"], summary["directUp"] = t.DirectDown, t.DirectUp
	summary["otherDown"], summary["otherUp"] = t.OtherDown, t.OtherUp
	summary["totalConns"], summary["tcpConns"], summary["udpConns"] = t.Conns, t.TCPConns, t.UDPConns
	if breakdown {
		other, direct, proxy := t.classes.Other().Conns, t.classes.sum(RouteClash, RouteBypass).Conns, t.classes[RouteProxy].Conns
		summary["otherConns"] = other
		if other+direct+proxy == t.Conns {
			// Otherwise part of the period was recorded without the split.
			summary["directConns"], summary["proxyConns"] = direct, proxy
		}
		out["routes"] = routeRows(t.classes, t.ProxyDown, t.ProxyUp, t.DirectDown, t.DirectUp)
	}
	if !updatedAt.IsZero() {
		out["dataUpdatedAt"] = updatedAt.UnixMilli()
	}
}

// routeKnown tells whether a row says anything about direct or proxy.
func routeKnown(egress string, proxy bool) bool { return proxy || egress == "DIRECT" }

// MergeRoute folds the route of one more observation into a row. A row that was
// reached both directly and through a proxy is mixed. Blocked and undetermined
// traffic says nothing about the route, so a known one replaces it.
func MergeRoute(egress *string, proxy, mixed *bool, addEgress string, addProxy, addMixed bool) {
	switch {
	case !routeKnown(addEgress, addProxy):
		if *egress == "" {
			*egress = addEgress
		}
	case !routeKnown(*egress, *proxy):
		*proxy, *mixed = addProxy, addMixed
		if addEgress != "" {
			*egress = addEgress
		}
	default:
		if addMixed || *proxy != addProxy {
			*proxy, *mixed = true, true
		}
		if *egress == "" {
			*egress = addEgress
		}
	}
}

// observeRoute is MergeRoute for a live sample: while the route stays the same,
// the row names the exit used last.
func observeRoute(egress *string, proxy, mixed *bool, addEgress string, addProxy bool) {
	MergeRoute(egress, proxy, mixed, addEgress, addProxy, false)
	if !*mixed && routeKnown(addEgress, addProxy) {
		*egress = addEgress
	}
}
