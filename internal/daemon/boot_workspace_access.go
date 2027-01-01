package daemon

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

type workspaceAccessPolicyBinder interface {
	SetWorkspaceAccessPolicy(workspaceaccess.Policy)
}

func (d *Daemon) bootWorkspaceAccess(state *bootState, sessions SessionManager) error {
	if state == nil {
		return errors.New("daemon: boot state is required for workspace access")
	}
	modeSource, err := newWorkspaceAccessModeSource(sessions)
	if err != nil {
		return err
	}
	consent := newWorkspaceAccessConsentCache()
	audit, err := newWorkspaceAccessAuditEmitter(store.EventSummaryStore(state.registry), d.now)
	if err != nil {
		return err
	}
	policy, err := workspaceaccess.New(workspaceaccess.Deps{
		WorkspaceInFolders: func(ctx context.Context, id string, paths []string) bool {
			if state.workspaceResolver == nil {
				return false
			}
			workspace, err := state.workspaceResolver.Get(ctx, id)
			return err == nil && workspace.ID == id && insideReachFolders(workspace.RootDir, paths)
		},
		Facts:   modeSource,
		Consent: consent,
		Audit:   audit,
		Log:     state.logger,
	})
	if err != nil {
		return fmt.Errorf("daemon: create workspace access policy: %w", err)
	}
	binder, ok := sessions.(workspaceAccessPolicyBinder)
	if !ok {
		return errors.New("daemon: session manager cannot bind the workspace access policy")
	}
	binder.SetWorkspaceAccessPolicy(policy)
	state.accessPolicy = policy
	state.accessConsent = consent
	return nil
}

func nativeWorkspaceAccessBinderForBoot(state *bootState) *nativeWorkspaceInputBinder {
	binder := newNativeWorkspaceInputBinder(
		state.workspaceResolver,
		state.sessions,
		state.accessPolicy,
		nativeWorkspaceAccessPrompterForBoot(state),
	)
	binder.nativeApps = state.nativeApps
	binder.profiles = state.profiles
	binder.computers = state.deps.Computers
	return binder
}

func nativeWorkspaceAccessPrompterForBoot(state *bootState) *workspaceAccessPromptBridge {
	bridge := newWorkspaceAccessPromptBridge(
		sessionPermissionRequesterProvider(state),
		state.cfg.Tools.Policy.ApprovalTimeout(),
		state.accessConsent,
		state.deps.ApprovalGrants,
		state.logger,
	)
	bridge.permissionWaitResolver = instancePermissionWaitResolver(state)
	return bridge
}

func insideReachFolders(root string, paths []string) bool {
	if !filepath.IsAbs(root) {
		return false
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			continue
		}
		if _, err := fileutil.ResolvePathWithinRoot(path, root); err == nil {
			return true
		}
	}
	return false
}
