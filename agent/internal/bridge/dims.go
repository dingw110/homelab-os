package bridge

import (
	"sort"

	"homelab-agent/internal/store"
	"homelab-agent/internal/traffic"
)

// networkSums holds what the per-device rows cannot restore: complete sums per
// route class, rule and exit.
type networkSums struct {
	classes traffic.ClassStats
	rules   map[string]*traffic.RuleBucketStat
	proxies map[string]*traffic.ProxyBucketStat
}

func routeBits(egress string, proxy, mixed bool) int {
	switch {
	case mixed:
		return store.RouteBitDirect | store.RouteBitProxy
	case proxy:
		return store.RouteBitProxy
	case egress == "DIRECT":
		return store.RouteBitDirect
	}
	return 0
}

// dimRows returns nothing for a period recorded without route classes: a reader
// takes the presence of rows as a sign that the sums are complete.
func (s networkSums) dimRows(granularity int, ts int64) []store.TrafficDimRow {
	if len(s.classes) == 0 {
		return nil
	}
	out := make([]store.TrafficDimRow, 0, len(s.classes)+len(s.rules)+len(s.proxies))
	add := func(row store.TrafficDimRow) {
		row.Granularity, row.Ts = granularity, ts
		out = append(out, row)
	}
	for class, v := range s.classes {
		add(store.TrafficDimRow{Dim: store.DimClass, Key: class, DownBytes: v.Down, UpBytes: v.Up, Conns: v.Conns})
	}
	for rule, v := range s.rules {
		add(store.TrafficDimRow{Dim: store.DimRule, Key: rule, Egress: v.Egress, Route: routeBits(v.Egress, v.IsProxy, v.Mixed), DownBytes: v.Down, UpBytes: v.Up, Conns: v.Conns})
	}
	for egress, v := range s.proxies {
		add(store.TrafficDimRow{Dim: store.DimProxy, Key: egress, Detail: v.Chain, Route: routeBits(egress, v.IsProxy, false), DownBytes: v.Down, UpBytes: v.Up, Conns: v.Conns})
	}
	return out
}

func minuteDims(bk *traffic.TrafficMinuteBucket) []store.TrafficDimRow {
	return networkSums{bk.Classes, bk.Rules, bk.Proxies}.dimRows(store.GranularityMinute, bk.MinuteUnix)
}

func groupDims(rows []store.TrafficDimRow) map[int64]networkSums {
	out := make(map[int64]networkSums)
	for _, r := range rows {
		s, ok := out[r.Ts]
		if !ok {
			s = networkSums{traffic.ClassStats{}, map[string]*traffic.RuleBucketStat{}, map[string]*traffic.ProxyBucketStat{}}
			out[r.Ts] = s
		}
		proxy := r.Route&store.RouteBitProxy != 0
		switch r.Dim {
		case store.DimClass:
			s.classes[r.Key] = traffic.ByteCounter{Down: r.DownBytes, Up: r.UpBytes, Conns: r.Conns}
		case store.DimRule:
			s.rules[r.Key] = &traffic.RuleBucketStat{Down: r.DownBytes, Up: r.UpBytes, Conns: r.Conns, Egress: r.Egress, IsProxy: proxy, Mixed: proxy && r.Route&store.RouteBitDirect != 0}
		case store.DimProxy:
			s.proxies[r.Key] = &traffic.ProxyBucketStat{Down: r.DownBytes, Up: r.UpBytes, Conns: r.Conns, IsProxy: proxy, Chain: r.Detail}
		}
	}
	return out
}

func countryRows(granularity int, ts int64, countries traffic.CountryStats) []store.CountryTrafficRow {
	out := make([]store.CountryTrafficRow, 0, len(countries))
	for cc, cs := range countries {
		if cc == "" {
			continue
		}
		out = append(out, store.CountryTrafficRow{
			Granularity: granularity,
			Ts:          ts,
			Country:     cc,
			DirectBytes: cs.Direct,
			ProxyBytes:  cs.Proxy,
			DownBytes:   cs.Down,
			UpBytes:     cs.Up,
			Conns:       uint32(cs.Conns),
			DirectConns: uint32(cs.DirectConns),
			ProxyConns:  uint32(cs.ProxyConns),
		})
	}
	return out
}

func addCountryRow(dst *traffic.CountryStats, g store.CountryTrafficRow) {
	if g.Country == "" {
		return
	}
	if *dst == nil {
		*dst = make(traffic.CountryStats, 8)
	}
	cs := (*dst)[g.Country]
	cs.Direct += g.DirectBytes
	cs.Proxy += g.ProxyBytes
	cs.Down += g.DownBytes
	cs.Up += g.UpBytes
	cs.Conns += uint64(g.Conns)
	cs.DirectConns += uint64(g.DirectConns)
	cs.ProxyConns += uint64(g.ProxyConns)
	(*dst)[g.Country] = cs
}

// addNetworkSums completes hours built from per-device rows with regions and the
// network-wide sums. Hours are returned newest first.
func addNetworkSums(hours []*traffic.HourlyTrafficRollup, countries []store.CountryTrafficRow, dims []store.TrafficDimRow) []*traffic.HourlyTrafficRollup {
	byHour := make(map[int64]*traffic.HourlyTrafficRollup, len(hours))
	for _, hr := range hours {
		byHour[hr.HourUnix] = hr
	}
	hourAt := func(ts int64) *traffic.HourlyTrafficRollup {
		hr := byHour[ts]
		if hr == nil {
			hr = &traffic.HourlyTrafficRollup{HourUnix: ts, Clients: make(map[string]traffic.HourlyClientRollup)}
			byHour[ts] = hr
			hours = append(hours, hr)
		}
		return hr
	}
	for _, g := range countries {
		addCountryRow(&hourAt(g.Ts).Countries, g)
	}
	for ts, s := range groupDims(dims) {
		hr := hourAt(ts)
		hr.Classes = s.classes
		// An hour that was partly recorded by an older version keeps the
		// rankings derived from its device rows.
		if hr.RestoreClassTotals() {
			hr.Rules, hr.Proxies = s.rules, s.proxies
		}
	}
	sort.Slice(hours, func(i, j int) bool { return hours[i].HourUnix > hours[j].HourUnix })
	return hours
}
