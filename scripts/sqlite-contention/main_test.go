package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestExperimentCancellation(t *testing.T) {
	t.Parallel()

	t.Run("Should leave the fixture path untouched when canceled before the run", func(t *testing.T) {
		t.Parallel()
		root := filepath.Join(t.TempDir(), "fixture")
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		err := run(ctx, options{mode: "seed", root: root, sessions: 1, turns: 1, duration: 1})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("run error = %v, want cancellation", err)
		}
		if _, err := os.Stat(root); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("stat fixture = %v, want no fixture", err)
		}
	})

	t.Run("Should give database cleanup a deadline after cancellation and retain its error", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		failure := errors.New("close failed")
		err := closeFixtureDB(ctx, func(cleanup context.Context) error {
			if _, ok := cleanup.Deadline(); !ok || cleanup.Err() != nil {
				t.Fatalf("cleanup needs a live deadline after cancellation, error = %v", cleanup.Err())
			}
			return failure
		})
		if !errors.Is(err, failure) {
			t.Fatalf("close error = %v, want %v", err, failure)
		}
	})
}
