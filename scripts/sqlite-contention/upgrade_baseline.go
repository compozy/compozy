//go:build sqlite_contention_baseline

package main

import "errors"

// The fixed baseline predates the daemon upgrade gate. It only seeds, inspects and loads.
func upgradeFixture(options) error {
	return errors.New("only the head binary can upgrade the fixture")
}
