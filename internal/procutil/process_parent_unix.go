//go:build !windows

package procutil

import "time"

// ProcessParent reads a live process's parent PID and the process's own start time.
func ProcessParent(pid int) (int, time.Time) {
	process, err := InspectProcess(pid)
	if err != nil || process.Zombie {
		return 0, time.Time{}
	}
	return process.PPID, process.StartedAt
}
