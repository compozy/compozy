package profile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

func (m *Manager) Resolve(ctx context.Context, in ResolveInput) (Resolution, error) {
	return resolveProfile(ctx, m.store.ReadDB(), in)
}

// ResolveOffline reads the same selection as the daemon from a read-only catalog.
func ResolveOffline(ctx context.Context, db *sql.DB, requested string) (Resolution, error) {
	return resolveProfile(ctx, db, ResolveInput{Flag: requested, Lens: Lens{Kind: SelectionLensGlobal}})
}

func resolveProfile(ctx context.Context, q queryer, in ResolveInput) (Resolution, error) {
	if ctx == nil {
		return Resolution{}, errors.New("profile: resolve context is required")
	}
	if err := in.Lens.Validate(); err != nil {
		return Resolution{}, err
	}
	flag := strings.TrimSpace(in.Flag)
	env := strings.TrimSpace(in.Env)
	sessionProfileID := strings.TrimSpace(in.SessionProfileID)
	if sessionProfileID != "" {
		profile, err := getProfileByID(ctx, q, sessionProfileID)
		if err != nil {
			return Resolution{}, err
		}
		if (flag != "" && flag != profile.Name) || (env != "" && env != profile.Name) {
			return Resolution{}, domainError(
				"profile_session_conflict",
				fmt.Sprintf("session is bound to profile %q", profile.Name),
				"drop the profile flag or environment override; the session decides",
				ErrSessionConflict,
			)
		}
		if err := ensureAvailable(ctx, q, profile, true); err != nil {
			return Resolution{}, err
		}
		return Resolution{Profile: profile, Source: ResolutionSourceSession}, nil
	}
	if flag != "" {
		return resolveExplicit(ctx, q, flag, ResolutionSourceFlag)
	}
	if env != "" {
		return resolveExplicit(ctx, q, env, ResolutionSourceEnv)
	}
	selection, found, err := readSelection(ctx, q, Selection{Lens: in.Lens.Kind, WorkspaceID: in.Lens.WorkspaceID})
	if err != nil {
		return Resolution{}, err
	}
	if !found {
		return resolveDefault(ctx, q, ResolutionNoteNoRememberedChoice)
	}
	remembered, err := getProfileByID(ctx, q, selection.ProfileID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return resolveDefault(ctx, q, ResolutionNoteNoRememberedChoice)
		}
		return Resolution{}, err
	}
	if remembered.State == StateArchived {
		return resolveDefault(ctx, q, ResolutionNoteArchivedRememberedFallback)
	}
	if err := ensureAvailable(ctx, q, remembered, false); err != nil {
		return Resolution{}, err
	}
	return Resolution{Profile: remembered, Source: ResolutionSourceRemembered}, nil
}

func resolveExplicit(
	ctx context.Context,
	q queryer,
	name string,
	source ResolutionSource,
) (Resolution, error) {
	profile, err := getProfileByName(ctx, q, name)
	if err != nil {
		return Resolution{}, err
	}
	if err := ensureAvailable(ctx, q, profile, true); err != nil {
		return Resolution{}, err
	}
	return Resolution{Profile: profile, Source: source}, nil
}

func resolveDefault(ctx context.Context, q queryer, note ResolutionNote) (Resolution, error) {
	profile, err := getProfileByID(ctx, q, defaultProfileID)
	if err != nil {
		return Resolution{}, err
	}
	if err := ensureAvailable(ctx, q, profile, true); err != nil {
		return Resolution{}, err
	}
	return Resolution{Profile: profile, Source: ResolutionSourceDefault, Note: note}, nil
}

func ensureAvailable(ctx context.Context, q queryer, profile Profile, rejectArchived bool) error {
	if rejectArchived && profile.State == StateArchived {
		return domainError(
			"profile_archived",
			fmt.Sprintf("profile %q is archived", profile.Name),
			"run compozy profile unarchive "+profile.Name,
			ErrArchived,
		)
	}
	var operationID string
	err := q.QueryRowContext(
		ctx,
		`SELECT id FROM profile_lifecycle_ops WHERE profile_id = ? AND status <> 'done' ORDER BY created_at LIMIT 1`,
		profile.ID,
	).Scan(&operationID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("profile: check availability for %q: %w", profile.Name, err)
	}
	return domainError(
		"profile_unavailable",
		fmt.Sprintf("profile %q is reserved by lifecycle operation %s", profile.Name, operationID),
		"run compozy profile ops and retry the operation",
		ErrUnavailable,
	)
}
