//go:build !darwin && !linux

package procutil

import (
	"context"
	"errors"
)

const processScanSupported = false

func scanProcesses(context.Context, bool, int) ([]ScannedProcess, bool, error) {
	return []ScannedProcess{}, false, nil
}

func scanProcessDescendants(ctx context.Context, _, _ []int) ([]ScannedProcess, bool, error) {
	return scanProcesses(ctx, false, 0)
}

func scanProcessGroup(ctx context.Context, pgid int) ([]ScannedProcess, bool, error) {
	return scanProcesses(ctx, true, pgid)
}

// ProcessOwnedByOtherUser cannot establish ownership on this platform.
func ProcessOwnedByOtherUser(int) bool { return false }

// WorkingDirectory cannot read another process on this platform.
func WorkingDirectory(int) (string, error) {
	return "", errors.New("process scanning unsupported")
}

func enrichProcesses(context.Context, []ScannedProcess) {}
func scanProcessIdentity(int) (ScannedProcess, error) {
	return ScannedProcess{}, errors.New("process scanning unsupported")
}
