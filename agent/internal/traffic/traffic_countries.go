package traffic

import (
	"context"
	"io"
	"net/netip"
	"os"
	"strings"
	"time"

	mmdb "github.com/oschwald/maxminddb-golang/v2"
)

var (
	cgnatPrefix  = netip.MustParsePrefix("100.64.0.0/10")
	fakeIPPrefix = netip.MustParsePrefix("198.18.0.0/15")
)

func isPrivateOrSpecialAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}
	if addr.Is4() {
		b := addr.As4()
		if b[0] >= 240 || b[0] == 0 {
			return true
		}
		if cgnatPrefix.Contains(addr) || fakeIPPrefix.Contains(addr) {
			return true
		}
	}
	return false
}

func isPrivateOrSpecialIP(ipStr string) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(ipStr))
	if err != nil {
		return true
	}
	return isPrivateOrSpecialAddr(addr)
}

// Only aggregates are persisted. Direct/proxy and down/up byte totals plus observed
// new connections. No outbound DNS, remote geo service or reverse lookup.
type CountryStat struct {
	Direct uint64 `json:"direct"`
	Proxy  uint64 `json:"proxy"`
	Down   uint64 `json:"down,omitempty"`
	Up     uint64 `json:"up,omitempty"`
	Conns  uint64 `json:"conns"`
	// Conns by route. Rows stored before the split existed only have the sum.
	DirectConns uint64 `json:"directConns,omitempty"`
	ProxyConns  uint64 `json:"proxyConns,omitempty"`
}
type CountryStats map[string]CountryStat

// CountryLiveRate holds the smoothed live throughput and active connection count
// for one destination ISO-2 country code.
type CountryLiveRate struct {
	DownBps     float64 `json:"downBps"`
	UpBps       float64 `json:"upBps"`
	ActiveConns int     `json:"activeConns"`
}

func (s *CountryStats) add(code string, value CountryStat) {
	if code == "" {
		return
	}
	if *s == nil {
		*s = make(CountryStats)
	}
	v := (*s)[code]
	v.Direct += value.Direct
	v.Proxy += value.Proxy
	v.Down += value.Down
	v.Up += value.Up
	v.Conns += value.Conns
	v.DirectConns += value.DirectConns
	v.ProxyConns += value.ProxyConns
	(*s)[code] = v
}

func (s *CountryStats) merge(other CountryStats) {
	for code, value := range other {
		s.add(code, value)
	}
}

const (
	countryCacheSize    = 4096
	countryLookupBudget = 256
)

// Owned solely by the poll loop after publication. A bounded FIFO also caches
// misses. Once the lookup budget runs out, bytes remain unlocated this tick.
type countryResolver struct {
	lookup func(netip.Addr) string
	keys   [countryCacheSize]netip.Addr
	cache  map[netip.Addr]string
	next   int
	budget int
}

func (r *countryResolver) resolve(ip netip.Addr) string {
	ip = ip.Unmap()
	if r == nil || isPrivateOrSpecialAddr(ip) || ip.Zone() != "" {
		return ""
	}
	if c, ok := r.cache[ip]; ok {
		return c
	}
	if r.budget < 1 {
		return ""
	}
	r.budget--
	c := r.lookup(ip)
	if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' || c == "ZZ" || c == "XX" || c == "EU" || c == "AP" {
		c = ""
	}
	if r.cache == nil {
		r.cache = make(map[netip.Addr]string)
	}
	delete(r.cache, r.keys[r.next])
	r.keys[r.next] = ip
	r.next = (r.next + 1) % len(r.keys)
	r.cache[ip] = c
	return c
}

// lookupISO performs a concurrency-safe read-only GeoIP lookup without touching
// the poll-loop-owned FIFO cache or budget.
func (r *countryResolver) lookupISO(ip netip.Addr) string {
	ip = ip.Unmap()
	if r == nil || r.lookup == nil || isPrivateOrSpecialAddr(ip) || ip.Zone() != "" {
		return ""
	}
	c := r.lookup(ip)
	if len(c) != 2 || c[0] < 'A' || c[0] > 'Z' || c[1] < 'A' || c[1] > 'Z' || c == "ZZ" || c == "XX" || c == "EU" || c == "AP" {
		return ""
	}
	return c
}

// inferDomainCountry resolves a factual destination ISO-2 country code from an
// IP literal target, an explicit GeoIP(xx) rule, or unambiguous .cn / domestic
// / regional POP metadata.
func inferDomainCountry(host, rule string, r *countryResolver) string {
	trimmed := strings.Trim(strings.TrimSpace(host), "[]")
	if ip, err := netip.ParseAddr(trimmed); err == nil {
		if c := r.lookupISO(ip); c != "" {
			return c
		}
	} else if pfx, err := netip.ParsePrefix(trimmed); err == nil {
		if c := r.lookupISO(pfx.Addr()); c != "" {
			return c
		}
	}
	if strings.HasPrefix(rule, "GeoIP (") && strings.HasSuffix(rule, ")") {
		inner := strings.ToUpper(strings.TrimSpace(rule[len("GeoIP (") : len(rule)-1]))
		if len(inner) == 2 && inner[0] >= 'A' && inner[0] <= 'Z' && inner[1] >= 'A' && inner[1] <= 'Z' && inner != "ZZ" && inner != "XX" && inner != "EU" && inner != "AP" {
			return inner
		}
	}
	lh := strings.ToLower(strings.TrimSpace(host))
	if strings.HasSuffix(lh, ".cn") || rule == "DomainSuffix (cn)" || rule == "RuleSet (domestic_non_ip)" || strings.HasPrefix(rule, "RuleSet (cn_") {
		return "CN"
	}
	if strings.Contains(lh, ".hkhkg") && strings.HasSuffix(lh, ".icloud-content.com") {
		return "HK"
	}
	return ""
}

// serverAddr picks the address that tells where the destination server is. With
// fake-ip or remote DNS the core often has none. The address it dialled is the
// server only for DIRECT; for a proxied connection it is the node.
func serverAddr(conn LiveConnection, dst netip.Addr) netip.Addr {
	if dst.IsValid() && !isFakeIP(dst.Unmap()) {
		return dst
	}
	if class, _ := routeOf(conn.Chains); class != RouteClash {
		return netip.Addr{}
	}
	remote := strings.TrimSpace(conn.Metadata.RemoteDestination)
	if ap, err := netip.ParseAddrPort(remote); err == nil {
		return ap.Addr()
	}
	addr, _ := netip.ParseAddr(strings.Trim(remote, "[]"))
	return addr
}

// isFakeIP covers the usual IPv4 pool and the private range IPv6 pools are taken from.
func isFakeIP(addr netip.Addr) bool {
	return fakeIPPrefix.Contains(addr) || addr.Is6() && addr.IsPrivate()
}

func readCountryDB(path string) *countryResolver {
	// The router may replace or truncate its DB. Keep an independent bounded
	// snapshot so a subscription refresh cannot invalidate a live mapping.
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > 24<<20 {
		return nil
	}
	data := make([]byte, st.Size())
	if _, err = io.ReadFull(f, data); err != nil {
		return nil
	}
	db, err := mmdb.OpenBytes(data)
	if err != nil {
		return nil
	}
	return &countryResolver{lookup: func(ip netip.Addr) string {
		row := db.Lookup(ip)
		if !row.Found() || row.Err() != nil {
			return ""
		}
		var iso string
		if row.DecodePath(&iso, "country", "iso_code") == nil && iso != "" {
			return iso
		}
		if row.DecodePath(&iso, "registered_country", "iso_code") == nil && iso != "" {
			return iso
		}
		// Compact rule databases sometimes use just a two-letter string.
		if row.Decode(&iso) == nil {
			return iso
		}
		return ""
	}}
}

// countryDBPaths lists the country databases in order of preference: the one named
// in site.json, then the ones that the Nikki and OpenClash packages keep.
func (tc *Collector) countryDBPaths() []string {
	paths := []string{"/etc/nikki/run/Country.mmdb", "/etc/openclash/Country.mmdb"}
	if own := strings.TrimSpace(tc.siteConfig().CountryDB); own != "" {
		paths = append([]string{own}, paths...)
	}
	return paths
}

// refreshCountryDB loads the first usable database and returns the file in use.
// An unchanged file is not read again and a damaged one falls through to the next.
func (tc *Collector) refreshCountryDB(paths []string, last os.FileInfo) os.FileInfo {
	for _, path := range paths {
		st, err := os.Stat(path)
		if err != nil {
			continue
		}
		if last != nil && os.SameFile(st, last) && st.ModTime().Equal(last.ModTime()) && st.Size() == last.Size() {
			return last
		}
		if resolver := readCountryDB(path); resolver != nil {
			tc.countries.Store(resolver)
			return st
		}
	}
	return last
}

// Loading and retrying happen outside the telemetry, query and archive locks.
// A missing or malformed file must never stop normal traffic collection.
func (tc *Collector) WatchCountryDB(ctx context.Context) {
	var last os.FileInfo
	for {
		wait := 5 * time.Minute
		if last = tc.refreshCountryDB(tc.countryDBPaths(), last); last != nil {
			wait = time.Hour
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
