//go:build linux

package daemon

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

func collectResidentMemory() (residentMemory, error) {
	memory := residentMemory{kind: runtimeMemoryResidentKindCurrent}
	raw, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return memory, fmt.Errorf("read /proc/self/statm: %w", err)
	}
	fields := strings.Fields(string(raw))
	if len(fields) < 2 {
		return memory, fmt.Errorf("parse /proc/self/statm: expected resident page count")
	}
	residentPages, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return memory, fmt.Errorf("parse /proc/self/statm resident pages: %w", err)
	}
	pageSize := os.Getpagesize()
	if pageSize <= 0 {
		return memory, fmt.Errorf(
			"get system page size: expected positive byte count, got %d",
			pageSize,
		)
	}
	pageSizeBytes := uint64(pageSize)
	if residentPages > math.MaxUint64/pageSizeBytes {
		return memory, fmt.Errorf(
			"calculate resident memory: %d pages of %d bytes overflow uint64",
			residentPages,
			pageSizeBytes,
		)
	}
	var usage unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &usage); err != nil {
		return memory, fmt.Errorf("get process resource usage: %w", err)
	}
	memory.bytes = residentPages * pageSizeBytes
	// Linux reports the maximum in KiB. The kernel counts both values approximately.
	memory.peakBytes = max(uint64(max(usage.Maxrss, 0))<<10, memory.bytes)
	return memory, nil
}
