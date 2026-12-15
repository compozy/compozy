package sessionmove

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session"
)

type preflight struct {
	response   contract.ComputerMovePreflightResponse
	source     session.MoveIdentity
	inspection Inspection
	target     session.MoveTargetInspection
	// addDirTokensSupported is the single explicit-target verdict that the target
	// advertises session_move/2. It is carried into the admission so the upgraded
	// source can fail closed when an older coordinator omitted the assertion.
	addDirTokensSupported bool
}

func (c *Coordinator) Preflight(
	ctx context.Context,
	request contract.StartComputerMoveRequest,
) (contract.ComputerMovePreflightResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	result := c.inspect(ctx, newMoveID(), request)
	return result.response, nil
}

func (c *Coordinator) inspect(ctx context.Context, id string, request contract.StartComputerMoveRequest) preflight {
	result := preflight{response: contract.ComputerMovePreflightResponse{
		Targets:  []contract.ComputerMovePreflightTarget{},
		Writers:  []contract.ComputerMoveWriterPayload{},
		Monitors: []contract.ComputerMoveMonitor{},
	}}
	local := c.peer.Identity()
	if local.AccountID == "" || local.ComputerID == "" {
		return result.refuse(
			refusal("move_requires_linked_computer", "Link this computer to move sessions between computers."),
		)
	}
	if local.Plan != "pro" {
		return result.refuse(refusal("move_requires_pro", "Continue on another computer is part of Compozy Pro."))
	}
	if request.Source.SessionID == "" {
		return result.refuse(refusal("invalid_request", "A source session is required."))
	}
	source, err := c.resolve(ctx, request.Source.Computer)
	if err != nil {
		return result.refuse(err)
	}
	result.response.SourceName = source.Name
	result.source = session.MoveIdentity{MoveComputer: source, SessionID: request.Source.SessionID}
	var target session.MoveComputer
	if request.Target.Computer != "" {
		target, err = c.resolve(ctx, request.Target.Computer)
		if err != nil {
			return result.refuse(err)
		}
		if target.ComputerID == source.ComputerID {
			return result.refuse(refusal("move_same_computer", "The session already runs on this computer."))
		}
	}
	if _, err := c.checkComputer(ctx, source, sourceScopes); err != nil {
		return result.refuse(err)
	}
	inspection, err := callPeer[Inspection](ctx, c.client, source.ComputerID, peerInspect, "",
		InspectRequest{PeerRequest: c.envelope(), SessionID: result.source.SessionID, RequestID: request.RequestID})
	if err != nil {
		return result.refuse(err)
	}
	result.inspection = inspection
	result.response.Title = inspection.Session.Title
	result.response.Writers = PublicWriters(inspection.Writers)
	for _, watch := range inspection.Monitors {
		result.response.Monitors = append(result.response.Monitors, contract.ComputerMoveMonitor{
			ID: watch.ID, Kind: watch.Kind, RecreateOnTarget: watch.Kind == "pull_request" && !watch.Undelivered,
		})
	}
	result.response.Capture = buildMoveCapture(&inspection)
	if request.Target.Computer != "" {
		view, checked, tokensSupported := c.inspectTarget(
			ctx,
			id,
			&result,
			target,
			request.Target.Profile,
			request.ReleaseRetained,
		)
		result.target = checked
		result.addDirTokensSupported = tokensSupported
		result.response.Targets = append(result.response.Targets, view)
		result.response.Eligible = view.Eligible
		return result
	}
	result.response.Targets = c.inspectAllTargets(ctx, id, &result, request.Target.Profile)
	result.response.Eligible = slices.ContainsFunc(result.response.Targets, func(
		target contract.ComputerMovePreflightTarget,
	) bool {
		return target.Eligible
	})
	return result
}

func buildMoveCapture(inspection *Inspection) *contract.ComputerMoveCapture {
	capture := &contract.ComputerMoveCapture{
		Branch:                    inspection.Git.Branch,
		UnpushedCommits:           inspection.Git.UnpushedCommits,
		StagedFiles:               inspection.Git.Staged,
		UnstagedFiles:             inspection.Git.Unstaged,
		EstimatedBytes:            inspection.Git.Bytes,
		RunsInWorkspaceRoot:       inspection.Checkout.ID == "",
		IgnoredRegenerablePresent: []string{},
	}
	if ignored := inspection.Ignored; ignored != nil {
		capture.IgnoredEntries = ignored.Count
		capture.IgnoredBytes = ignored.Bytes
		capture.IgnoredBytesPartial = ignored.BytesPartial
		capture.IgnoredRegenerablePresent = append([]string{}, ignored.RegenerablePresent...)
	}
	return capture
}

func (c *Coordinator) inspectAllTargets(
	ctx context.Context, id string, flight *preflight, profile string,
) []contract.ComputerMovePreflightTarget {
	targets := c.computerIDs(ctx, flight.source.ComputerID)
	views := make([]contract.ComputerMovePreflightTarget, len(targets))
	var requests sync.WaitGroup
	for i, target := range targets {
		requests.Go(func() {
			views[i], _, _ = c.inspectTarget(ctx, id, flight, target, profile, nil)
		})
	}
	requests.Wait()
	return views
}

func (p *preflight) refuse(err error) preflight {
	failure := Failure(err)
	p.response.Refusal = &failure.ComputerMoveRefusal
	return *p
}

var (
	sourceScopes = []remoteproto.Scope{
		remoteproto.ScopeSessions,
		remoteproto.ScopeTerminal,
		remoteproto.ScopeFilesR,
		remoteproto.ScopeFilesW,
	}
	targetScopes = []remoteproto.Scope{remoteproto.ScopeSessions, remoteproto.ScopeFilesW}
)

func (c *Coordinator) inspectTarget(
	ctx context.Context,
	id string,
	flight *preflight,
	target session.MoveComputer,
	profile string,
	release *contract.ComputerMoveReleaseInput,
) (
	contract.ComputerMovePreflightTarget, session.MoveTargetInspection, bool,
) {
	view := contract.ComputerMovePreflightTarget{
		ComputerID:   target.ComputerID,
		ComputerName: target.Name,
		Status:       "connected",
	}
	var check session.MoveTargetInspection
	tokensSupported, err := c.resolveTargetTokenGate(ctx, target, flight)
	if err == nil {
		check, err = c.checkPeerMoveTarget(ctx, id, flight, target, profile)
	}
	if err == nil && !check.MissingProject {
		err = flight.inspection.Git.CheckHistory(check.Prerequisites.KnownCommits)
		if err != nil && check.Prerequisites.Fetch == "failed" {
			err = refusal("move_shallow_repository",
				"The destination couldn’t fetch the missing commits. Check its access to origin and try again.")
		}
	}
	if err != nil {
		failure := Failure(err)
		if failure.Code == moveTargetUnavailableCode {
			view.Status = "offline"
		}
		view.Refusal = &failure.ComputerMoveRefusal
		return view, check, tokensSupported
	}
	view.Profile = &contract.ComputerMoveProfile{ID: check.Target.ProfileID, Name: check.ProfileName}
	appendMovePermissionWarnings(&view, check.PermissionWarnings)
	if check.MissingProject {
		c.missingProject(ctx, &view, target, flight.inspection.OriginURL)
		return view, check, tokensSupported
	}
	switch {
	case check.ReleasePreview != nil:
		preview := releasePreview(*check.ReleasePreview)
		view.ReleasePreview = &preview
		if release == nil {
			view.Refusal = &refusal(
				"move_branch_held_by_retained_worktree",
				"Review the retained worktree to continue.",
			).ComputerMoveRefusal
		} else if release.WorktreeID != preview.WorktreeID || release.PreviewDigest != preview.PreviewDigest {
			view.Refusal = &refusal("release_preview_stale", "The worktree changed after review.").ComputerMoveRefusal
		}
	case release != nil:
		view.Refusal = &refusal(
			"release_preview_stale",
			"The retained worktree no longer holds this branch.",
		).ComputerMoveRefusal
	}
	view.Eligible = view.Refusal == nil
	view.Project = &contract.ComputerMoveProject{
		WorkspaceID: check.Target.WorkspaceID,
		Path:        check.Target.WorkspacePath,
	}
	view.Branch = &contract.ComputerMoveBranch{
		Name:       flight.inspection.Git.Branch,
		TargetName: check.TargetBranch,
		State:      check.BranchState,
	}
	view.Runtime = moveRuntime(check.Runtime)
	view.Fetch = check.Prerequisites.Fetch
	view.SetupTimeout = (time.Duration(check.SetupAllowanceMS) * time.Millisecond).String()
	return view, check, tokensSupported
}

func appendMovePermissionWarnings(
	view *contract.ComputerMovePreflightTarget, warnings []session.MovePermissionWarning,
) {
	for _, warning := range warnings {
		view.Warnings = append(view.Warnings, contract.ComputerMoveWarning{
			Code: warning.Code,
			Path: warning.Path,
		})
	}
}

func (c *Coordinator) checkPeerMoveTarget(
	ctx context.Context, id string, flight *preflight, target session.MoveComputer, profile string,
) (session.MoveTargetInspection, error) {
	in := flight.inspection
	return callPeer[session.MoveTargetInspection](
		ctx,
		c.client,
		target.ComputerID,
		peerCheckTarget,
		"",
		CheckTargetRequest{
			PeerRequest:      c.envelope(),
			MoveID:           id,
			AccountID:        c.peer.Identity().AccountID,
			Source:           flight.source,
			SourceSigningKID: in.SigningKID,
			Target:           target,
			RepositoryKey:    in.RepositoryKey,
			OriginURL:        in.OriginURL,
			ProfileID:        profile,
			Branch:           in.Git.Branch,
			Head:             in.Git.Head,
			KnownCandidates:  in.Git.Candidates,
			Session:          in.Session,
			ChainRoot:        in.ChainRoot,
		},
	)
}

func (c *Coordinator) resolve(ctx context.Context, ref string) (session.MoveComputer, error) {
	local := c.peer.Identity().MoveComputer
	if ref == "" || ref == localComputer || ref == local.ComputerID {
		return local, nil
	}
	if c.bridge != nil {
		view, err := computers.ResolveReference(ctx, c.bridge.List, ref)
		if err == nil {
			return session.MoveComputer{ComputerID: string(view.ID), Name: view.Name}, nil
		}
		if !errors.Is(err, computers.ErrNotFound) {
			return session.MoveComputer{}, err
		}
	}
	return session.MoveComputer{}, refusal("computer_not_found", "No linked computer named "+ref+".")
}

func (c *Coordinator) checkComputer(
	ctx context.Context,
	computer session.MoveComputer,
	scopes []remoteproto.Scope,
) ([]string, error) {
	if c.local(computer.ComputerID) {
		// The in-process peer runs this same build, so it supports every capability.
		return nil, nil
	}
	view, err := computers.ResolveReference(ctx, c.bridge.List, computer.ComputerID)
	if err != nil {
		return nil, err
	}
	if view.Status != computers.Connected {
		if view.Status == computers.Incompatible {
			return nil, refusal("move_unsupported_version", "Update "+view.Name+" to move sessions there.")
		}
		return nil, refusal("move_target_unavailable", view.Name+" is "+string(view.Status)+".")
	}
	for _, scope := range scopes {
		if !slices.Contains(view.Scopes, scope) {
			failure := refusal("move_scope_missing", "Link the computer again with full access.")
			failure.Computer, failure.Scope = computer.ComputerID, string(scope)
			return nil, failure
		}
	}
	identity, err := callPeer[contract.RuntimeIdentityPayload](ctx, c.client, computer.ComputerID, "identity", "", nil)
	if err != nil {
		var failure = Failure(err)
		if failure.Status == http.StatusNotFound {
			return nil, refusal("move_unsupported_version", "Update "+view.Name+" to move sessions there.")
		}
		return nil, err
	}
	if !slices.Contains(identity.Capabilities, remoteproto.SessionMoveProtocol) {
		return nil, refusal("move_unsupported_version", "Update "+view.Name+" to move sessions there.")
	}
	return identity.Capabilities, nil
}

// moveTargetSupportsAddDirTokens reports whether a checked target can resolve
// add-dir tokens. A nil capability list denotes the in-process peer, which runs
// the current build and therefore supports them.
func moveTargetSupportsAddDirTokens(capabilities []string) bool {
	if capabilities == nil {
		return true
	}
	return slices.Contains(capabilities, remoteproto.SessionMoveAddDirTokensCapability)
}

// addDirTokenCapabilityError refuses a token-bearing move to a target that does
// not advertise token resolution, before the policy is sent to check-target.
func addDirTokenCapabilityError(target session.MoveComputer, capabilities []string, hasTokens bool) error {
	if !hasTokens || moveTargetSupportsAddDirTokens(capabilities) {
		return nil
	}
	name := cmp.Or(strings.TrimSpace(target.Name), "The target computer")
	return refusal("move_unsupported_version",
		"Update "+name+" to move this session's extra directories there.")
}

// resolveTargetTokenGate fetches the target identity, reports whether it advertises
// session_move/2, and refuses a token-bearing move to a target that cannot resolve tokens.
func (c *Coordinator) resolveTargetTokenGate(
	ctx context.Context, target session.MoveComputer, flight *preflight,
) (bool, error) {
	if target.ComputerID == flight.source.ComputerID {
		return false, refusal("move_same_computer", "The session already runs on this computer.")
	}
	capabilities, err := c.checkComputer(ctx, target, targetScopes)
	if err != nil {
		return false, err
	}
	supported := moveTargetSupportsAddDirTokens(capabilities)
	hasTokens := session.MovePolicyHasAdditionalDirTokens(flight.inspection.Session.PermissionPolicy)
	return supported, addDirTokenCapabilityError(target, capabilities, hasTokens)
}

func (c *Coordinator) computerIDs(ctx context.Context, exclude string) []session.MoveComputer {
	local := c.peer.Identity()
	result := []session.MoveComputer{}
	if local.ComputerID != "" && local.ComputerID != exclude {
		result = append(result, local.MoveComputer)
	}
	if c.bridge == nil {
		return result
	}
	views, err := c.bridge.List(ctx)
	if err == nil {
		for _, v := range views {
			if id := string(v.ID); id != exclude && id != local.ComputerID {
				result = append(result, session.MoveComputer{ComputerID: id, Name: v.Name})
			}
		}
	}
	return result
}
