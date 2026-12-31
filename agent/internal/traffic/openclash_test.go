package traffic

import (
	"homelab-agent/internal/config"
	"os"
	"testing"
	"time"
)

func TestOpenClashConnections(t *testing.T) {
	f, err := os.Open("../../testdata/openclash/mihomo-connections.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p, err := ReadConnections(f)
	if err != nil {
		t.Fatal(err)
	}
	s := buildLiveConnSummary(p, []DirectFlowEntry{{IsActive: true, TotalUp: 1}}, time.Now(), true, config.Default())
	if s.ProcessBytes != 429576421 || s.Connections != 11 || s.MihomoConnections != 10 {
		t.Fatal("unexpected byte or connection totals")
	}
	var chain, small bool
	for _, v := range s.Flows {
		chain = chain || v.Chain == "Exit-A → Node-A"
		small = small || v.Source == "gateway" && v.TotalBytes == 1
	}
	if !chain || !small {
		t.Fatalf("missing chain or small flow: chain=%t small=%t", chain, small)
	}
}
