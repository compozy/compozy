package globaldb

import (
	"fmt"
	"strings"

	looppkg "github.com/compozy/compozy/internal/loop"
)

// loopSnapshotProfileID scopes content-addressed loop_definition_snapshots rows:
// project workspaces share snapshots under "", while User scope partitions by profile_id.
func loopSnapshotProfileID(workspaceID looppkg.WorkspaceID, profileID string) string {
	if strings.TrimSpace(string(workspaceID)) != "" {
		return ""
	}
	return strings.TrimSpace(profileID)
}

func validateLoopStateScope(_ looppkg.WorkspaceID, profileID string) error {
	if strings.TrimSpace(profileID) == "" {
		return fmt.Errorf("%w: profile_id is required", looppkg.ErrValidation)
	}
	return nil
}
