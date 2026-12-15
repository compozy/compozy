package profile

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/store/globaldb"
)

type selectionStore struct{ manager *Manager }

var _ SelectionStore = (*selectionStore)(nil)

func (m *Manager) ListSelections(ctx context.Context) ([]Selection, error) {
	return m.selections.List(ctx)
}

// ActiveProfileName returns the installation-wide profile whose config layer is active.
//
// The answer is the remembered choice's name, not a work-ownership decision. A profile an
// unfinished lifecycle operation still reserves cannot own new sessions or agents — that
// gate stays in Resolve, which every work path goes through — but the profile still owns
// its config layer, and the daemon has to read that layer to reconcile its runtime. A
// reservation therefore never fails this read: the operation settles on its own schedule
// and the layer applies as soon as the profile's directory carries it.
//
// The default profile owns no layer and an archived remembered choice falls back to it, so
// both answer with an empty name. Callers that load config layers skip WithProfile then.
//
// The read side of nameMu is held for the whole lookup, so the name this answers with is the
// name whose directory the caller will read. A rename takes the write side across the database
// update and the filesystem move, so no read observes the window where the database carries
// the new name while the layer still lives under the previous directory name.
func (m *Manager) ActiveProfileName(ctx context.Context) (string, error) {
	if ctx == nil {
		return "", errors.New("profile: active profile context is required")
	}
	m.nameMu.RLock()
	defer m.nameMu.RUnlock()
	remembered, found, err := m.rememberedSelection(ctx, Lens{Kind: SelectionLensGlobal})
	if err != nil {
		return "", err
	}
	if !found || remembered.ID == defaultProfileID || remembered.State == StateArchived {
		return "", nil
	}
	return strings.TrimSpace(remembered.Name), nil
}

func (m *Manager) PutSelection(ctx context.Context, selection Selection) error {
	return m.selections.Put(ctx, selection)
}

// rememberedSelection returns the profile the installation remembers for one lens.
// It answers the same choice the resolution reads, without the availability check that
// rejects a profile reserved by an unfinished lifecycle operation.
func (m *Manager) rememberedSelection(ctx context.Context, lens Lens) (Profile, bool, error) {
	selection, found, err := m.selections.Get(ctx, lens.Kind, lens.WorkspaceID)
	if err != nil {
		return Profile{}, false, err
	}
	if !found {
		return Profile{}, false, nil
	}
	remembered, err := getProfileByID(ctx, m.store.ReadDB(), selection.ProfileID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Profile{}, false, nil
		}
		return Profile{}, false, err
	}
	return remembered, true, nil
}

func (s *selectionStore) Get(
	ctx context.Context,
	lens SelectionLens,
	workspaceID string,
) (Selection, bool, error) {
	if err := requireContext(ctx, "get selection"); err != nil {
		return Selection{}, false, err
	}
	validated, err := normalizeSelectionLens(lens, workspaceID)
	if err != nil {
		return Selection{}, false, err
	}
	var selection Selection
	err = s.manager.store.ReadDB().QueryRowContext(
		ctx,
		`SELECT lens, workspace_id, profile_id FROM profile_selections WHERE lens = ? AND workspace_id = ?`,
		validated.Lens,
		validated.WorkspaceID,
	).Scan(&selection.Lens, &selection.WorkspaceID, &selection.ProfileID)
	if errors.Is(err, sql.ErrNoRows) {
		return Selection{}, false, nil
	}
	if err != nil {
		return Selection{}, false, fmt.Errorf("profile: get selection: %w", err)
	}
	return selection, true, nil
}

func (s *selectionStore) List(ctx context.Context) (selections []Selection, err error) {
	if ctx == nil {
		return nil, errors.New("profile: list selections context is required")
	}
	rows, err := s.manager.store.ReadDB().QueryContext(
		ctx,
		`SELECT lens, workspace_id, profile_id FROM profile_selections ORDER BY lens, workspace_id`,
	)
	if err != nil {
		return nil, fmt.Errorf("profile: list selections: %w", err)
	}
	defer func() {
		if closeErr := rows.Close(); closeErr != nil {
			err = errors.Join(err, fmt.Errorf("profile: close selection rows: %w", closeErr))
		}
	}()
	selections = make([]Selection, 0)
	for rows.Next() {
		var selection Selection
		if err := rows.Scan(&selection.Lens, &selection.WorkspaceID, &selection.ProfileID); err != nil {
			return nil, fmt.Errorf("profile: scan selection: %w", err)
		}
		selections = append(selections, selection)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("profile: iterate selections: %w", err)
	}
	return selections, nil
}

func (s *selectionStore) Put(ctx context.Context, selection Selection) error {
	validated, err := normalizeSelectionLens(selection.Lens, selection.WorkspaceID)
	if err != nil {
		return err
	}
	profileID := strings.TrimSpace(selection.ProfileID)
	if profileID == "" || profileID == "@all" {
		return fmt.Errorf("%w: selection requires a real profile id", ErrInvalidInput)
	}
	var selected Profile
	err = s.manager.write(ctx, "put profile selection", func(exec globaldb.ProfileWriteExecutor) error {
		profile, err := getProfileByID(ctx, exec, profileID)
		if err != nil {
			return err
		}
		if err := ensureAvailable(ctx, exec, profile, true); err != nil {
			return err
		}
		selected = profile
		_, err = exec.ExecContext(
			ctx,
			`INSERT INTO profile_selections (lens, workspace_id, profile_id, updated_at)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(lens, workspace_id) DO UPDATE SET profile_id = excluded.profile_id, updated_at = excluded.updated_at`,
			validated.Lens,
			validated.WorkspaceID,
			profile.ID,
			formatTimestamp(s.manager.now()),
		)
		if err != nil {
			return fmt.Errorf("profile: put selection: %w", err)
		}
		return supersedeWorkspaceSelections(ctx, exec, validated.Lens)
	})
	if err != nil {
		return err
	}
	s.manager.recordEvent(eventspkg.ProfileSelectionChanged, selected, "")
	return nil
}

func (s *selectionStore) SweepProfile(ctx context.Context, profileID string) error {
	profileID = strings.TrimSpace(profileID)
	if profileID == "" {
		return fmt.Errorf("%w: profile id is required", ErrInvalidInput)
	}
	if err := s.manager.write(ctx, "sweep profile selections", func(exec globaldb.ProfileWriteExecutor) error {
		if _, err := exec.ExecContext(
			ctx,
			`DELETE FROM profile_selections WHERE profile_id = ?`,
			profileID,
		); err != nil {
			return fmt.Errorf("profile: sweep selections: %w", err)
		}
		return nil
	}); err != nil {
		return err
	}
	return nil
}

func normalizeSelectionLens(lens SelectionLens, workspaceID string) (Selection, error) {
	l := Lens{Kind: lens, WorkspaceID: strings.TrimSpace(workspaceID)}
	if err := l.Validate(); err != nil {
		return Selection{}, err
	}
	return Selection{Lens: l.Kind, WorkspaceID: l.WorkspaceID}, nil
}

// supersedeWorkspaceSelections clears the per-workspace slots when the Global choice is written.
// Profile selection is one choice shared by every workspace (#792), so an explicit new choice
// replaces the slots the CLI still honors as a deprecation shim until v0.5.0.
func supersedeWorkspaceSelections(ctx context.Context, exec globaldb.ProfileWriteExecutor, lens SelectionLens) error {
	if lens != SelectionLensGlobal {
		return nil
	}
	if _, err := exec.ExecContext(
		ctx, `DELETE FROM profile_selections WHERE lens = ?`, string(SelectionLensWorkspace),
	); err != nil {
		return fmt.Errorf("profile: supersede workspace selections: %w", err)
	}
	return nil
}
