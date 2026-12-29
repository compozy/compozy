//go:build darwin

package procutil

import (
	"fmt"
	"math"
	"os"
	"sync"

	"github.com/ebitengine/purego"
)

const (
	systemLibrary      = "/usr/lib/libSystem.B.dylib"
	processUsageFlavor = 4 // RUSAGE_INFO_V4
)

// processUsage has the layout of struct rusage_info_v4. sys/resource.h owns it.
type processUsage struct {
	_             [16]byte
	_             [7]uint64
	footprint     uint64 // ri_phys_footprint
	_             [20]uint64
	peakFootprint uint64 // ri_lifetime_max_phys_footprint
	_             [6]uint64
}

type processUsageReader func(pid, flavor int32, usage *processUsage) int32

var loadProcessUsageReader = sync.OnceValues(func() (processUsageReader, error) {
	library, err := purego.Dlopen(systemLibrary, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", systemLibrary, err)
	}
	address, err := purego.Dlsym(library, "proc_pid_rusage")
	if err != nil {
		return nil, fmt.Errorf("find proc_pid_rusage: %w", err)
	}
	var read processUsageReader
	purego.RegisterFunc(&read, address)
	return read, nil
})

// ProcessFootprint reads the current and peak physical footprint that Activity Monitor reports.
func ProcessFootprint() (current, peak uint64, err error) {
	read, err := loadProcessUsageReader()
	if err != nil {
		return 0, 0, err
	}
	pid := os.Getpid()
	if pid < 1 || pid > math.MaxInt32 {
		return 0, 0, fmt.Errorf("invalid process ID %d", pid)
	}
	var usage processUsage
	if status := read(int32(pid), processUsageFlavor, &usage); status != 0 {
		return 0, 0, fmt.Errorf("read process resource usage: status %d", status)
	}
	return usage.footprint, max(usage.peakFootprint, usage.footprint), nil
}
