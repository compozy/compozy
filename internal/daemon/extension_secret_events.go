package daemon

import (
	"context"
	"errors"

	actorpkg "github.com/compozy/compozy/internal/actor"
	"github.com/compozy/compozy/internal/api/contract"
	eventspkg "github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

func (s *daemonExtensionService) recordExtensionSecretsUpdatedEvent(
	ctx context.Context,
	actor actorpkg.Context,
	key extensionpkg.InstanceKey,
	payload contract.ExtensionSecretsPayload,
) error {
	count := len(payload.BoundEnvKeys)
	return s.recordExtensionSecretsEvent(ctx, eventspkg.ExtensionSecretsUpdated, actor, key, &count)
}

func (s *daemonExtensionService) recordExtensionSecretsFailedEvent(
	ctx context.Context,
	actor actorpkg.Context,
	key extensionpkg.InstanceKey,
) error {
	return s.recordExtensionSecretsEvent(ctx, eventspkg.ExtensionSecretsUpdateFailed, actor, key, nil)
}

func (s *daemonExtensionService) recordExtensionSecretsEvent(
	ctx context.Context,
	eventType string,
	actor actorpkg.Context,
	key extensionpkg.InstanceKey,
	boundCount *int,
) error {
	key = key.Normalize()
	return s.recordCanonicalExtensionLifecycleEvent(ctx, actor, extensionpkg.LifecycleEvent{
		Type: eventType, ExtensionName: key.Name, WorkspaceID: key.WorkspaceID, BoundCount: boundCount,
	})
}

func isExtensionSecretValidationRefusal(err error) bool {
	return errors.Is(err, extensionpkg.ErrExtensionEnvBindingInvalid) ||
		errors.Is(err, extensionpkg.ErrExtensionEnvBindingUndeclared) ||
		errors.Is(err, extensionpkg.ErrExtensionEnvBindingDangling)
}
