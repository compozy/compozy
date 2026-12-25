//go:build !linux && !darwin

package observe

import (
	"testing"

	"github.com/compozy/compozy/internal/procutil"
)

func startReconcileGroup(t *testing.T, _ []string) (procutil.ScannedProcess, func()) {
	t.Helper()
	t.Skip("requires Unix process attribution")
	return procutil.ScannedProcess{}, nil
}
