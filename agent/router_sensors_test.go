package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestH5000Sensors(t *testing.T) {
	root := t.TempDir()
	put := func(name, value string) {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(value+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("model", "Hiveton H5000M")
	for key, want := range map[string]string{"": "h5000m", "auto": "h5000m", "n150": "n150", "unknown": "n150"} {
		if deviceModel(key, filepath.Join(root, "model")) != want {
			t.Fatal(key)
		}
	}
	if deviceModel("", "") != "n150" || deviceModel("h5000m", "") != "h5000m" {
		t.Fatal("missing board")
	}
	put("hwmon/hwmon0/name", "mdio_bus:01")
	put("hwmon/hwmon0/temp1_input", "72000")
	put("hwmon/hwmon3/name", "pwmfan")
	put("hwmon/hwmon3/pwm1", "256")
	if c, p := h5000Sensors(root); c != nil || p != nil {
		t.Fatal("invalid sensors")
	}
	put("thermal/thermal_zone0/type", "cpu-thermal")
	put("thermal/thermal_zone0/temp", "50000")
	put("hwmon/hwmon3/pwm1", "0")
	if c, p := h5000Sensors(root); c == nil || *c != 50 || p == nil || *p != 0 {
		t.Fatal("fallback or zero")
	}
	put("hwmon/hwmon7/name", "cpu_thermal")
	put("hwmon/hwmon7/temp1_input", "41700")
	put("hwmon/hwmon3/pwm1", "128")
	if c, p := h5000Sensors(root); c == nil || *c != 41.7 || p == nil || *p != 50 {
		t.Fatal("named sensors")
	}
	// Without a duty reading only the fan's own cooling device counts.
	if err := os.Remove(filepath.Join(root, "hwmon/hwmon3/pwm1")); err != nil {
		t.Fatal(err)
	}
	put("thermal/cooling_device0/type", "cpufreq-cpu0")
	put("thermal/cooling_device0/cur_state", "3")
	put("thermal/cooling_device0/max_state", "3")
	if _, p := h5000Sensors(root); p != nil {
		t.Fatal("cpufreq taken for a fan")
	}
	put("thermal/cooling_device1/type", "pwm-fan")
	put("thermal/cooling_device1/cur_state", "6")
	put("thermal/cooling_device1/max_state", "24")
	if _, p := h5000Sensors(root); p == nil || *p != 25 {
		t.Fatal("cooling level")
	}
}

func TestBaseTemperature(t *testing.T) {
	for _, raw := range []string{"null", `"NaN"`, `"-"`, "999", "0", "45.5"} {
		var m modemStatus
		if !m.decodeBase([]byte(`{"temperature":`+raw+`,"imei":"000000000000000"}`)) || (m.Temperature != nil) != (raw == "0" || raw == "45.5") {
			t.Fatal(raw)
		}
	}
}
