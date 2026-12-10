package extensionpkg

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"

	extensioncontract "github.com/compozy/compozy/internal/extension/contract"
	"github.com/compozy/compozy/internal/retired"
)

const unknownHostAPIPermissionMessage = "unknown Host API permission"

var (
	ErrExtensionKindRemoved = errors.New("extension_kind_removed")

	warnedRetiredExtensionPerms sync.Map
)

func validateProvideCapabilities(values []string) error {
	valid := make([]string, 0)
	for _, contract := range extensioncontract.ProvideCapabilityContracts() {
		valid = append(valid, contract.Provide)
	}
	slices.Sort(valid)
	for idx, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "connectivity.provider" {
			return fmt.Errorf("%w: %w", ErrExtensionKindRemoved, &ManifestValidationError{
				Field: fmt.Sprintf("capabilities.provides[%d]", idx), Value: value,
				Message: "Connectivity providers were removed. See https://compozy.com/docs/computers.",
			})
		}
		if slices.Contains(valid, trimmed) {
			continue
		}
		if retired.IsRetired(retired.Permission, trimmed) {
			warnRetiredExtensionPermissionOnce("", trimmed)
			continue
		}
		return &ManifestValidationError{
			Field:   fmt.Sprintf("capabilities.provides[%d]", idx),
			Value:   value,
			Message: fmt.Sprintf("unknown provide capability; valid values: %s", strings.Join(valid, ", ")),
		}
	}
	return nil
}

func validatePermissionMethods(values []string) error {
	valid := extensioncontract.PermissionMethods()
	for idx, value := range values {
		trimmed := strings.TrimSpace(value)
		if slices.Contains(valid, trimmed) {
			continue
		}
		if retired.IsRetired(retired.Permission, trimmed) {
			warnRetiredExtensionPermissionOnce("", trimmed)
			continue
		}
		return &ManifestValidationError{
			Field:   fmt.Sprintf("permissions.requires[%d]", idx),
			Value:   value,
			Message: unknownHostAPIPermissionMessage,
		}
	}
	return nil
}

// FilterRetiredManifestPermissions drops permanently retired permissions absent from the
// live Host API permission catalog and emits one warning per extension and permission.
func FilterRetiredManifestPermissions(extensionName string, values []string) (active []string, dropped []string) {
	if len(values) == 0 {
		return nil, nil
	}
	active = make([]string, 0, len(values))
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if _, live := extensioncontract.PermissionContractForMethod(trimmed); live {
			active = append(active, value)
			continue
		}
		if retired.IsRetired(retired.Permission, trimmed) {
			if !slices.Contains(dropped, trimmed) {
				dropped = append(dropped, trimmed)
			}
			warnRetiredExtensionPermissionOnce(extensionName, trimmed)
			continue
		}
		active = append(active, value)
	}
	return active, dropped
}

func warnRetiredExtensionPermissionOnce(extensionName, permission string) {
	owner := strings.TrimSpace(extensionName)
	key := owner + "\x00" + strings.TrimSpace(permission)
	if _, loaded := warnedRetiredExtensionPerms.LoadOrStore(key, struct{}{}); loaded {
		return
	}
	message := fmt.Sprintf("warning: ignoring retired extension permission %s", permission)
	if owner != "" {
		message = fmt.Sprintf("warning: extension %q: ignoring retired permission %s", owner, permission)
	}
	slog.Warn(
		"retired.reference_ignored",
		"owner", "extension:"+owner,
		"surface", string(retired.Permission),
		"permission", permission,
		"message", message,
	)
}
