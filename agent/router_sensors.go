package main

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var h5000Board = regexp.MustCompile(`(?i)\bh5000m\b`)

// deviceModel prefers site.json, then the OpenWrt board name, then the original N150.
func deviceModel(configured, boardFile string) string {
	switch strings.ToLower(strings.TrimSpace(configured)) {
	case "h5000m":
		return "h5000m"
	case "", "auto":
		if h5000Board.MatchString(readTrim(boardFile)) {
			return "h5000m"
		}
	}
	return "n150"
}

// h5000Sensors reads the CPU temperature and the fan level. The board has no tachometer.
// hwmon numbers change between boots, so entries are matched by their name file.
func h5000Sensors(root string) (cpu *float64, fan *int) {
	dirs, _ := filepath.Glob(filepath.Join(root, "hwmon", "hwmon*"))
	for _, dir := range dirs {
		switch readTrim(filepath.Join(dir, "name")) {
		case "cpu_thermal":
			if v, err := strconv.Atoi(readTrim(filepath.Join(dir, "temp1_input"))); err == nil && v > 0 && v <= 150000 {
				c := round1(float64(v) / 1000)
				cpu = &c
			}
		case "pwmfan":
			fan = levelPercent(filepath.Join(dir, "pwm1"), 255)
		}
	}
	if cpu == nil {
		cpu = readCPUTempCPtr(filepath.Join(root, "thermal", "thermal_zone0"))
		if cpu != nil && !(*cpu > 0 && *cpu <= 150) {
			cpu = nil
		}
	}
	if fan == nil {
		fan = coolingLevel(filepath.Join(root, "thermal"))
	}
	return
}

// coolingLevel covers kernels that expose only the cooling steps of the fan.
func coolingLevel(root string) *int {
	dirs, _ := filepath.Glob(filepath.Join(root, "cooling_device*"))
	for _, dir := range dirs {
		if kind := readTrim(filepath.Join(dir, "type")); kind != "pwm-fan" && kind != "pwmfan" {
			continue
		}
		if steps, err := strconv.Atoi(readTrim(filepath.Join(dir, "max_state"))); err == nil && steps > 0 {
			return levelPercent(filepath.Join(dir, "cur_state"), steps)
		}
	}
	return nil
}

func levelPercent(file string, full int) *int {
	v, err := strconv.Atoi(readTrim(file))
	if err != nil || v < 0 || v > full {
		return nil
	}
	pct := (100*v + full/2) / full
	return &pct
}
