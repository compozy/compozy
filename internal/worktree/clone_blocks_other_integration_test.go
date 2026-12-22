//go:build integration && !darwin

package worktree

import "testing"

func TestCloneCheckoutSharesBlocks(t *testing.T) {
	t.Skip("APFS block sharing requires macOS")
}
