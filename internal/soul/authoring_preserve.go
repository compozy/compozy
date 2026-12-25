package soul

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
)

// fileEditActor marks a revision that keeps text written outside managed authoring.
var fileEditActor = AuthoringIdentity{Kind: "system", Ref: "file_edit"}

// preserveCurrent stores the text that a managed mutation is about to replace or remove when the
// newest revision does not hold it, so that a hand-written SOUL.md stays available for rollback.
// An error stops the mutation before the file changes.
func (s *ManagedSoulAuthoringService) preserveCurrent(
	ctx context.Context,
	target resolvedAuthoringTarget,
	current *authoringMutationState,
) error {
	content, err := target.managedPath.Read()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return authoringDiagnosticError(
			diagnosticSoulPathError,
			target.sourcePath,
			"SOUL.md could not be read before the change",
			err,
			ErrAuthoringPathRejected,
		)
	}
	newest, err := s.store.ListSoulRevisions(ctx, RevisionListQuery{
		WorkspaceID: target.workspaceID,
		ProfileID:   target.profileID,
		AgentName:   target.agentName,
		SourcePath:  target.sourcePath,
		Limit:       1,
	})
	if err != nil {
		return fmt.Errorf("soul: read the newest authoring revision: %w", err)
	}
	previousDigest := ""
	if len(newest) > 0 {
		if newest[0].Body == string(content) {
			return nil
		}
		previousDigest = newest[0].NewDigest
	}
	parsed, err := Parse(ctx, ParseRequest{
		SourcePath:    target.soulPath,
		WorkspaceRoot: target.workspaceRoot,
		Content:       content,
		Config:        target.config,
	})
	if err != nil && !errors.Is(err, ErrInvalid) {
		return fmt.Errorf("soul: parse the replaced SOUL.md: %w", err)
	}
	revisionID, err := s.newID("srev")
	if err != nil {
		return fmt.Errorf("soul: generate preserved revision id: %w", err)
	}
	if _, err := s.appendRevision(
		ctx,
		revisionID,
		target,
		RevisionActionPut,
		previousDigest,
		firstNonEmpty(parsed.Digest, fmt.Sprintf("sha256:%x", sha256.Sum256(content))),
		string(content),
		parsed.Diagnostics,
		fileEditActor,
		AuthoringIdentity{Kind: "file", Ref: FileName},
	); err != nil {
		return err
	}
	// The history write takes time. An edit that landed meanwhile must not be lost either.
	return s.verifyUnchangedSoul(ctx, target, current)
}
