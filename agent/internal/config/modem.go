package config

import "regexp"

type ModemConfig struct {
	Backend string `json:"backend"`
	Section string `json:"section"`
}

var modemSection = regexp.MustCompile(`^[a-zA-Z0-9_]{1,64}$`)

func (m ModemConfig) InvalidField() string {
	if m.Backend != "qmodem" {
		return "modem.backend"
	}
	if !modemSection.MatchString(m.Section) {
		return "modem.section"
	}
	return ""
}
