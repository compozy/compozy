//go:build !darwin && !linux && !windows

package procutil

import "errors"

func scanProcessIdentity(int) (ScannedProcess, error) {
	return ScannedProcess{}, errors.New("process scanning unsupported")
}
