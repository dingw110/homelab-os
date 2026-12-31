package main

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

type carrier struct {
	Technology string            `json:"technology,omitempty"`
	CA         bool              `json:"ca,omitempty"`
	Signal     map[string]string `json:"signal"`
}

type modemStatus struct {
	Manufacturer string              `json:"manufacturer,omitempty"`
	Name         string              `json:"name,omitempty"`
	Revision     string              `json:"revision,omitempty"`
	IMEITail     string              `json:"imeiTail,omitempty"`
	Temperature  *float64            `json:"temperature,omitempty"`
	Carriers     []carrier           `json:"carriers"`
	Bands        map[string][]string `json:"bands"`
	Prefer       []string            `json:"prefer"`
	Running      *bool               `json:"running"`
	RX           *uint64             `json:"rx"`
	TX           *uint64             `json:"tx"`
	Failed       []string            `json:"failed"`
}

var metricKey = regexp.MustCompile(`(?i)^(?:(LTE|NR5G-NSA|NR5G-SA|NR5G|NR|NSA|SA|5G|4G)[ _-]+)?(network_mode|band|(?:SS-)?(?:rsrp|rsrq|sinr)|rssi)( \(CA\))?$`)
var metricValue = regexp.MustCompile(`^[a-zA-Z0-9 .,/()+_-]{1,80}$`)
var longIdentifier = regexp.MustCompile(`[0-9]{11,}`)
var bandID = regexp.MustCompile(`^[0-9]{1,4}$`)

// safeReading accepts short printable values that cannot hold an IMEI, IMSI or ICCID.
func safeReading(value string) bool {
	return metricValue.MatchString(value) && !longIdentifier.MatchString(value)
}

func readModem(section string, run localCommand) *modemStatus {
	m := &modemStatus{Carriers: []carrier{}, Bands: map[string][]string{}}
	for _, op := range []struct {
		name   string
		decode func([]byte) bool
	}{
		{"cell_info", m.decodeCells},
		{"base_info", m.decodeBase},
		{"sim_info", m.decodeSIM},
		{"get_lockband", m.decodeBands},
		{"get_network_prefer", m.decodePrefer},
		{"get_stats", m.decodeStats},
		{"dial_status", m.decodeDial},
	} {
		b, e := callQModem(run, section, op.name)
		if e != nil || !op.decode(b) {
			m.Failed = append(m.Failed, op.name)
		}
	}
	return m
}

func (m *modemStatus) decodeCells(b []byte) bool {
	var v struct {
		Info []struct {
			Key   string
			Value json.RawMessage
		} `json:"modem_info"`
	}
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	// A repeated metric starts another carrier even when qmodem omits its RAT.
	type groupState struct {
		seen   map[string]bool
		signal map[string]string
	}
	latest := map[string]*groupState{}
	initial := len(m.Carriers)
	for _, item := range v.Info {
		parts := metricKey.FindStringSubmatch(item.Key)
		if parts == nil {
			continue
		}
		tech, key := strings.ToUpper(parts[1]), strings.ToUpper(parts[2])
		group := tech + parts[3]
		state := latest[group]
		if state == nil || state.seen[key] {
			state = &groupState{seen: map[string]bool{}}
			latest[group] = state
		}
		// Placeholders still delimit carriers, but never become readings.
		state.seen[key] = true
		value := strings.Trim(string(item.Value), `"`)
		if value == "null" || value == "-" || !safeReading(value) {
			continue
		}
		if state.signal == nil {
			state.signal = map[string]string{}
			m.Carriers = append(m.Carriers, carrier{Technology: tech, CA: parts[3] != "", Signal: state.signal})
		}
		state.signal[key] = value
	}
	return len(m.Carriers) > initial
}

func (m *modemStatus) decodeBands(b []byte) bool {
	var v struct {
		Lock map[string]struct {
			Bands []string `json:"lock_band"`
		} `json:"lockband"`
	}
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	for _, k := range []string{"UMTS", "LTE", "NR", "NR_NSA"} {
		if l, ok := v.Lock[k]; ok && l.Bands != nil {
			m.Bands[k] = []string{}
			for _, id := range l.Bands {
				if bandID.MatchString(id) {
					m.Bands[k] = append(m.Bands[k], id)
				}
			}
		}
	}
	return len(m.Bands) > 0
}

func (m *modemStatus) decodePrefer(b []byte) bool {
	var v struct {
		Prefer map[string]json.RawMessage `json:"network_prefer"`
	}
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	for _, k := range []string{"3G", "4G", "5G"} {
		if strings.Trim(string(v.Prefer[k]), `"`) == "1" {
			m.Prefer = append(m.Prefer, k)
		}
	}
	return v.Prefer != nil
}

func (m *modemStatus) decodeStats(b []byte) bool {
	var v struct {
		Available bool
		Rx        *uint64 `json:"total_rx_bytes"`
		Tx        *uint64 `json:"total_tx_bytes"`
	}
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	if !v.Available {
		return false
	}
	m.RX = v.Rx
	m.TX = v.Tx
	return m.RX != nil || m.TX != nil
}

func (m *modemStatus) decodeDial(b []byte) bool {
	var v struct{ Running json.RawMessage }
	if json.Unmarshal(b, &v) != nil {
		return false
	}
	running, e := strconv.ParseBool(strings.Trim(string(v.Running), "\""))
	if e != nil {
		return false
	}
	m.Running = &running
	return true
}
