package session

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
)

type promptAdmissionTarget struct {
	session     *Session
	workspaceID string
	runtime     *RuntimeSelection
	meta        store.SessionMeta
}

func (m *Manager) canonicalizeAdmissionPromptAttachments(
	ctx context.Context,
	workspaceID string,
	sessionID string,
	req *promptRequest,
	admission *store.SessionPromptAdmissionRequest,
) error {
	if admission == nil {
		return errors.New("session: prompt admission request is required")
	}
	if err := m.canonicalizePromptRequestAttachments(ctx, workspaceID, sessionID, req); err != nil {
		return err
	}
	admission.Attachments = storeAttachments(req.attachments)
	return nil
}

func (m *Manager) resolvePromptAdmissionTarget(
	ctx context.Context, req *promptRequest,
) (promptAdmissionTarget, error) {
	if active, ok := m.Get(req.target); ok {
		return m.resolveActivePromptAdmissionTarget(ctx, active, req)
	}
	meta, err := m.readMetaWithContext(ctx, req.target)
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	resolved, err := normalizePromptRuntimeSelectionFromMeta(&meta, req.runtime)
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	replacement, err := m.currentSessionReplacement(ctx, req.target)
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	if replacement != "" {
		resolved, err = m.replacementReplayRuntime(ctx, &meta, req, resolved)
		if err != nil {
			return promptAdmissionTarget{}, err
		}
	}
	return promptAdmissionTarget{workspaceID: meta.WorkspaceID, runtime: resolved, meta: meta}, nil
}

func (m *Manager) resolveActivePromptAdmissionTarget(
	ctx context.Context, active *Session, req *promptRequest,
) (promptAdmissionTarget, error) {
	workspaceID, err := sessionPromptWorkspaceID(active)
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	active.mu.RLock()
	replaced := active.replacedBySessionID != ""
	active.mu.RUnlock()
	var resolved *RuntimeSelection
	meta := active.Meta()
	if replaced {
		resolved, err = normalizePromptRuntimeSelection(active, req.runtime)
		if err == nil {
			resolved, err = m.replacementReplayRuntime(ctx, &meta, req, resolved)
		}
	} else {
		resolved, err = m.preparePromptRuntimeSelection(ctx, active, req.runtime)
	}
	if err != nil {
		return promptAdmissionTarget{}, err
	}
	return promptAdmissionTarget{session: active, workspaceID: workspaceID, runtime: resolved, meta: meta}, nil
}

// Completed receipts retain the fingerprint and clear the dispatch runtime.
func (m *Manager) replacementReplayRuntime(
	ctx context.Context, meta *store.SessionMeta, req *promptRequest, selection *RuntimeSelection,
) (*RuntimeSelection, error) {
	lookup, ok := m.promptAdmissionStore.(promptAdmissionLookup)
	if !ok {
		return selection, nil
	}
	admission, found, err := lookup.LookupSessionPromptAdmission(ctx, meta.WorkspaceID, req.target, req.idempotencyKey)
	if err != nil {
		return nil, fmt.Errorf("session: read replacement prompt receipt: %w", err)
	}
	if !found || admission.MessageID != req.messageID {
		return selection, nil
	}
	defaults := runtimeSelectionFromStore(admission.Runtime)
	if defaults == nil {
		defaults, err = normalizePromptRuntimeSelectionFromMeta(meta, nil)
		if err != nil {
			return nil, err
		}
	}
	if req.runtime == nil {
		return defaults, nil
	}
	if provider := compozyconfig.CanonicalProviderName(selection.Provider); provider != "" &&
		provider != compozyconfig.CanonicalProviderName(defaults.Provider) {
		return selection, nil
	}
	resolved := *selection
	resolved.Provider = defaults.Provider
	resolved.Model = cmp.Or(resolved.Model, defaults.Model)
	resolved.ReasoningEffort = cmp.Or(resolved.ReasoningEffort, defaults.ReasoningEffort)
	resolved.Speed = cmp.Or(resolved.Speed, defaults.Speed)
	resolved.ACPOptions, err = MergeRuntimeACPOptions(defaults.ACPOptions, resolved.ACPOptions)
	if err != nil {
		return nil, fmt.Errorf("session: merge replacement prompt options: %w", err)
	}
	return &resolved, nil
}

func (m *Manager) queueInstancePrompt(ctx context.Context, req promptRequest) (bool, error) {
	if req.meta.Origin == nil && req.meta.Synthetic == nil {
		return false, nil
	}
	reader, ok := m.promptAdmissionStore.(interface {
		SessionLineageInstanceID(context.Context, string) (string, error)
	})
	if !ok {
		return false, nil
	}
	id, err := reader.SessionLineageInstanceID(ctx, req.target)
	return id != "", err
}

func (m *Manager) checkPromptAdmissionTarget(ctx context.Context, id string, target *promptAdmissionTarget) error {
	if err := m.checkPromptAdmissionSuperseded(ctx, id); err != nil {
		return err
	}
	if target.session == nil {
		if err := m.rejectDeadSessionAttachment(ctx, id, &target.meta); err != nil {
			return err
		}
	}
	if m.promptAdmissionStore == nil {
		return errPromptAdmissionStoreUnavailable
	}
	return nil
}
