//go:build darwin

package hostmodel

import (
	"context"
	"os/exec"
	"syscall"
	"time"
)

func detect(ctx context.Context) Model {
	cmd := exec.CommandContext(ctx, "/usr/sbin/system_profiler", "SPHardwareDataType", "-json")
	cmd.WaitDelay = 100 * time.Millisecond
	if data, err := cmd.Output(); err == nil {
		if model := parseProfiler(data); model.Name != "" {
			return model
		}
	}
	if ctx.Err() != nil {
		return Model{}
	}
	id, err := syscall.Sysctl("hw.model")
	if err != nil {
		return Model{}
	}
	return parseMacID([]byte(id))
}
