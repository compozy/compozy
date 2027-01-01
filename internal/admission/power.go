package admission

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// OnBattery returns nil when the host does not report a power source.
func OnBattery(ctx context.Context) *bool {
	switch runtime.GOOS {
	case "darwin":
		probe, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		defer cancel()
		out, err := exec.CommandContext(probe, "/usr/bin/pmset", "-g", "batt").Output()
		if err != nil {
			return nil
		}
		line, _, _ := strings.Cut(string(out), "\n")
		if strings.Contains(line, "'AC Power'") {
			return new(false)
		}
		if strings.Contains(line, "'Battery Power'") {
			return new(true)
		}
	case "linux":
		return linuxBattery()
	case "windows":
		return windowsBattery()
	}
	return nil
}

func linuxBattery() *bool {
	devices, err := os.ReadDir("/sys/class/power_supply")
	if err != nil {
		return nil
	}
	var battery *bool
	for _, device := range devices {
		root := filepath.Join("/sys/class/power_supply", device.Name())
		kind, err := os.ReadFile(filepath.Join(root, "type"))
		if err != nil || strings.TrimSpace(string(kind)) != "Battery" {
			continue
		}
		if scope, err := os.ReadFile(
			filepath.Join(root, "scope"),
		); err == nil &&
			strings.TrimSpace(string(scope)) == "Device" {
			continue
		}
		status, err := os.ReadFile(filepath.Join(root, "status"))
		if err != nil {
			continue
		}
		switch strings.TrimSpace(string(status)) {
		case "Discharging":
			return new(true)
		case "Charging", "Full", "Not charging":
			battery = new(false)
		}
	}
	return battery
}
