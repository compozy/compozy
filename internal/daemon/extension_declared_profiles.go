package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	actorpkg "github.com/compozy/compozy/internal/actor"
	eventspkg "github.com/compozy/compozy/internal/events"
	extensionpkg "github.com/compozy/compozy/internal/extension"
	profilepkg "github.com/compozy/compozy/internal/profile"
)

func reconcileDeclaredExtensionProfiles(
	ctx context.Context,
	profiles *profilepkg.Manager,
	registry *extensionpkg.Registry,
	logger *slog.Logger,
) error {
	if profiles == nil || registry == nil {
		return nil
	}
	installed, err := registry.List()
	if err != nil {
		return fmt.Errorf("daemon: list extensions for declared profiles: %w", err)
	}
	for infoIndex := range installed {
		manifestPath := strings.TrimSpace(installed[infoIndex].ManifestPath)
		if manifestPath == "" {
			continue
		}
		manifest, err := extensionpkg.LoadManifest(extensionpkg.PackageRootFromManifest(manifestPath))
		if err != nil {
			logger.Warn(
				"daemon: skip declared profiles from invalid extension",
				"extension",
				installed[infoIndex].Name,
				"error",
				err,
			)
			continue
		}
		if len(manifest.Profiles) == 0 {
			continue
		}
		if _, err := extensionpkg.ApplyDeclaredProfiles(ctx, profiles, manifest); err != nil {
			err = fmt.Errorf("daemon: reconcile extension %q declared profiles: %w", installed[infoIndex].Name, err)
			if ctx.Err() != nil {
				return err
			}
			// The next start tries again. The profiles of the other extensions are independent.
			logger.WarnContext(ctx, "daemon: skip declared profiles of extension", "error", err)
		}
	}
	return nil
}

func (s *daemonExtensionService) recordDeclaredProfileCreatedEvents(
	ctx context.Context,
	actor actorpkg.Context,
	extensionName string,
	results []extensionpkg.DeclaredProfileApplyResult,
) error {
	events := make([]extensionpkg.LifecycleEvent, 0, len(results))
	for _, result := range results {
		if !result.Created {
			continue
		}
		events = append(events, extensionpkg.LifecycleEvent{
			Type: eventspkg.ExtensionProfileCreated, ExtensionName: extensionName,
			ProfileID: result.Profile.ID, ProfileName: result.Profile.Name,
		})
	}
	return s.recordCanonicalExtensionLifecycleEvents(ctx, actor, events...)
}
