package swarm

import (
	"context"

	sdk "github.com/compozy/compozy/sdk/go"
	"github.com/compozy/compozy/sdk/go/contracts"
)

func archiveMemberSession(ctx context.Context, c call, id string) (string, error) {
	var result contracts.SessionStatus
	err := c.host.Request(ctx, sdk.HostAPIMethodSessionsArchive, contracts.SessionArchiveParams{
		WorkspaceID: c.workspace, SessionID: id, Processes: "terminate",
	}, &result)
	if code, _ := hostError(err); code != cleanupUnsupported {
		return "", err
	}
	err = c.host.Request(ctx, sdk.HostAPIMethodSessionsArchive, target(c, id), &result)
	return cleanupUnsupported, err
}

func cleanupWarnings(reason string) []string {
	if reason != cleanupUnsupported {
		return nil
	}
	return []string{
		"This host cannot verify process termination. Stop any remaining member processes before removing its working copy.",
	}
}
