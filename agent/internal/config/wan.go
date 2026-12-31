package config

func (s *SiteConfig) WANName() string {
	if s == nil || s.WANInterface == "" {
		return "wan"
	}
	return s.WANInterface
}

func (s *SiteConfig) MatchesWAN6(name string) bool {
	return s.WAN6Priority(name) > 0
}

// WAN6Priority returns zero for unrelated interfaces. Higher values win.
func (s *SiteConfig) WAN6Priority(name string) int {
	if s != nil && s.WAN6Interface != "" {
		if name == s.WAN6Interface {
			return 4
		}
		return 0
	}
	wan := s.WANName()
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
