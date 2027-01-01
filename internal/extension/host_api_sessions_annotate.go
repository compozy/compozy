package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func (h *HostAPIHandler) handleSessionsAnnotate(ctx context.Context, raw json.RawMessage) (any, error) {
	var params extensioncontract.SessionsAnnotateParams
	if err := decodeHostAPIParams(raw, &params); err != nil {
		return nil, err
	}
	if params.Clear == (params.Annotation != nil) {
		return nil, invalidParamsRPCError(errors.New("provide annotation or clear: true"))
	}
	expectedKey, err := sessionAnnotationExpectedKey(raw, params.ExpectKey)
	if err != nil {
		return nil, err
	}
	target, err := h.sessionAnnotationTarget(ctx, params)
	if err != nil {
		return nil, err
	}

	if err := h.checkAnnotationEligibility(ctx, target, &params); err != nil {
		return nil, err
	}
	annotation, err := ownedSessionAnnotation(ctx, params.Annotation)
	if err != nil {
		return nil, err
	}
	if h.children.store == nil {
		return nil, unavailableRPCError(errors.New("session annotation store is not configured"))
	}
	err = h.children.store.CompareAndSetSessionAnnotation(ctx, store.SessionAnnotationUpdate{
		SessionID: target.ID, WorkspaceID: target.WorkspaceID, ProfileID: hostAPIProfileID(ctx),
		Namespace: hostAPIExtensionNameFromContext(ctx), ExpectedKey: expectedKey, Annotation: annotation,
	})
	if errors.Is(err, store.ErrSessionAnnotationConflict) {
		if target.Annotation != nil && target.Annotation.Namespace != hostAPIExtensionNameFromContext(ctx) {
			return nil, subprocess.NewRPCError(
				HostAPIInvalidParamsCode,
				"The session belongs to another annotation namespace",
				map[string]string{hostAPIErrorCodeKey: "annotation_conflict", "namespace": target.Annotation.Namespace},
			)
		}
		return nil, annotationConflictRPCError()
	}
	if err != nil {
		return nil, err
	}
	if h.children.manager != nil {
		h.children.manager.PublishSessionCatalogChanged(ctx, target.ID)
	}
	return extensioncontract.SessionsAnnotateResult{
		SessionID: target.ID, Annotation: apicontract.SessionAnnotationPayloadFromStore(annotation),
	}, nil
}

func (h *HostAPIHandler) checkAnnotationEligibility(
	ctx context.Context, target *session.Info, params *extensioncontract.SessionsAnnotateParams,
) error {
	repair := params.InvocationID == "" && !params.Clear
	closing := repair && target.InstanceID != "" && params.Annotation.Outcome != "" && target.Annotation != nil &&
		target.Annotation.Key == params.Annotation.Key && target.Annotation.Kind == params.Annotation.Kind
	if !params.RequireChildEligible && (!repair || closing) {
		return nil
	}
	if h.children.manager == nil {
		return unavailableRPCError(errors.New("child session manager is not configured"))
	}
	ceiling, err := h.authorizeChildParent(ctx, target)
	if err != nil || ceiling == nil {
		return err
	}
	return requireChildTools(ctx, ceiling, params.RequiredChildTools)
}

func (h *HostAPIHandler) sessionAnnotationTarget(
	ctx context.Context, params extensioncontract.SessionsAnnotateParams,
) (*session.Info, error) {
	if params.SessionID == "" && params.WorkspaceID == "" {
		return h.invocationSession(ctx, params.InvocationID)
	}
	if params.InvocationID != "" || params.SessionID == "" || params.WorkspaceID == "" {
		return nil, invalidParamsRPCError(errors.New("provide either invocation_id or workspace_id and session_id"))
	}
	if _, bound := hostAPIInstanceKeyFromContext(ctx); !bound {
		return nil, invalidParamsRPCError(errors.New("annotation repair requires a bound extension instance"))
	}
	if params.Clear && params.ExpectKey == nil {
		return nil, invalidParamsRPCError(errors.New("annotation repair requires the key being cleared"))
	}
	info, err := h.requireHostAPISessionWorkspace(ctx, params.WorkspaceID, params.SessionID)
	if err != nil {
		return nil, err
	}
	if err := requireHostAPIPromptProfile(ctx, info); err != nil {
		return nil, err
	}
	if err := requireInvocationWorkspace(ctx, info); err != nil {
		return nil, err
	}
	if err := h.requireAnnotationRepairOwner(ctx, info, params.ExpectKey); err != nil {
		return nil, err
	}
	if !params.Clear && info.ArchivedAt != nil {
		return nil, invalidParamsRPCError(errors.New("cannot repair an annotation on an archived session"))
	}
	return info, nil
}

func (h *HostAPIHandler) requireAnnotationRepairOwner(ctx context.Context, info *session.Info, key *string) error {
	owner := hostAPIExtensionNameFromContext(ctx)
	ownsAnnotation := info.Annotation != nil && info.Annotation.Namespace == owner
	// Requiring the old key keeps the ownership check true at the compare-and-set.
	if ownsAnnotation && key != nil {
		return nil
	}
	created, err := h.extensionCreatedAnnotationTarget(ctx, info, owner)
	if err != nil {
		return err
	}
	if created {
		return nil
	}
	if ownsAnnotation {
		return annotationConflictRPCError()
	}
	return childSessionRPCError(
		CapabilityDeniedCode, "capability_denied", "Session was not created or annotated by this extension",
	)
}

func (h *HostAPIHandler) extensionCreatedAnnotationTarget(
	ctx context.Context, info *session.Info, owner string,
) (bool, error) {
	if info.InitiatorKind == string(workspaceaccess.ActorExtension) && info.InitiatorID == owner {
		return true, nil
	}
	return h.hasExtensionChildReceipt(ctx, info, owner)
}

func (h *HostAPIHandler) hasExtensionChildReceipt(ctx context.Context, info *session.Info, owner string) (bool, error) {
	if owner == "" || info.Lineage == nil || info.Lineage.ParentSessionID == "" || h.children.store == nil {
		return false, nil
	}
	rows, err := h.children.store.ListSessions(ctx, store.SessionListQuery{
		ID: info.ID, WorkspaceID: info.WorkspaceID, ReadScope: store.ReadScope{ProfileID: hostAPIProfileID(ctx)},
		Archive: store.SessionArchiveInclude,
	})
	if err != nil || len(rows) != 1 {
		return false, err
	}
	return extensionChildReceiptMatches(rows[0].AnnotationIntent, info.Lineage, owner), nil
}

func extensionChildReceiptMatches(raw string, lineage *store.SessionLineage, owner string) bool {
	if owner == "" || lineage == nil || lineage.ParentSessionID == "" || raw == "" {
		return false
	}
	var receipt childCreationReceipt
	err := json.Unmarshal([]byte(raw), &receipt)
	return err == nil && receipt.Owner == owner && receipt.Intent.ParentID == lineage.ParentSessionID &&
		receipt.Intent.Agent != ""
}

func sessionAnnotationExpectedKey(raw json.RawMessage, key *string) (string, error) {
	if key != nil {
		if strings.TrimSpace(*key) == "" {
			return "", invalidParamsRPCError(errors.New("expect_key must be a key or null"))
		}
		return *key, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return "", invalidParamsRPCError(err)
	}
	if _, ok := fields["expect_key"]; !ok {
		return "", invalidParamsRPCError(errors.New("expect_key is required"))
	}
	return "", nil
}
