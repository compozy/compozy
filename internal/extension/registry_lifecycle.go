package extensionpkg

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/store"
)

// IsEnabledForProfile returns the effective state for one installed or dev-linked extension.
// Enablement rows are exceptions: an absent row means enabled.
func (r *Registry) IsEnabledForProfile(name string, profileID string) (bool, error) {
	return r.IsEnabledForProfileContext(registryContext(), name, profileID)
}

// IsEnabledForProfileContext reads the effective enablement under the caller's context.
func (r *Registry) IsEnabledForProfileContext(ctx context.Context, name, profileID string) (bool, error) {
	if err := r.checkReady("read extension profile enablement"); err != nil {
		return false, err
	}
	trimmedName, err := normalizeExtensionName(name)
	if err != nil {
		return false, err
	}
	profileID, err = normalizeExtensionProfileID(profileID)
	if err != nil {
		return false, err
	}
	var enabled bool
	err = r.readDB.QueryRowContext(ctx, `
		SELECT COALESCE((
			SELECT enabled
			FROM extension_profile_enablement
			WHERE extension_name = ? AND profile_id = ?
		), 1)
		WHERE EXISTS (SELECT 1 FROM extensions WHERE name = ?)
		   OR EXISTS (SELECT 1 FROM extension_dev_links WHERE extension_name = ?)`,
		trimmedName,
		profileID,
		trimmedName,
		trimmedName,
	).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, &ExtensionNotFoundError{Name: trimmedName}
	}
	if err != nil {
		return false, fmt.Errorf("extension: read profile enablement for %q: %w", trimmedName, err)
	}
	return enabled, nil
}

// SetEnabledForProfile updates enablement and fences previous profile runtimes.
func (r *Registry) SetEnabledForProfile(name string, profileID string, enabled bool) error {
	if err := r.checkReady("update extension enabled state"); err != nil {
		return err
	}

	trimmedName, err := normalizeExtensionName(name)
	if err != nil {
		return err
	}
	profileID, err = normalizeExtensionProfileID(profileID)
	if err != nil {
		return err
	}
	nextLifecycleToken := ""
	if enabled {
		nextLifecycleToken, err = store.NewID("extstate")
		if err != nil {
			return fmt.Errorf("extension: generate lifecycle token for %q: %w", trimmedName, err)
		}
	}
	ctx := registryContext()
	if err := store.ExecuteWrite(ctx, r.db, func(ctx context.Context, tx *store.WriteTx) error {
		var exists bool
		if err := tx.QueryRowContext(
			ctx,
			`SELECT EXISTS(SELECT 1 FROM extensions WHERE name = ?)
			     OR EXISTS(SELECT 1 FROM extension_dev_links WHERE extension_name = ?)`,
			trimmedName,
			trimmedName,
		).Scan(&exists); err != nil {
			return fmt.Errorf("extension: check enabled-state target %q: %w", trimmedName, err)
		}
		if !exists {
			return &ExtensionNotFoundError{Name: trimmedName}
		}
		var updateErr error
		if enabled {
			if err := rotateEnabledLifecycleToken(ctx, tx, trimmedName, profileID, nextLifecycleToken); err != nil {
				return err
			}
			_, updateErr = tx.ExecContext(
				ctx,
				`DELETE FROM extension_profile_enablement WHERE extension_name = ? AND profile_id = ?`,
				trimmedName,
				profileID,
			)
		} else {
			_, updateErr = tx.ExecContext(
				ctx,
				`INSERT INTO extension_profile_enablement (extension_name, profile_id, enabled)
				 VALUES (?, ?, 0)
				 ON CONFLICT(extension_name, profile_id) DO UPDATE SET enabled = 0, supervisor_failure_json = ''`,
				trimmedName,
				profileID,
			)
		}
		if updateErr != nil {
			return fmt.Errorf("extension: update enabled state for %q: %w", trimmedName, updateErr)
		}
		return nil
	}); err != nil {
		return err
	}
	r.invalidateEnabledBundledNames()
	return nil
}

func rotateEnabledLifecycleToken(ctx context.Context, tx *store.WriteTx, name, profileID, token string) error {
	if usesProfileLifecycleToken(profileID) {
		if _, err := tx.ExecContext(ctx, `INSERT INTO extension_profile_lifecycle
			(extension_name, profile_id, lifecycle_token)
			SELECT e.name, p.id, ?3 FROM extensions e JOIN profiles p ON p.id = ?2 WHERE e.name = ?1
			ON CONFLICT (extension_name, profile_id) DO UPDATE SET lifecycle_token = excluded.lifecycle_token`,
			name, profileID, token,
		); err != nil {
			return fmt.Errorf("extension: rotate profile lifecycle token for %q: %w", name, err)
		}
		return nil
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE extensions SET lifecycle_token = ? WHERE name = ?`,
		token,
		name,
	); err != nil {
		return fmt.Errorf("extension: rotate lifecycle token for %q: %w", name, err)
	}
	return nil
}

// DisableIfLifecycleToken disables the default-profile runtime only when the
// persisted lifecycle owner still matches the instance requesting cleanup.
func (r *Registry) DisableIfLifecycleToken(
	name string,
	expectedToken string,
) (bool, error) {
	return r.disableIfLifecycleToken(registryContext(), name, expectedToken, "")
}

func (r *Registry) disableIfLifecycleToken(ctx context.Context, name, expectedToken, failure string) (bool, error) {
	if err := r.checkReady("conditionally disable extension"); err != nil {
		return false, err
	}
	trimmedName, err := normalizeExtensionName(name)
	if err != nil {
		return false, err
	}
	nextToken, err := store.NewID("extstate")
	if err != nil {
		return false, fmt.Errorf("extension: generate lifecycle token for %q: %w", trimmedName, err)
	}
	disabled := false
	if err := store.ExecuteWrite(ctx, r.db, func(ctx context.Context, tx *store.WriteTx) error {
		disabled = false
		result, err := tx.ExecContext(
			ctx,
			`UPDATE extensions SET lifecycle_token = ? WHERE name = ? AND lifecycle_token = ?`,
			nextToken,
			trimmedName,
			strings.TrimSpace(expectedToken),
		)
		if err != nil {
			return fmt.Errorf("extension: conditionally fence %q: %w", trimmedName, err)
		}
		rows, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("extension: inspect conditional disable for %q: %w", trimmedName, err)
		}
		if rows == 0 {
			return nil
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO extension_profile_enablement (extension_name, profile_id, enabled, supervisor_failure_json)
			 VALUES (?, ?, 0, ?)
			 ON CONFLICT(extension_name, profile_id) DO UPDATE SET enabled = 0,
			 supervisor_failure_json = excluded.supervisor_failure_json`,
			trimmedName,
			store.DefaultProfileID, failure,
		); err != nil {
			return fmt.Errorf("extension: disable default profile for %q: %w", trimmedName, err)
		}
		disabled = true
		return nil
	}); err != nil {
		return false, err
	}
	if !disabled {
		return false, nil
	}
	r.invalidateEnabledBundledNames()
	return true, nil
}

// The installation component fences replacements, including packages whose
// profile-specific enablement has never been changed.
const profileLifecycleExpression = `COALESCE(NULLIF(e.installation_token, ''), e.installed_at) || ':' || COALESCE(l.lifecycle_token, '')`

func usesProfileLifecycleToken(profileID string) bool {
	return profileID != "" && profileID != store.DefaultProfileID
}

func (r *Registry) profileLifecycleToken(ctx context.Context, name, profileID string) (string, error) {
	var token string
	err := r.readDB.QueryRowContext(ctx, `SELECT `+profileLifecycleExpression+`
		FROM extensions e
		LEFT JOIN extension_profile_lifecycle l ON l.extension_name = e.name AND l.profile_id = ?1
		LEFT JOIN extension_profile_enablement p ON p.extension_name = e.name AND p.profile_id = ?1
		WHERE e.name = ?2 AND COALESCE(p.enabled, 1) = 1`, profileID, name).Scan(&token)
	if err != nil {
		return "", fmt.Errorf("extension: read lifecycle token for %q in profile %q: %w", name, profileID, err)
	}
	return token, err
}

// DisableProfileIfLifecycleToken records a crashed profile without rotating the shared
// installation token used by healthy runtimes in the other profiles.
func (r *Registry) DisableProfileIfLifecycleToken(
	ctx context.Context,
	name, profileID, expectedToken string,
) (bool, error) {
	return r.disableProfileIfLifecycleToken(ctx, name, profileID, expectedToken, "")
}

func (r *Registry) disableProfileIfLifecycleToken(
	ctx context.Context,
	name, profileID, expectedToken, failure string,
) (bool, error) {
	if !usesProfileLifecycleToken(strings.TrimSpace(profileID)) {
		return r.disableIfLifecycleToken(ctx, name, expectedToken, failure)
	}
	if err := r.checkReady("conditionally disable extension profile"); err != nil {
		return false, err
	}
	name, err := normalizeExtensionName(name)
	if err != nil {
		return false, err
	}
	profileID, err = normalizeExtensionProfileID(profileID)
	if err != nil {
		return false, err
	}
	disabled := false
	if err := store.ExecuteWrite(ctx, r.db, func(ctx context.Context, tx *store.WriteTx) error {
		result, err := tx.ExecContext(
			ctx,
			`INSERT INTO extension_profile_enablement (extension_name, profile_id, enabled, supervisor_failure_json)
			SELECT e.name, ?1, 0, ?4 FROM extensions e
			LEFT JOIN extension_profile_lifecycle l ON l.extension_name = e.name AND l.profile_id = ?1
			LEFT JOIN extension_profile_enablement p ON p.extension_name = e.name AND p.profile_id = ?1
			WHERE e.name = ?2 AND COALESCE(p.enabled, 1) = 1 AND `+profileLifecycleExpression+` = ?3
			ON CONFLICT(extension_name, profile_id) DO UPDATE SET enabled = 0,
			 supervisor_failure_json = excluded.supervisor_failure_json`,
			profileID, name, strings.TrimSpace(expectedToken), failure,
		)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		disabled = count > 0
		return err
	}); err != nil {
		return false, fmt.Errorf("extension: conditionally disable %q in profile %q: %w", name, profileID, err)
	}
	if disabled {
		r.invalidateEnabledBundledNames()
	}
	return disabled, nil
}

func normalizeExtensionProfileID(profileID string) (string, error) {
	trimmed := strings.TrimSpace(profileID)
	if trimmed == "" {
		return "", errors.New("extension: profile id is required")
	}
	return trimmed, nil
}

func (r *Registry) checkReady(action string) error {
	if r == nil {
		return errors.New("extension: registry is required")
	}
	if r.db == nil {
		return fmt.Errorf("extension: %s database is required", action)
	}
	return nil
}
