package config

// AutoWAN reports that no uplink is configured, so the active default route decides.
func (s *SiteConfig) AutoWAN() bool {
	return s == nil || s.WANInterface == ""
}

// WANName is the configured uplink, or the OpenWrt convention when none is set.
func (s *SiteConfig) WANName() string {
	if s.AutoWAN() {
		return "wan"
	}
	return s.WANInterface
}

// WAN6Priority ranks name as the IPv6 sibling of the uplink wan.
// It returns zero for unrelated interfaces. Higher values win.
func (s *SiteConfig) WAN6Priority(wan, name string) int {
	if s != nil && s.WAN6Interface != "" {
		if name == s.WAN6Interface {
			return 4
		}
		return 0
	}
	switch name {
	case wan + "6":
		return 3
	case wan + "_6":
		if wan == "wan" {
			return 3 // Preserve the default prefix tie-break.
		}
		return 2
	case wan + "v6":
		if wan != "wan" {
			return 1
		}
	}
	return 0
}
