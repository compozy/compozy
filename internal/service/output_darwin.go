package service

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/unix"

	"github.com/compozy/compozy/internal/procutil"
)

// CaptureOutput sends the standard output and the standard error of this process to path. The
// registration cannot name the file: launchd does not start a job whose output file it cannot open,
// and an installed registration would need a new installation.
func CaptureOutput(path string) error {
	file, err := procutil.OpenBoundedLog(path)
	if err != nil {
		return err
	}
	for _, output := range []*os.File{os.Stdout, os.Stderr} {
		if dupErr := unix.Dup2(int(file.Fd()), int(output.Fd())); dupErr != nil {
			err = errors.Join(err, fmt.Errorf("service: redirect %s: %w", output.Name(), dupErr))
		}
	}
	return errors.Join(err, file.Close())
}
