//go:build darwin

package daemon

import "github.com/compozy/compozy/internal/procutil"

func collectResidentMemory() (residentMemory, error) {
	current, peak, err := procutil.ProcessFootprint()
	return residentMemory{kind: runtimeMemoryResidentKindCurrent, bytes: current, peakBytes: peak}, err
}
