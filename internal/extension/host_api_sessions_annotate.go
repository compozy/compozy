package extensionpkg

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	apicontract "github.com/compozy/compozy/internal/api/contract"
	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/subprocess"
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
	target, err := h.invocationSession(ctx, params.InvocationID)
	if err != nil {
		return nil, err
	}

	if params.RequireChildEligible {
		if h.children.manager == nil {
			return nil, unavailableRPCError(errors.New("child session manager is not configured"))
		}
		if err := h.checkChildParent(ctx, target); err != nil {
			return nil, err
		}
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
