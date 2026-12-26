package daemon

import (
	"fmt"
	"time"

	"golang.org/x/sys/windows"
)

func daemonCPUTime() (time.Duration, error) {
	var create, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &create, &exit, &kernel, &user); err != nil {
		return 0, fmt.Errorf("daemon: read process CPU time: %w", err)
	}
	ticks := func(t windows.Filetime) uint64 { return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime) }
	return time.Duration(ticks(kernel)+ticks(user)) * 100 * time.Nanosecond, nil
}
