//go:build !windows

package mcp

import (
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

func hostedProcessIdentity(pid int) (int, time.Time) {
	process, err := procutil.InspectProcess(pid)
	if err != nil || process.Zombie {
		return 0, time.Time{}
	}
	return process.PPID, process.StartedAt
}
