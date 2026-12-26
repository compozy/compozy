package daemon

import (
	"context"
	"errors"
	"slices"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	eventspkg "github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

// The install coordinator holds the package and input-cell locks before inspecting the existing record.
func (s *daemonExtensionService) reinstallPreparedExtension(
	ctx context.Context, prepared preparedDaemonExtensionInstall, installed *extensionpkg.ExtensionInfo,
	request contract.InstallExtensionRequest, actor actorpkg.Context, item *contract.ExtensionPayload,
) error {
	if err := s.validateReinstallAuthority(ctx, prepared, installed, request, actor); err != nil {
		return err
	}
	attachments, err := s.registry.Installations(ctx, installed.Name)
	if err != nil {
		return err
	}
	attach := !slices.ContainsFunc(attachments, func(item extensionpkg.Installation) bool {
		return item.Scope == prepared.target.scope
	})
	update := extensionpkg.MarketplaceUpdateRequest{}
	s.configureUpdateProfileGate(ctx, &update, actor)
	plans := s.configureUpdateInputGate(ctx, &update, request.Inputs, prepared.target)
	if attach && prepared.enrollAttachment {
		s.configureReinstallAttachment(ctx, &update, prepared.target.scope)
	}
	complete := func(ctx context.Context) error {
		s.evictExtensionMCPHealth(installed.Name, "")
		var statusErr error
		*item, statusErr = s.installedTargetStatus(ctx, installed.Name, prepared.target)
		if statusErr != nil {
			return statusErr
		}
		if request.Enable {
			return nil
		}
		return s.recordCanonicalExtensionLifecycleEvent(ctx, actor, extensionpkg.LifecycleEvent{
			Type: eventspkg.ExtensionInstallCompleted, ExtensionName: installed.Name,
			SourceKind: string(request.Source), DigestMatched: item.DigestMatched, Enabled: item.Enabled,
		})
	}
	if prepared.published.MatchesInstalled(installed) {
		if err := update.PreflightCandidate(*installed, prepared.manifest); err != nil {
			return err
		}
		plan := plans[installed.Name]
		if !attach && len(plan.rows) == 0 && len(plan.writes) == 0 {
			*item, err = s.installedTargetStatus(ctx, installed.Name, prepared.target)
			return err
		}
		return s.commitExistingExtensionInputs(ctx, installed, prepared.manifest, update, complete)
	}
	warnings, err := prepared.published.Reinstall(
		ctx,
		installed,
		update.PreflightCandidate,
		update.CommitCandidate,
		update.RollbackCandidate,
		func(ctx context.Context) error { return s.reloadExtensions(ctx, installed.Name) },
		complete,
	)
	if err != nil {
		return err
	}
	for _, warning := range warnings {
		s.logger.Warn("daemon: clean committed extension reinstall", "extension", installed.Name, "code", warning.Code)
	}
	return nil
}

// validateReinstallAuthority checks the package origin and all affected attachments under the package lock.
func (s *daemonExtensionService) validateReinstallAuthority(
	ctx context.Context,
	prepared preparedDaemonExtensionInstall,
	installed *extensionpkg.ExtensionInfo,
	request contract.InstallExtensionRequest,
	actor actorpkg.Context,
) error {
	// A dependency attach of the installed bytes replaces nothing, so it needs no replace authority (D9).
	if prepared.keepInstalled && prepared.published.MatchesInstalled(installed) {
		return nil
	}
	if err := prepared.published.ValidateReinstall(installed); err != nil {
		return err
	}
	assetReplacement := !actor.Scope.Operator && strings.TrimSpace(request.Asset) != "" &&
		!prepared.published.MatchesInstalled(installed)
	if normalizedInstallSource(request.Source) == contract.InstallExtensionSourceLocalPath || assetReplacement {
		if err := s.authorizeExtensionReplace(ctx, installed.Name, actor, prepared.target); err != nil {
			return err
		}
	}
	if !actor.Scope.Operator && installed.Provenance.SourceRef == "" &&
		prepared.published.Origin().SourceRef != "" {
		return actorpkg.ErrPermissionDenied
	}
	return nil
}

// configureReinstallAttachment coordinates attachment enrollment and compensation with package replacement.
func (s *daemonExtensionService) configureReinstallAttachment(
	ctx context.Context, update *extensionpkg.MarketplaceUpdateRequest, scope extensionpkg.InstallationScope,
) {
	commit, rollback := update.CommitCandidate, update.RollbackCandidate
	attached := false
	update.CommitCandidate = func(info extensionpkg.ExtensionInfo, manifest *extensionpkg.Manifest) error {
		if err := commit(info, manifest); err != nil {
			return err
		}
		if err := s.registry.AttachInstallation(ctx, info.Name, scope); err != nil {
			return err
		}
		attached = true
		return nil
	}
	update.RollbackCandidate = func(ctx context.Context, info extensionpkg.ExtensionInfo) error {
		var detachErr error
		if attached {
			detachErr = s.registry.DetachInstallation(ctx, info.Name, scope)
			if errors.Is(detachErr, extensionpkg.ErrExtensionNotFound) {
				detachErr = nil
			}
		}
		return errors.Join(detachErr, rollback(ctx, info))
	}
}

// A failed selected-package reload restores candidate inputs before compensating publication.
func (s *daemonExtensionService) commitExistingExtensionInputs(
	ctx context.Context, installed *extensionpkg.ExtensionInfo, manifest *extensionpkg.Manifest,
	update extensionpkg.MarketplaceUpdateRequest, complete extensionpkg.MutationReload,
) error {
	err := update.CommitCandidate(*installed, manifest)
	if err == nil {
		err = s.reloadExtensions(ctx, installed.Name)
	}
	if err == nil {
		err = complete(ctx)
	}
	if err == nil {
		return nil
	}
	rollbackCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), extensionLifecycleRollbackTimeout)
	defer cancel()
	rollbackErr := update.RollbackCandidate(rollbackCtx, *installed)
	return errors.Join(err, rollbackErr, s.reloadExtensions(rollbackCtx, installed.Name))
}
