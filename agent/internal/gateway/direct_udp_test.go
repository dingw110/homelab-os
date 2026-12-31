package gateway

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	udpClient = "192.0.2.50"
	udpWAN    = "203.0.113.9"
)

// udpLine is one replied conntrack entry; natDst is where the server sends its answers.
func udpLine(dst, natDst string, sport, up, down int) string {
	return fmt.Sprintf("ipv4 2 udp 17 50 src=%s dst=%s sport=%d dport=443 packets=1 bytes=%d src=%s dst=%s sport=443 dport=%d packets=1 bytes=%d [ASSURED] mark=0 zone=0 use=2\n",
		udpClient, dst, sport, up, dst, natDst, sport, down)
}

type udpFixture struct {
	t       *testing.T
	tracker *DirectGatewayTracker
	now     time.Time
}

// newUDPFixture has no client list, as on an OpenClash router: any device may or
// may not go through the core.
func newUDPFixture(t *testing.T) *udpFixture {
	dir := t.TempDir()
	tr := NewDirectGatewayTracker()
	tr.NikkiConfigPath = filepath.Join(dir, "missing")
	tr.DNSLogPath = filepath.Join(dir, "dns")
	tr.ConntrackPath = filepath.Join(dir, "conntrack")
	f := &udpFixture{t: t, tracker: tr, now: time.Now()}
	f.poll("")
	return f
}

func (f *udpFixture) poll(table string, sessions ...uint16) []DirectFlowEntry {
	f.t.Helper()
	if err := os.WriteFile(f.tracker.ConntrackPath, []byte(table), 0o600); err != nil {
		f.t.Fatal(err)
	}
	tuples := map[DirectFlowKey]struct{}{}
	for _, port := range sessions {
		tuples[DirectFlowKey{Proto: 17, Src: netip.MustParseAddr(udpClient), Sport: port}] = struct{}{}
	}
	f.now = f.now.Add(2 * time.Second)
	return f.tracker.PollDirectFlows(map[string]string{udpClient: "02:00:00:00:00:50"}, tuples, f.now)
}

func TestUDPSessionOwnsEveryDestination(t *testing.T) {
	f := newUDPFixture(t)
	first := udpLine("198.51.100.1", udpClient, 5000, 10, 100)
	if got := f.poll(first, 5000); len(got) != 0 {
		t.Fatalf("session listed by the core: %+v", got)
	}
	// Further destinations of the same socket belong to the session, also in
	// the grace period after the core dropped it.
	second := first + udpLine("198.51.100.2", udpClient, 5000, 10, 100)
	if got := f.poll(second, 5000); len(got) != 0 {
		t.Fatalf("second destination: %+v", got)
	}
	third := second + udpLine("198.51.100.3", udpClient, 5000, 10, 100)
	for range 3 {
		if got := f.poll(third); len(got) != 0 {
			t.Fatalf("grace period: %+v", got)
		}
	}
	f.now = f.now.Add(udpSessionGrace)
	if got := f.poll(third); len(got) != 0 {
		t.Fatalf("known flows changed sides: %+v", got)
	}
	// A new destination long after the session is no longer covered.
	late := third + udpLine("198.51.100.4", udpClient, 5000, 10, 100)
	f.poll(late)
	if got := f.poll(late); len(got) != 1 || !got[0].Undetermined || got[0].DestinationIP != "198.51.100.4" {
		t.Fatalf("after the grace period: %+v", got)
	}
}

func TestUDPNeedsProofOfBypass(t *testing.T) {
	f := newUDPFixture(t)
	table := udpLine("198.51.100.1", udpWAN, 6000, 10, 100) + // translated by the kernel
		udpLine("198.51.100.2", udpClient, 6001, 20, 200) + // no proof
		udpLine("198.51.100.3", "198.18.0.1", 6002, 30, 300) // sent into the TUN device
	got := f.poll(table)
	if len(got) != 1 || got[0].Undetermined || got[0].DeltaDown != 100 || !got[0].IsNew {
		t.Fatalf("first poll: %+v", got)
	}
	flows := map[string]DirectFlowEntry{}
	for _, e := range f.poll(table) {
		flows[e.DestinationIP] = e
	}
	if e := flows["198.51.100.1"]; e.Undetermined || e.DeltaDown != 0 {
		t.Errorf("translated: %+v", e)
	}
	for ip, down := range map[string]uint64{"198.51.100.2": 200, "198.51.100.3": 300} {
		if e := flows[ip]; !e.Undetermined || !e.IsNew || e.DeltaDown != down {
			t.Errorf("%s must be reported once, complete and undetermined: %+v", ip, e)
		}
	}
	for _, e := range f.poll(table) {
		if e.IsNew || e.DeltaDown != 0 {
			t.Errorf("counted twice: %+v", e)
		}
	}
}

func TestUDPSessionListedOnePollLate(t *testing.T) {
	f := newUDPFixture(t)
	table := udpLine("198.51.100.1", udpClient, 7000, 10, 100)
	if got := f.poll(table); len(got) != 0 {
		t.Fatalf("reported before the core could list it: %+v", got)
	}
	if got := f.poll(table, 7000); len(got) != 0 {
		t.Fatalf("counted twice: %+v", got)
	}
}

func TestUDPOfListedBypassClientIsConfirmed(t *testing.T) {
	f := newUDPFixture(t)
	cfg := "config lan_access_control\n\toption enabled '1'\n\tlist mac '02:00:00:00:00:50'\n\toption proxy '0'\n"
	f.tracker.NikkiConfigPath = filepath.Join(t.TempDir(), "nikki")
	if err := os.WriteFile(f.tracker.NikkiConfigPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	f.tracker.LastNikkiCheck = time.Time{}
	f.poll("")
	got := f.poll(udpLine("198.51.100.1", udpClient, 8000, 10, 100))
	if len(got) != 1 || got[0].Undetermined {
		t.Fatalf("%+v", got)
	}
}

func TestUDPNATAndRedirectOwnership(t *testing.T) {
	f := newUDPFixture(t)
	f.tracker.selfAddrs[netip.MustParseAddr(udpWAN)] = struct{}{}
	const dst = "198.51.100.1"
	redirect := func(addr string, port int) string {
		return strings.Replace(udpLine(dst, udpWAN, port, 10, 100), "src="+dst, "src="+addr, 1)
	}
	table := udpLine(dst, udpWAN, 5000, 20, 200) + redirect(udpWAN, 5001) + redirect("127.0.0.1", 5002) + redirect("198.51.100.2", 5003)
	if got := f.poll(table, 5000); len(got) != 0 {
		t.Fatalf("unexpected bypass: %+v", got)
	}
	got := f.poll(table)
	if len(got) != 2 || !got[0].Undetermined || got[0].DeltaDown != 200 || got[0].DeltaUp != 20 ||
		!got[1].Undetermined || got[1].DeltaDown != 100 {
		t.Fatalf("expected only shared-port NAT and unknown translation as undetermined: %+v", got)
	}
}
