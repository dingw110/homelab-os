package main

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
)

var imeiPattern = regexp.MustCompile(`^[0-9]{15}$`)

func callQModem(run localCommand, section, method string) ([]byte, error) {
	args, _ := json.Marshal(map[string]string{"config_section": section})
	return run("ubus", "call", "qmodem", method, string(args))
}

// qmodemFields reads both reply shapes of qmodem: flat keys and modem_info entries.
func qmodemFields(b []byte) (map[string]string, bool) {
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil || top == nil {
		return nil, false
	}
	fields := map[string]string{}
	add := func(key string, raw json.RawMessage) {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			text = string(raw)
		}
		fields[strings.ToLower(key)] = strings.TrimSpace(text)
	}
	if raw, ok := top["modem_info"]; ok {
		var entries []struct {
			Key   string
			Value json.RawMessage
		}
		if json.Unmarshal(raw, &entries) != nil {
			return nil, false
		}
		delete(top, "modem_info")
		for _, entry := range entries {
			add(entry.Key, entry.Value)
		}
	}
	for key, raw := range top {
		add(key, raw)
	}
	return fields, true
}

// decodeBase keeps the module identity and temperature, never the raw reply.
func (m *modemStatus) decodeBase(b []byte) bool {
	fields, ok := qmodemFields(b)
	if !ok {
		return false
	}
	for key, dst := range map[string]*string{"manufacturer": &m.Manufacturer, "name": &m.Name, "revision": &m.Revision} {
		if value := fields[key]; value != "-" && safeReading(value) {
			*dst = value
		}
	}
	raw := strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(fields["temperature"], "°C"), "℃"))
	if v, err := strconv.ParseFloat(raw, 64); err == nil && v >= -50 && v <= 150 {
		m.Temperature = &v
	}
	return true
}

// decodeSIM keeps only the last four IMEI digits for the masked label.
func (m *modemStatus) decodeSIM(b []byte) bool {
	fields, ok := qmodemFields(b)
	if imei := fields["imei"]; imeiPattern.MatchString(imei) {
		m.IMEITail = imei[len(imei)-4:]
	}
	return ok
}

// handleModemIMEI reads the full IMEI on demand. It is never stored or logged, and
// unlike other reads it stays closed while the console runs without a password.
func (h devicesRoutes) handleModemIMEI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	if dec, ok := auth.DecisionFromContext(r.Context()); !ok || !dec.Authenticated || !dec.AuthEnabled {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "authentication required")
		return
	}
	modem := h.a.siteConfig().Modem
	if modem == nil {
		writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, "modem not configured")
		return
	}
	b, err := callQModem(commandWithin(r.Context(), 8*time.Second), modem.Section, "sim_info")
	fields, _ := qmodemFields(b)
	if imei := fields["imei"]; err == nil && imeiPattern.MatchString(imei) {
		writeJSON(w, map[string]string{"imei": imei})
		return
	}
	writeAPIError(w, http.StatusServiceUnavailable, httpx.CodeServiceUnavailable, "imei unavailable")
}
