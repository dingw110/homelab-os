package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestWANInterfaces(t *testing.T) {
	path := filepath.Join(t.TempDir(), "site.json")
	load := func(raw string) (*SiteConfig, error) {
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		return LoadFromFile(path)
	}
	for _, raw := range []string{`{}`, `{"wanInterface":"","wan6Interface":""}`} {
		s, err := load(raw)
		if err != nil || s.WANInterface != "wan" || !s.MatchesWAN6("wan6") || !s.MatchesWAN6("wan_6") || s.MatchesWAN6("wanv6") {
			t.Fatal(raw, err)
		}
	}
	s, err := load(`{"wanInterface":" USB "}`)
	if err != nil || !s.MatchesWAN6("USB6") || !s.MatchesWAN6("USB_6") || s.MatchesWAN6("wan6") {
		t.Fatal(s, err)
	}
	s, err = load(`{"wanInterface":"USB","wan6Interface":" USB_6.1-a "}`)
	if err != nil || s.WANName() != "USB" || !s.MatchesWAN6("USB_6.1-a") || s.MatchesWAN6("wan6") {
		t.Fatal(err)
	}
	for _, field := range []string{"wanInterface", "wan6Interface"} {
		for _, bad := range []string{"USB;id", "$(id)", "USB\nid", "a/b", "-a", "1234567890123456"} {
			if _, err := load(fmt.Sprintf(`{%q:%q}`, field, bad)); err == nil {
				t.Errorf("accepted %s = %q", field, bad)
			}
		}
	}
}

func TestWANInterfaceInvalidConfig(t *testing.T) {
	for _, field := range []string{"wanInterface", "wan6Interface"} {
		dir := t.TempDir()
		bad := "bad\nname"
		if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(fmt.Sprintf(`{%q:%q}`, field, bad)), 0600); err != nil {
			t.Fatal(err)
		}
		cfg := Load(dir)
		if !cfg.Corrupt || cfg.CorruptReason != fmt.Sprintf("invalid %s %q", field, bad) {
			t.Errorf("%s: corrupt=%v reason=%q", field, cfg.Corrupt, cfg.CorruptReason)
		}
	}
}
