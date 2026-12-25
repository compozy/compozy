package heartbeat

import (
	"context"
	"errors"
	"fmt"
	"os"
)

// fileEditActor marks a revision that keeps text written outside managed authoring.
var fileEditActor = AuthoringIdentity{Kind: string(ActorKindSystem), Ref: "file_edit"}

// preserveCurrent stores the text that a managed mutation is about to replace or remove when the
// newest revision does not hold it, so that a hand-written HEARTBEAT.md stays available for rollback.
// An error stops the mutation before the file changes.
func (s *ManagedHeartbeatAuthoringService) preserveCurrent(
	ctx context.Context,
	target resolvedAuthoringTarget,
	current *ResolvedPolicy,
) error {
	content, err := target.managedPath.Read()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return authoringDiagnosticError(
			diagnosticHeartbeatPathError,
			target.sourcePath,
			"HEARTBEAT.md could not be read before the change",
			err,
			ErrAuthoringPathRejected,
		)
	}
	newest, err := s.store.ListHeartbeatRevisions(ctx, RevisionListQuery{
		WorkspaceID: target.workspaceID,
		ProfileID:   target.profileID,
		AgentName:   target.agentName,
		SourcePath:  target.sourcePath,
		Limit:       1,
	})
	if err != nil {
		return fmt.Errorf("heartbeat: read the newest authoring revision: %w", err)
	}
	previousDigest := ""
	if len(newest) > 0 {
		if newest[0].Body == string(content) {
			return nil
		}
		previousDigest = newest[0].NewDigest
	}
	parsed, err := Parse(ctx, ParseRequest{
		SourcePath:    target.heartbeatPath,
		WorkspaceRoot: target.workspaceRoot,
		Content:       content,
		Config:        target.config,
		CheckInLimits: target.checkInLimits,
	})
	if err != nil && !errors.Is(err, ErrInvalid) {
		return fmt.Errorf("heartbeat: parse the replaced HEARTBEAT.md: %w", err)
	}
	revisionID, err := s.newID("hrev")
	if err != nil {
		return fmt.Errorf("heartbeat: generate preserved revision id: %w", err)
	}
	if _, err := s.appendRevision(
		ctx,
		revisionID,
		target,
		RevisionOperationWrite,
		previousDigest,
		firstNonEmpty(parsed.Digest, digestHeartbeatContent(content)),
		"",
		string(content),
		fileEditActor,
	); err != nil {
		return err
	}
	// The history write takes time. An edit that landed meanwhile must not be lost either.
	return s.verifyUnchangedHeartbeat(ctx, target, current)
}
