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
	matches := func(s *SiteConfig, name string) bool { return s.WAN6Priority(s.WANName(), name) > 0 }
	for _, raw := range []string{`{}`, `{"wanInterface":"","wan6Interface":""}`} {
		s, err := load(raw)
		if err != nil || !s.AutoWAN() || s.WANName() != "wan" || !matches(s, "wan6") || !matches(s, "wan_6") || matches(s, "wanv6") {
			t.Fatal(raw, err)
		}
	}
	if s, err := load(`{"wanInterface":"wan"}`); err != nil || s.AutoWAN() {
		t.Fatal("an explicit wan must not be treated as unset", err)
	}
	s, err := load(`{"wanInterface":" USB "}`)
	if err != nil || s.AutoWAN() || !matches(s, "USB6") || !matches(s, "USB_6") || matches(s, "wan6") {
		t.Fatal(s, err)
	}
	s, err = load(`{"wanInterface":"USB","wan6Interface":" USB_6.1-a "}`)
	if err != nil || s.WANName() != "USB" || !matches(s, "USB_6.1-a") || matches(s, "wan6") {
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
