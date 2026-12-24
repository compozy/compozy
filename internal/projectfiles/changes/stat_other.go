//go:build !darwin && !linux && !windows

package changes

import (
	"os"
	"time"
)

func statIdentity(_ *os.File, info os.FileInfo) (string, time.Time, error) {
	return info.Name(), time.Time{}, nil
}
