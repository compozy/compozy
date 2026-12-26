package daemon

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/cmdpalette"
	eventspkg "github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	"github.com/compozy/compozy/internal/notifications"
	"github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/retry"
	"github.com/compozy/compozy/internal/store"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

type cmdPaletteCatalogNotifier interface {
	NotifyCatalogChanged(context.Context, cmdpalette.ProfileLens, cmdpalette.WorkspaceID) error
}

type extensionPaletteNotifier struct {
	catalog      func() cmdpalette.Registry
	views        func() cmdpalette.ViewSessionService
	workspaces   func(context.Context) ([]workspacepkg.Workspace, error)
	profileName  func(context.Context, string) (string, error)
	profileRetry retry.Policy
}

func newExtensionPaletteNotifier(state *bootState, policies ...retry.Policy) *extensionPaletteNotifier {
	if state == nil {
		return nil
	}
	policy := retry.Policy{
		MaxAttempts: 3,
		Delay: func(retry.DelayInput) time.Duration {
			return 50 * time.Millisecond
		},
	}
	if len(policies) > 0 {
		policy = policies[0]
	}
	return &extensionPaletteNotifier{
		profileRetry: policy,
		profileName: func(ctx context.Context, id string) (string, error) {
			if state.profiles == nil {
				return "", errors.New("daemon: extension palette profile resolver is unavailable")
			}
			return state.profiles.ProfileName(ctx, id)
		},
		catalog: func() cmdpalette.Registry { return state.cmdPalette },
		views: func() cmdpalette.ViewSessionService {
			service, ok := state.cmdPalette.(cmdpalette.ViewSessionService)
			if !ok {
				return nil
			}
			return service
		},
		workspaces: func(ctx context.Context) ([]workspacepkg.Workspace, error) {
			if state.workspaceResolver == nil {
				return nil, nil
			}
			return state.workspaceResolver.List(ctx)
		},
	}
}

func (n *extensionPaletteNotifier) NotifyExtensionChanged(
	ctx context.Context,
	workspaceID string,
	extension string,
) error {
	return n.notifyExtensionChanged(
		ctx,
		workspaceID,
		extension,
		cmdpalette.AggregateProfileLens(),
	)
}

// NotifyExtensionProfileChanged invalidates only the catalog and view sessions
// owned by the profile whose effective extension membership changed.
func (n *extensionPaletteNotifier) NotifyExtensionProfileChanged(
	ctx context.Context,
	workspaceID string,
	extension string,
	profileLens cmdpalette.ProfileLens,
) error {
	if err := profileLens.Validate(); err != nil {
		return err
	}
	if profileLens.IsAggregate() {
		return errors.New("daemon: scoped extension palette notification requires a profile")
	}
	return n.notifyExtensionChanged(ctx, workspaceID, extension, profileLens)
}

func (n *extensionPaletteNotifier) notifyExtensionChanged(
	ctx context.Context,
	workspaceID string,
	extension string,
	profileLens cmdpalette.ProfileLens,
) error {
	if n == nil {
		return nil
	}
	workspaces, err := n.targetWorkspaces(ctx, workspaceID)
	if err != nil {
		return err
	}
	catalogErr := n.notifyCatalogs(ctx, profileLens, workspaces)
	if strings.TrimSpace(workspaceID) == "" {
		workspaces = append(workspaces, "")
	}
	return errors.Join(catalogErr, n.invalidateViewSessions(ctx, profileLens, workspaces, extension))
}

func (n *extensionPaletteNotifier) targetWorkspaces(
	ctx context.Context,
	workspaceID string,
) ([]cmdpalette.WorkspaceID, error) {
	workspaceID = strings.TrimSpace(workspaceID)
	if workspaceID != "" {
		return []cmdpalette.WorkspaceID{cmdpalette.WorkspaceID(workspaceID)}, nil
	}
	if n.workspaces == nil {
		return nil, nil
	}
	workspaces, err := n.workspaces(ctx)
	if err != nil {
		return nil, fmt.Errorf("daemon: list workspaces for extension palette notification: %w", err)
	}
	ids := make([]cmdpalette.WorkspaceID, 0, len(workspaces))
	for _, workspace := range workspaces {
		ids = append(ids, cmdpalette.WorkspaceID(workspace.ID))
	}
	return ids, nil
}

func (n *extensionPaletteNotifier) notifyCatalogs(
	ctx context.Context,
	profileLens cmdpalette.ProfileLens,
	workspaces []cmdpalette.WorkspaceID,
) error {
	if n.catalog == nil {
		return nil
	}
	notifier, ok := n.catalog().(cmdPaletteCatalogNotifier)
	if !ok || notifier == nil {
		return nil
	}
	var notifyErr error
	for _, workspaceID := range workspaces {
		if err := notifier.NotifyCatalogChanged(
			ctx, profileLens, workspaceID,
		); err != nil {
			notifyErr = errors.Join(notifyErr, fmt.Errorf(
				"notify workspace %q: %w",
				workspaceID,
				err,
			))
		}
	}
	if notifyErr != nil {
		return fmt.Errorf("daemon: notify extension palette catalogs: %w", notifyErr)
	}
	return nil
}

func (n *extensionPaletteNotifier) invalidateViewSessions(
	ctx context.Context,
	profileLens cmdpalette.ProfileLens,
	workspaces []cmdpalette.WorkspaceID,
	extension string,
) error {
	if n.views == nil || strings.TrimSpace(extension) == "" {
		return nil
	}
	views := n.views()
	if views == nil {
		return nil
	}
	var invalidateErr error
	for _, workspaceID := range workspaces {
		if err := views.InvalidateInstance(
			ctx, profileLens, workspaceID, extension, 0,
		); err != nil {
			invalidateErr = errors.Join(invalidateErr, fmt.Errorf(
				"invalidate %q in workspace %q: %w",
				extension,
				workspaceID,
				err,
			))
		}
	}
	if invalidateErr != nil {
		return fmt.Errorf("daemon: invalidate extension view sessions: %w", invalidateErr)
	}
	return nil
}

type extensionPaletteLifecycleEventSink struct {
	outbox interface {
		EnqueueOperatorNotice(context.Context, notifications.OperatorNotice) error
	}
	primary  extensionpkg.LifecycleEventSink
	notifier *extensionPaletteNotifier
}

func (s extensionPaletteLifecycleEventSink) RecordExtensionLifecycleEvent(
	ctx context.Context,
	event extensionpkg.LifecycleEvent,
) error {
	var result error
	if s.primary != nil {
		result = s.primary.RecordExtensionLifecycleEvent(ctx, event)
	}
	if event.Type != eventspkg.ExtensionCrashLoopBackoff && event.Type != eventspkg.ExtensionDisabled {
		return result
	}
	profileID := strings.TrimSpace(event.ProfileID)
	if profileID == "" {
		profileID = store.DefaultProfileID
	}
	if s.notifier != nil {
		result = errors.Join(result, s.notifier.notifyExtensionCrash(ctx, event, cmdpalette.ProfileLensID(profileID)))
	}
	if event.Type == eventspkg.ExtensionDisabled && s.outbox != nil {
		id, err := store.NewID("onot") //nolint:misspell // Preserve the opaque notice ID prefix.
		if err != nil {
			return errors.Join(result, err)
		}
		err = s.outbox.EnqueueOperatorNotice(ctx, notifications.OperatorNotice{
			NotificationID: id,
			ProfileID:      profileID,
			WorkspaceID:    event.WorkspaceID,
			Kind:           "extension_disabled",
			Action:         "restart_limit_reached",
			Resource:       event.ExtensionName,
			Title:          "Extension disabled",
			Body: fmt.Sprintf(
				"%s failed %d times. Review its logs and enable it in Marketplace.",
				event.ExtensionName,
				event.ConsecutiveFailures,
			),
			At: time.Now().UTC(),
		})
		result = errors.Join(result, err)
	}
	return result
}

func (n *extensionPaletteNotifier) notifyExtensionCrash(
	ctx context.Context, event extensionpkg.LifecycleEvent, profileID cmdpalette.ProfileLensID,
) error {
	workspaces, err := n.targetWorkspaces(ctx, event.WorkspaceID)
	if err != nil {
		return err
	}
	lens := cmdpalette.ScopedProfileLens(profileID, event.ProfileName)
	viewWorkspaces := workspaces
	if strings.TrimSpace(event.WorkspaceID) == "" {
		viewWorkspaces = append(viewWorkspaces, "")
	}
	var invalidateErr error
	invalidated := false
	invalidate := func() {
		invalidateErr = n.invalidateViewSessions(ctx, lens, viewWorkspaces, event.ExtensionName)
		invalidated = true
	}
	if lens.Name == "" && n.profileName != nil {
		lens.Name, err = retry.DoValue(ctx, n.profileRetry, func(err error) bool {
			return !errors.Is(err, profile.ErrNotFound) && !errors.Is(err, profile.ErrArchived)
		}, func(ctx context.Context) (string, error) {
			name, err := n.profileName(ctx, string(profileID))
			if err != nil && !invalidated {
				// The profile ID can close its views even when name resolution fails.
				invalidate()
			}
			return name, err
		})
	}
	if !invalidated {
		invalidate()
	}
	if err != nil {
		return errors.Join(invalidateErr, fmt.Errorf("resolve profile for extension crash catalog: %w", err))
	}
	return errors.Join(invalidateErr, n.notifyCatalogs(ctx, lens, workspaces))
}

func extensionLifecycleChangesPalette(eventType string) bool {
	switch eventType {
	case eventspkg.ExtensionEnabled,
		eventspkg.ExtensionDisabled,
		eventspkg.ExtensionRemoved,
		eventspkg.ExtensionDevLinked,
		eventspkg.ExtensionDevUnlinked,
		eventspkg.ExtensionReloadCompleted:
		return true
	default:
		return false
	}
}
