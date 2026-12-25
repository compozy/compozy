//go:build linux

package daemon

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// collectResidentMemory reads the current and the highest resident size of this process image.
// getrusage also counts the memory of the program that started this process.
func collectResidentMemory() (residentMemory, error) {
	memory := residentMemory{kind: runtimeMemoryResidentKindCurrent}
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return memory, fmt.Errorf("read /proc/self/status: %w", err)
	}
	for line := range strings.Lines(string(raw)) {
		name, value, _ := strings.Cut(line, ":")
		var target *uint64
		switch name {
		case "VmRSS":
			target = &memory.bytes
		case "VmHWM":
			target = &memory.peakBytes
		default:
			continue
		}
		// 54 bits keep the conversion from KiB to bytes in range.
		kib, err := strconv.ParseUint(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "kB")), 10, 54)
		if err != nil {
			return memory, fmt.Errorf("parse %s of /proc/self/status: %w", name, err)
		}
		*target = kib << 10
	}
	if memory.bytes == 0 {
		return memory, errors.New("parse /proc/self/status: expected the resident size")
	}
	// The kernel counts both values approximately.
	memory.peakBytes = max(memory.peakBytes, memory.bytes)
	return memory, nil
}
