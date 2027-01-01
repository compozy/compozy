//go:build !linux && !darwin

package agentimport

import (
	"errors"
	"os"
)

// Systems without a directory exchange operation keep the previous folder
// until the complete replacement has its final name.
func exchange(stage, destination string) error {
	backup := stage + ".previous"
	if err := os.Rename(destination, backup); err != nil {
		return err
	}
	if err := os.Rename(stage, destination); err != nil {
		return errors.Join(err, os.Rename(backup, destination))
	}
	return os.Rename(backup, stage)
}
