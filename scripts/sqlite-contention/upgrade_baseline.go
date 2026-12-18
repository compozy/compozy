//go:build sqlite_contention_baseline

package main

import (
	"context"
	"errors"
)

// The fixed baseline predates the daemon upgrade gate. It only seeds, inspects and loads.
func upgradeFixture(context.Context, options) error {
	return errors.New("only the head binary can upgrade the fixture")
}
