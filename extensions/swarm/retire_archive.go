package swarm

import (
	"context"
	"fmt"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func archiveMemberSession(ctx context.Context, c call, id string) (string, error) {
	var result contracts.SessionStatus
	err := c.host.Request(ctx, sdk.HostAPIMethodSessionsArchive, contracts.SessionArchiveParams{
		WorkspaceID: c.workspace, SessionID: id, Processes: "terminate",
	}, &result)
	if err == nil {
		return "", nil
	}
	code, _ := hostError(err)
	if !incompleteProcessCleanup(code) {
		return "", fmt.Errorf("archive member %s with process cleanup: %w", id, err)
	}
	if err := c.host.Request(ctx, sdk.HostAPIMethodSessionsArchive, target(c, id), &result); err != nil {
		return code, fmt.Errorf("archive member %s after process cleanup refusal: %w", id, err)
	}
	return code, nil
}

func incompleteProcessCleanup(reason string) bool {
	return reason == cleanupUnsupported || reason == "processes_capture_incomplete"
}

func cleanupWarnings(reason string) []string {
	if !incompleteProcessCleanup(reason) {
		return nil
	}
	return []string{
		"This host cannot verify process termination. Stop any remaining member processes before removing its working copy.",
	}
}
