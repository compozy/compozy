package browser

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/compozy/compozy/internal/store/globaldb"
)

type profileFixture struct {
	queue   *globaldb.BrowserPurges
	rows    []ProfileRecord
	staged  map[string][]PartitionPurge
	pending []PartitionPurge
}

func (f *profileFixture) Profiles(_ context.Context, id string) ([]ProfileRecord, error) {
	var out []ProfileRecord
	for _, p := range f.rows {
		if p.ProfileID == id {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *profileFixture) InsertProfile(_ context.Context, p ProfileRecord) error {
	f.rows = append(f.rows, p)
	return nil
}

func (f *profileFixture) ClearBrowserProfile(
	_ context.Context,
	p ProfileRecord,
	remove bool,
	purge *PartitionPurge,
) error {
	if purge != nil {
		f.pending = append(f.pending, *purge)
	}
	i := slices.Index(f.rows, p)
	if remove {
		f.rows = slices.Delete(f.rows, i, i+1)
	} else {
		f.rows[i].Generation++
	}
	return nil
}
func (f *profileFixture) Stage(_ context.Context, rows []PartitionPurge) error {
	if f.staged == nil {
		f.staged = make(map[string][]PartitionPurge)
	}
	for _, p := range rows {
		f.staged[p.WorkspaceID] = append(f.staged[p.WorkspaceID], p)
	}
	return nil
}
func (f *profileFixture) FinishStage(_ context.Context, ws string, commit bool) error {
	if commit {
		f.pending = append(f.pending, f.staged[ws]...)
	}
	delete(f.staged, ws)
	return nil
}
func (f *profileFixture) StagedWorkspaces(context.Context) ([]string, error) {
	var ids []string
	for id := range f.staged {
		ids = append(ids, id)
	}
	return ids, nil
}
func (f *profileFixture) Enqueue(_ context.Context, p PartitionPurge) error {
	f.pending = append(f.pending, p)
	return nil
}
func (f *profileFixture) Pending(ctx context.Context) ([]PartitionPurge, error) {
	if f.queue == nil {
		return f.pending, nil
	}
	rows, err := f.queue.Pending(ctx)
	if err != nil {
		return nil, err
	}
	all := slices.Clone(f.pending)
	for _, row := range rows {
		all = append(all, PartitionPurge(row))
	}
	return all, nil
}
func (f *profileFixture) Acknowledge(ctx context.Context, id string) error {
	if f.queue != nil && !slices.ContainsFunc(f.pending, func(row PartitionPurge) bool { return row.ID == id }) {
		return f.queue.Acknowledge(ctx, id)
	}
	f.pending = slices.DeleteFunc(f.pending, func(p PartitionPurge) bool { return p.ID == id })
	return nil
}

func TestProfileManager(t *testing.T) {
	t.Parallel()
	a := Actor{Kind: ActorHuman, ID: "operator", ProfileID: "p", WorkspaceID: "w", IsOperator: true}
	t.Run("Should reserve the built-in agent profile outside the named profile limit", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		f := &profileFixture{}
		m := ProfileManager{Profiles: f, Purges: f}
		_, err := m.CreateProfile(ctx, a, CreateProfileRequest{ID: profileAgents, Name: "Personal"})
		requireCode(t, err, ErrorCodeInvalidRequest)
		var workers sync.WaitGroup
		for range 4 {
			workers.Go(func() {
				id, err := m.agentProfile(ctx, a, true)
				if err != nil || id != profileAgents {
					t.Errorf("Agent profile = %q, error = %v", id, err)
				}
			})
		}
		workers.Wait()
		if len(f.rows) != 2 || f.rows[0].Partition() == f.rows[1].Partition() {
			t.Fatal("Concurrent opens did not create one separate agent partition.")
		}
		for i := range MaxNamedProfiles {
			_, err := m.CreateProfile(ctx, a, CreateProfileRequest{ID: fmt.Sprintf("qa-%d", i), Name: "QA"})
			requireOK(t, err)
		}
		_, err = m.CreateProfile(ctx, a, CreateProfileRequest{ID: "extra", Name: "QA"})
		requireCode(t, err, ErrorCodeProfileLimitReached)
	})
	t.Run("Should isolate named profiles by owner and exclude virtual profiles from storage", func(t *testing.T) {
		t.Parallel()
		f := &profileFixture{}
		m := ProfileManager{Profiles: f, Purges: f}
		for _, owner := range []string{"p", "q"} {
			actor := a
			actor.ProfileID = owner
			for i := range 24 {
				_, err := m.CreateProfile(
					t.Context(),
					actor,
					CreateProfileRequest{ID: fmt.Sprintf("qa-%d", i), Name: "QA"},
				)
				requireOK(t, err)
			}
			_, err := m.CreateProfile(t.Context(), actor, CreateProfileRequest{ID: "overflow", Name: "Overflow"})
			requireCode(t, err, ErrorCodeProfileLimitReached)
			_, err = m.OpenProfile(t.Context(), actor, OpenRequest{Ephemeral: true})
			requireOK(t, err)
		}
		if len(f.rows) != 50 || f.rows[0].Partition() == f.rows[25].Partition() ||
			f.rows[1].Partition() == f.rows[26].Partition() {
			t.Fatal("unexpected profile scope or count")
		}
		if WorkspaceStorageID("p", "@user") != "user-p" {
			t.Fatal("incorrect storage scope")
		}
	})
	t.Run(
		"Should keep staged removals private and fence a committed purge until successful acknowledgement",
		func(t *testing.T) {
			t.Parallel()
			f := &profileFixture{}
			m := ProfileManager{Profiles: f, Purges: f}
			ctx := t.Context()
			p, err := m.OpenProfile(ctx, a, OpenRequest{})
			requireOK(t, err)
			for _, present := range []bool{true, false} {
				row := purgeRow(p)
				row.WorkspaceID = "w"
				requireOK(t, f.Stage(ctx, []PartitionPurge{row}))
				if len(f.pending) != 0 {
					t.Fatal("premature dispatch")
				}
				requireOK(t, m.RecoverPurges(ctx, func(context.Context, string) (bool, error) { return present, nil }))
				if present && len(f.pending) != 0 {
					t.Fatal("rollback dispatched")
				}
			}
			requireCode(t, m.CanAttach(ctx, p.Partition()), ErrorCodeDesktopUnavailable)
			id := f.pending[0].ID
			requireOK(t, m.AcknowledgePurge(ctx, id, false))
			requireCode(t, m.CanAttach(ctx, p.Partition()), ErrorCodeDesktopUnavailable)
			for range 2 {
				requireOK(t, m.AcknowledgePurge(ctx, id, true))
			}
			requireOK(t, m.CanAttach(ctx, p.Partition()))
			requireOK(t, m.ClearProfile(ctx, a, "default"))
			if f.rows[0].Generation != 2 || len(f.pending) != 1 {
				t.Fatal("clear did not fence old generation")
			}
		},
	)
}
func TestProfileValidation(t *testing.T) {
	t.Parallel()
	_, err := ValidateProfile("default", "qa", false)
	requireCode(t, err, ErrorCodeProfileImmutable)
	_, err = ValidateProfile("", "qa", true)
	requireCode(t, err, ErrorCodeInvalidRequest)
}
