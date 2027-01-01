package admission

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type powerSample struct {
	mu      sync.Mutex
	expires time.Time
	battery *bool
}

var hostPower powerSample

func (p *powerSample) read(ctx context.Context, sample func(context.Context) *bool) *bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !time.Now().Before(p.expires) {
		if ctx.Err() != nil {
			return nil
		}
		p.battery = sample(ctx)
		if ctx.Err() == nil {
			p.expires = time.Now().Add(5 * time.Second)
		}
	}
	if p.battery == nil {
		return nil
	}
	return new(*p.battery)
}

// OnBattery returns nil when the host does not report a power source.
func OnBattery(ctx context.Context) *bool {
	return hostPower.read(ctx, samplePower)
}

func samplePower(ctx context.Context) *bool {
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
	const powerSupply = "/sys/class/power_supply"
	devices, err := os.ReadDir(powerSupply)
	if err != nil {
		return nil
	}
	var battery *bool
	for _, device := range devices {
		root := filepath.Join(powerSupply, device.Name())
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
