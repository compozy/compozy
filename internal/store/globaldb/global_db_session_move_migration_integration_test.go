//go:build integration

package globaldb

import "testing"

func TestSessionMoveMigrationAtScale(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve 100000 sessions and their dependent records", func(t *testing.T) {
		t.Parallel()
		assertSessionMoveUpgrade(t, 100_000)
	})
}
