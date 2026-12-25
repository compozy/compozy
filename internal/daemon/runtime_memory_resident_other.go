//go:build !darwin && !linux && !windows

package daemon

import "errors"

func collectResidentMemory() (residentMemory, error) {
	return residentMemory{kind: "unavailable"}, errors.New("resident memory collection is unavailable on this platform")
}
