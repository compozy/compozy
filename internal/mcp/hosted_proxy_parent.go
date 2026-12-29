package mcp

import (
	"os"
	"time"

	"github.com/compozy/compozy/internal/procutil"
)

type hostedProxyParent struct {
	pid       int
	startedAt time.Time
}

// inspectHostedProxyParent identifies the process that launched the authenticated proxy.
func inspectHostedProxyParent(pid int) hostedProxyParent {
	ppid, start := procutil.ProcessParent(pid)
	if ppid <= 1 || ppid == os.Getpid() || start.IsZero() {
		return hostedProxyParent{}
	}
	_, parentStart := procutil.ProcessParent(ppid)
	if parentStart.IsZero() || parentStart.After(start) {
		return hostedProxyParent{}
	}
	return hostedProxyParent{pid: ppid, startedAt: parentStart}
}

func (p hostedProxyParent) matches(other hostedProxyParent) bool {
	return p.pid != 0 && p.pid == other.pid && p.startedAt.Equal(other.startedAt)
}
