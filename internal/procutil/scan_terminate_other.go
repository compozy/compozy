//go:build !darwin && !linux

package procutil

import (
	"context"
	"errors"
	"syscall"
	"time"
)

type ProcessTermination struct {
	Outcome string
	Err     error
}

func TerminateScannedProcesses(
	_ context.Context,
	targets []ScannedTermination,
	_ time.Duration,
) []ProcessTermination {
	results := make([]ProcessTermination, len(targets))
	for i := range results {
		results[i] = ProcessTermination{Outcome: "unproven", Err: errors.New("process scanning unsupported")}
	}
	return results
}

func SignalScannedGroupMembers(context.Context, []ScannedProcess, syscall.Signal) error {
	return errors.New("process scanning unsupported")
}
