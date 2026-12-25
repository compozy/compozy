package soul_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	actorpkg "github.com/compozy/compozy/internal/actor"
	compozyconfig "github.com/compozy/compozy/internal/config"
	executionpkg "github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/soul"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

func TestManagedSoulAuthoringServicePutValidateAndCAS(t *testing.T) {
	t.Parallel()

	t.Run("Should keep user scoped snapshots and history separate across profiles", func(t *testing.T) {
		t.Parallel()
		fixture := newAuthoringFixture(t)
		first := fixture.target
		first.WorkspaceID = ""
		first.ProfileID = "profile-authoring-first"
		second := first
		second.ProfileID = "profile-authoring-second"
		second.WorkspaceRoot = t.TempDir()
		second.AgentPath = writeAgentDefinition(t, second.WorkspaceRoot, "coder")
		body := validSoulBody("coder", "Separate profile history.")
		one, err := fixture.service.Put(fixture.ctx, soul.PutRequest{Target: first, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		two, err := fixture.service.Put(fixture.ctx, soul.PutRequest{Target: second, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		if one.Snapshot.ID == two.Snapshot.ID || one.Snapshot.ProfileID != first.ProfileID ||
			two.Snapshot.ProfileID != second.ProfileID {
			t.Fatalf("profile snapshots collided: %#v %#v", one.Snapshot, two.Snapshot)
		}
		for _, target := range []soul.AuthoringTarget{first, second} {
			history, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: target})
			if err != nil || len(history.Revisions) != 1 || history.Revisions[0].ProfileID != target.ProfileID {
				t.Fatalf("profile history: %#v %v", history, err)
			}
		}
		if err := fixture.service.PurgeAgentHistory(
			fixture.ctx,
			soul.WorkspaceRef{ProfileID: first.ProfileID},
			"coder",
			first.AgentPath,
		); err != nil {
			t.Fatal(err)
		}
		empty, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: first})
		if err != nil || len(empty.Revisions) != 0 {
			t.Fatalf("purged history: %#v %v", empty, err)
		}
		kept, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: second})
		if err != nil || len(kept.Revisions) != 1 || kept.Revisions[0].ID != two.Revision.ID {
			t.Fatalf("other profile history: %#v %v", kept, err)
		}
	})

	t.Run("Should preserve context cancellation across validation parsing", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		ctx := &cancelAfterFirstErrContext{Context: fixture.ctx}
		body := validSoulBody("coder", "Cancellation must not become validation failure.")

		_, err := fixture.service.Validate(ctx, soul.ValidateRequest{
			Target: fixture.target,
			Body:   &body,
		})
		if err == nil {
			t.Fatal("Validate(canceled) error = nil, want context cancellation")
		}
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Validate(canceled) error = %v, want context.Canceled", err)
		}
		if errors.Is(err, soul.ErrInvalid) {
			t.Fatalf("Validate(canceled) error = %v, must not be classified as ErrInvalid", err)
		}
	})

	t.Run("Should preserve parser configuration errors across validation", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		body := validSoulBody("coder", "Configuration failures must not become validation failures.")
		target := fixture.target
		target.Config = compozyconfig.SoulConfig{
			Enabled:                true,
			MaxBodyBytes:           4096,
			ContextProjectionBytes: 0,
		}

		_, err := fixture.service.Validate(fixture.ctx, soul.ValidateRequest{
			Target: target,
			Body:   &body,
		})
		if err == nil {
			t.Fatal("Validate(invalid config) error = nil, want config validation error")
		}
		if !strings.Contains(err.Error(), "agents.soul.context_projection_bytes") {
			t.Fatalf("Validate(invalid config) error = %v, want config validation", err)
		}
		if errors.Is(err, soul.ErrInvalid) {
			t.Fatalf("Validate(invalid config) error = %v, must not be classified as ErrInvalid", err)
		}
	})

	t.Run("Should reject nil authoring store", func(t *testing.T) {
		t.Parallel()

		if _, err := soul.NewManagedSoulAuthoringService(nil); err == nil ||
			!strings.Contains(err.Error(), "soul: authoring store is required") {
			t.Fatalf("NewManagedSoulAuthoringService(nil) error = %v", err)
		}
	})

	t.Run("Should purge only revisions owned by the effective definition source", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		if err := fixture.db.DeleteSoulAgentHistory(
			fixture.ctx,
			"",
			"coder",
			"agents/coder/SOUL.md",
			"",
		); err == nil || !strings.Contains(err.Error(), "requires workspace id, agent name, and source path") {
			t.Fatalf("DeleteSoulAgentHistory(empty workspace) error = %v", err)
		}
		created, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   validSoulBody("coder", "Workspace source."),
			Actor:  soul.AuthoringIdentity{Kind: "user", Ref: "tester"},
			Origin: soul.AuthoringIdentity{Kind: "api", Ref: "test"},
		})
		if err != nil {
			t.Fatalf("Put(workspace source) error = %v", err)
		}
		survivor := created.Revision
		survivor.ID = "srev-global-survivor"
		survivor.SourcePath = "agents/coder/SOUL.md"
		survivor.CreatedAt = survivor.CreatedAt.Add(time.Minute)
		if _, err := fixture.db.AppendSoulRevision(fixture.ctx, survivor); err != nil {
			t.Fatalf("AppendSoulRevision(global survivor) error = %v", err)
		}
		if err := fixture.service.PurgeAgentHistory(
			fixture.ctx,
			soul.WorkspaceRef{WorkspaceID: fixture.workspaceID},
			"coder",
			fixture.agentPath,
		); err != nil {
			t.Fatalf("PurgeAgentHistory() error = %v", err)
		}
		revisions, err := fixture.db.ListSoulRevisions(fixture.ctx, soul.RevisionListQuery{
			WorkspaceID: fixture.workspaceID,
			AgentName:   "coder",
		})
		if err != nil {
			t.Fatalf("ListSoulRevisions() error = %v", err)
		}
		if len(revisions) != 1 || revisions[0].ID != survivor.ID || revisions[0].SourcePath != survivor.SourcePath {
			t.Fatalf("surviving revisions = %#v, want only global source", revisions)
		}
	})

	t.Run("Should reject incomplete or untrusted purge targets", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		tests := []struct {
			name       string
			service    *soul.ManagedSoulAuthoringService
			ctx        context.Context
			workspace  string
			agentName  string
			sourcePath string
			wantError  string
		}{
			{
				name: "nil context", service: fixture.service,
				workspace: fixture.workspaceID, agentName: "coder", sourcePath: fixture.agentPath,
				wantError: "context is required",
			},
			{
				name: "nil service", ctx: fixture.ctx,
				workspace: fixture.workspaceID, agentName: "coder", sourcePath: fixture.agentPath,
				wantError: "store is required",
			},
			{
				name: "missing workspace and profile", service: fixture.service, ctx: fixture.ctx,
				agentName: "coder", sourcePath: fixture.agentPath,
				wantError: "workspace id or profile id is required",
			},
			{
				name: "missing agent", service: fixture.service, ctx: fixture.ctx,
				workspace: fixture.workspaceID, sourcePath: fixture.agentPath,
				wantError: "agent name is required",
			},
			{
				name: "non-agent source", service: fixture.service, ctx: fixture.ctx,
				workspace: fixture.workspaceID, agentName: "coder", sourcePath: fixture.soulPath,
				wantError: "requires an AGENT.md source path",
			},
			{
				name: "outside agents root", service: fixture.service, ctx: fixture.ctx,
				workspace: fixture.workspaceID, agentName: "coder",
				sourcePath: filepath.Join(t.TempDir(), "coder", compozyconfig.AgentDefinitionFileName),
				wantError:  "outside an agents root",
			},
		}
		for _, tc := range tests {
			t.Run("Should reject "+tc.name, func(t *testing.T) {
				t.Parallel()
				err := tc.service.PurgeAgentHistory(
					tc.ctx,
					soul.WorkspaceRef{WorkspaceID: tc.workspace},
					tc.agentName,
					tc.sourcePath,
				)
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("PurgeAgentHistory(invalid target) error = %v, want %q", err, tc.wantError)
				}
			})
		}
	})

	t.Run("Should validate and write SOUL content with snapshots and revisions", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		body := validSoulBody("coder", "Keep changes tight.")
		validation, err := fixture.service.Validate(fixture.ctx, soul.ValidateRequest{
			Target: fixture.target,
			Body:   &body,
		})
		if err != nil {
			t.Fatalf("Validate(body) error = %v", err)
		}
		if !validation.Soul.Valid || validation.Soul.Digest == "" {
			t.Fatalf("Validate(body).Soul = %#v, want valid digest", validation.Soul)
		}

		first, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   body,
			Actor:  soul.AuthoringIdentity{Kind: "human", Ref: "tester"},
			Origin: soul.AuthoringIdentity{Kind: "cli", Ref: "compozy agent soul write"},
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}
		if !first.Soul.Valid || !first.Soul.Present || first.Soul.Digest == "" {
			t.Fatalf("Put(create).Soul = %#v, want present valid digest", first.Soul)
		}
		if first.Snapshot.ID == "" || first.Snapshot.Digest != first.Soul.Digest {
			t.Fatalf("Put(create).Snapshot = %#v, want persisted current digest", first.Snapshot)
		}
		if first.Revision.Action != soul.RevisionActionPut ||
			first.Revision.PreviousDigest != "" ||
			first.Revision.NewDigest != first.Soul.Digest ||
			first.Revision.Body != body {
			t.Fatalf("Put(create).Revision = %#v, want create put revision", first.Revision)
		}
		assertFileContent(t, fixture.soulPath, body)

		updatedBody := validSoulBody("reviewer", "Review with receipts.")
		second, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target:         fixture.target,
			Body:           updatedBody,
			ExpectedDigest: first.Soul.Digest,
			Actor:          soul.AuthoringIdentity{Kind: "human", Ref: "tester"},
			Origin:         soul.AuthoringIdentity{Kind: "cli", Ref: "compozy agent soul write"},
		})
		if err != nil {
			t.Fatalf("Put(update) error = %v", err)
		}
		if second.Soul.Digest == first.Soul.Digest {
			t.Fatalf("Put(update).Soul.Digest = %q, want new digest", second.Soul.Digest)
		}
		if second.Revision.PreviousDigest != first.Soul.Digest ||
			second.Revision.NewDigest != second.Soul.Digest {
			t.Fatalf("Put(update).Revision = %#v, want digest transition", second.Revision)
		}
		assertFileContent(t, fixture.soulPath, updatedBody)

		currentValidation, err := fixture.service.Validate(fixture.ctx, soul.ValidateRequest{
			Target: fixture.target,
		})
		if err != nil {
			t.Fatalf("Validate(current) error = %v", err)
		}
		if currentValidation.Soul.Digest != second.Soul.Digest {
			t.Fatalf(
				"Validate(current).Soul.Digest = %q, want %q",
				currentValidation.Soul.Digest,
				second.Soul.Digest,
			)
		}

		history, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("History() error = %v", err)
		}
		if got, want := len(history.Revisions), 2; got != want {
			t.Fatalf("len(History().Revisions) = %d, want %d", got, want)
		}
		if history.Revisions[0].NewDigest != second.Soul.Digest ||
			history.Revisions[1].NewDigest != first.Soul.Digest {
			t.Fatalf("History().Revisions = %#v, want newest-first digest order", history.Revisions)
		}
	})

	t.Run("Should reject invalid content without modifying file or appending revisions", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		original := validSoulBody("coder", "Keep the current file.")
		created, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   original,
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}

		invalid := "---\ntools:\n  - bash\n---\nDo operational work.\n"
		result, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target:         fixture.target,
			Body:           invalid,
			ExpectedDigest: created.Soul.Digest,
		})
		if !errors.Is(err, soul.ErrInvalid) {
			t.Fatalf("Put(invalid) error = %v, want ErrInvalid", err)
		}
		diagnostics := requireAuthoringCode(t, err, "soul_invalid")
		if len(diagnostics) != 1 || diagnostics[0].Code != "forbidden_field" {
			t.Fatalf("invalid diagnostics = %#v, want forbidden_field", diagnostics)
		}
		if result.Soul.Valid {
			t.Fatalf("Put(invalid).Soul.Valid = true, want false")
		}
		assertFileContent(t, fixture.soulPath, original)
		assertRevisionCount(t, fixture, 1)
	})

	t.Run("Should reject stale expected digest without modifying file or appending revisions", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		original := validSoulBody("coder", "Keep this digest.")
		if _, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   original,
		}); err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}

		_, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target:         fixture.target,
			Body:           validSoulBody("coder", "Stale update."),
			ExpectedDigest: "sha256:stale",
		})
		if !errors.Is(err, soul.ErrAuthoringConflict) {
			t.Fatalf("Put(stale) error = %v, want ErrAuthoringConflict", err)
		}
		requireAuthoringCode(t, err, "soul_conflict")
		assertFileContent(t, fixture.soulPath, original)
		assertRevisionCount(t, fixture, 1)
	})
}

func TestManagedSoulAuthoringServiceDeleteRollbackAndHistory(t *testing.T) {
	t.Parallel()

	for _, scope := range []string{"workspace", "personal", "personal .compozy"} {
		t.Run("Should isolate same-named "+scope+" profile history and rollback", func(t *testing.T) {
			t.Parallel()

			fixture := newAuthoringFixture(t)
			base := fixture.target
			sourceRoot := filepath.Join(fixture.root, compozyconfig.DirName)
			if scope == "personal" {
				base.WorkspaceRoot = filepath.Join(fixture.root, "home")
				sourceRoot = base.WorkspaceRoot
				base.AgentPath = filepath.Join(sourceRoot, "agents", "coder", "AGENT.md")
			}
			if scope == "personal .compozy" {
				base.WorkspaceRoot = t.TempDir()
				sourceRoot = filepath.Join(base.WorkspaceRoot, compozyconfig.DirName)
				base.AgentPath = filepath.Join(sourceRoot, "agents", "coder", "AGENT.md")
			}
			profile := base
			profile.AgentPath = filepath.Join(sourceRoot, "profiles", "design", "agents", "coder", "AGENT.md")
			definition, err := os.ReadFile(fixture.agentPath)
			if err != nil {
				t.Fatalf("ReadFile(AGENT.md) error = %v", err)
			}
			for _, agentPath := range []string{base.AgentPath, profile.AgentPath} {
				if err := os.MkdirAll(filepath.Dir(agentPath), 0o755); err != nil {
					t.Fatalf("MkdirAll(agent) error = %v", err)
				}
				if err := os.WriteFile(agentPath, definition, 0o644); err != nil {
					t.Fatalf("WriteFile(agent) error = %v", err)
				}
			}
			baseBody := validSoulBody("coder", "Default profile instructions.")
			original, err := fixture.service.Put(fixture.ctx, soul.PutRequest{Target: base, Body: baseBody})
			if err != nil {
				t.Fatalf("Put(default) error = %v", err)
			}
			profileBody := validSoulBody("coder", "Design profile instructions.")
			other, err := fixture.service.Put(fixture.ctx, soul.PutRequest{Target: profile, Body: profileBody})
			if err != nil {
				t.Fatalf("Put(profile) error = %v", err)
			}
			wantSource, err := filepath.Rel(
				base.WorkspaceRoot,
				filepath.Join(filepath.Dir(profile.AgentPath), soul.FileName),
			)
			if err != nil {
				t.Fatalf("Rel(profile source) error = %v", err)
			}
			if other.Revision.SourcePath != filepath.ToSlash(wantSource) ||
				other.Revision.SourcePath == original.Revision.SourcePath {
				t.Fatalf(
					"revision sources = %q, %q; want distinct normalized paths",
					original.Revision.SourcePath,
					other.Revision.SourcePath,
				)
			}
			for _, selected := range []struct {
				target soul.AuthoringTarget
				id     string
			}{{base, original.Revision.ID}, {profile, other.Revision.ID}} {
				history, err := fixture.service.History(
					fixture.ctx,
					soul.HistoryRequest{Target: selected.target, Limit: 1},
				)
				if err != nil {
					t.Fatalf("History() error = %v", err)
				}
				if len(history.Revisions) != 1 || history.Revisions[0].ID != selected.id {
					t.Errorf("History() = %#v, want only %q", history.Revisions, selected.id)
				}
			}
			_, err = fixture.service.Rollback(fixture.ctx, soul.RollbackRequest{
				Target: base, RevisionID: other.Revision.ID, ExpectedDigest: original.Soul.Digest,
			})
			if !errors.Is(err, soul.ErrRevisionNotFound) {
				t.Errorf("Rollback(foreign source) error = %v, want ErrRevisionNotFound", err)
			}
			requireAuthoringCode(t, err, "revision_not_found")
			assertFileContent(t, filepath.Join(filepath.Dir(base.AgentPath), soul.FileName), baseBody)
			assertFileContent(t, filepath.Join(filepath.Dir(profile.AgentPath), soul.FileName), profileBody)
			history, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: base})
			if err != nil || len(history.Revisions) != 1 || history.Revisions[0].ID != original.Revision.ID {
				t.Fatalf("History(after rejected rollback) = %#v, error = %v", history, err)
			}

			rolledBack, err := fixture.service.Rollback(fixture.ctx, soul.RollbackRequest{
				Target: base, RevisionID: original.Revision.ID, ExpectedDigest: original.Soul.Digest,
			})
			if err != nil || rolledBack.Soul.Digest != original.Soul.Digest {
				t.Fatalf("Rollback(own source) = %#v, error = %v", rolledBack, err)
			}
			if err := fixture.service.PurgeAgentHistory(
				fixture.ctx,
				soul.WorkspaceRef{WorkspaceID: fixture.workspaceID},
				"coder",
				profile.AgentPath,
			); err != nil {
				t.Fatalf("PurgeAgentHistory(profile) error = %v", err)
			}
			profileHistory, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: profile})
			if err != nil || len(profileHistory.Revisions) != 0 {
				t.Fatalf("History(purged profile) = %#v, error = %v", profileHistory, err)
			}
			baseHistory, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: base})
			if err != nil || len(baseHistory.Revisions) != 2 {
				t.Fatalf("History(preserved default) = %#v, error = %v", baseHistory, err)
			}
		})
	}

	t.Run("Should delete only the managed SOUL file and append a delete revision", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		created, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   validSoulBody("coder", "Delete me through the service."),
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}

		deleted, err := fixture.service.Delete(fixture.ctx, soul.DeleteRequest{
			Target:         fixture.target,
			ExpectedDigest: created.Soul.Digest,
			Actor:          soul.AuthoringIdentity{Kind: "human", Ref: "tester"},
			Origin:         soul.AuthoringIdentity{Kind: "http", Ref: "DELETE /soul"},
		})
		if err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if deleted.Soul.Present || deleted.Soul.Digest != "" {
			t.Fatalf("Delete().Soul = %#v, want missing state", deleted.Soul)
		}
		if deleted.Revision.Action != soul.RevisionActionDelete ||
			deleted.Revision.PreviousDigest != created.Soul.Digest ||
			deleted.Revision.NewDigest != "" ||
			deleted.Revision.Body != "" {
			t.Fatalf("Delete().Revision = %#v, want delete transition", deleted.Revision)
		}
		if _, err := os.Stat(fixture.soulPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(SOUL.md) error = %v, want %v", err, os.ErrNotExist)
		}
		if _, err := os.Stat(fixture.agentPath); err != nil {
			t.Fatalf("Stat(AGENT.md) error = %v, want managed delete to leave agent file", err)
		}
	})

	t.Run("Should reject deleting absent SOUL content deterministically", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		_, err := fixture.service.Delete(fixture.ctx, soul.DeleteRequest{
			Target: fixture.target,
		})
		if !errors.Is(err, soul.ErrAuthoringMissing) {
			t.Fatalf("Delete(absent) error = %v, want ErrAuthoringMissing", err)
		}
		requireAuthoringCode(t, err, "soul_missing")
		assertRevisionCount(t, fixture, 0)
	})

	t.Run("Should restore a prior revision through validation CAS and append rollback history", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		firstBody := validSoulBody("first", "First persona body.")
		first, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   firstBody,
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}
		secondBody := validSoulBody("second", "Second persona body.")
		second, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target:         fixture.target,
			Body:           secondBody,
			ExpectedDigest: first.Soul.Digest,
		})
		if err != nil {
			t.Fatalf("Put(second) error = %v", err)
		}

		rolledBack, err := fixture.service.Rollback(fixture.ctx, soul.RollbackRequest{
			Target:         fixture.target,
			RevisionID:     first.Revision.ID,
			ExpectedDigest: second.Soul.Digest,
			Actor:          soul.AuthoringIdentity{Kind: "human", Ref: "tester"},
			Origin:         soul.AuthoringIdentity{Kind: "uds", Ref: "agent.soul.rollback"},
		})
		if err != nil {
			t.Fatalf("Rollback() error = %v", err)
		}
		if rolledBack.Soul.Digest != first.Soul.Digest {
			t.Fatalf("Rollback().Soul.Digest = %q, want %q", rolledBack.Soul.Digest, first.Soul.Digest)
		}
		if rolledBack.Revision.Action != soul.RevisionActionRollback ||
			rolledBack.Revision.PreviousDigest != second.Soul.Digest ||
			rolledBack.Revision.NewDigest != first.Soul.Digest ||
			rolledBack.Revision.Body != firstBody {
			t.Fatalf("Rollback().Revision = %#v, want rollback to first body", rolledBack.Revision)
		}
		assertFileContent(t, fixture.soulPath, firstBody)
		assertRevisionCount(t, fixture, 3)
	})

	for _, tc := range []struct {
		name   string
		mutate func(authoringFixture, string) (soul.MutationResult, error)
	}{
		{
			name: "write",
			mutate: func(fixture authoringFixture, digest string) (soul.MutationResult, error) {
				return fixture.service.Put(fixture.ctx, soul.PutRequest{
					Target:         fixture.target,
					Body:           validSoulBody("coder", "One line changed in the web app."),
					ExpectedDigest: digest,
				})
			},
		},
		{
			name: "delete",
			mutate: func(fixture authoringFixture, digest string) (soul.MutationResult, error) {
				return fixture.service.Delete(fixture.ctx, soul.DeleteRequest{
					Target:         fixture.target,
					ExpectedDigest: digest,
				})
			},
		},
	} {
		t.Run("Should restore hand-written SOUL text after a managed "+tc.name, func(t *testing.T) {
			t.Parallel()

			fixture := newAuthoringFixture(t)
			handWritten := validSoulBody("coder", "Written in an editor.")
			if err := os.WriteFile(fixture.soulPath, []byte(handWritten), 0o600); err != nil {
				t.Fatalf("WriteFile(SOUL.md) error = %v", err)
			}
			current, err := fixture.service.Validate(fixture.ctx, soul.ValidateRequest{Target: fixture.target})
			if err != nil {
				t.Fatalf("Validate(current) error = %v", err)
			}
			changed, err := tc.mutate(fixture, current.Soul.Digest)
			if err != nil {
				t.Fatalf("%s error = %v", tc.name, err)
			}

			history, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: fixture.target})
			if err != nil {
				t.Fatalf("History() error = %v", err)
			}
			if len(history.Revisions) != 2 || history.Revisions[0].ID != changed.Revision.ID {
				t.Fatalf("History().Revisions = %#v, want the change over the hand-written text", history.Revisions)
			}
			preserved := history.Revisions[1]
			if preserved.Body != handWritten || preserved.NewDigest != current.Soul.Digest ||
				preserved.ActorKind != "system" {
				t.Fatalf("preserved revision = %#v, want the hand-written text", preserved)
			}
			if _, err := fixture.service.Rollback(fixture.ctx, soul.RollbackRequest{
				Target:         fixture.target,
				RevisionID:     preserved.ID,
				ExpectedDigest: changed.Soul.Digest,
			}); err != nil {
				t.Fatalf("Rollback(hand-written) error = %v", err)
			}
			assertFileContent(t, fixture.soulPath, handWritten)
			assertRevisionCount(t, fixture, 3)
		})
	}

	t.Run("Should leave hand-written SOUL text in place when the history refuses it", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		handWritten := validSoulBody("coder", "Written in an editor.")
		if err := os.WriteFile(fixture.soulPath, []byte(handWritten), 0o600); err != nil {
			t.Fatalf("WriteFile(SOUL.md) error = %v", err)
		}
		current, err := fixture.service.Validate(fixture.ctx, soul.ValidateRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Validate(current) error = %v", err)
		}
		refused := errors.New("history is not available")
		service, err := soul.NewManagedSoulAuthoringService(authoringStoreHook{
			AuthoringStore: fixture.db,
			appendRevision: func(context.Context, soul.Revision) (soul.Revision, error) {
				return soul.Revision{}, refused
			},
		})
		if err != nil {
			t.Fatalf("NewManagedSoulAuthoringService() error = %v", err)
		}
		if _, err := service.Put(fixture.ctx, soul.PutRequest{
			Target:         fixture.target,
			Body:           validSoulBody("coder", "Must not replace the original."),
			ExpectedDigest: current.Soul.Digest,
		}); !errors.Is(err, refused) {
			t.Fatalf("Put() error = %v, want %v", err, refused)
		}
		assertFileContent(t, fixture.soulPath, handWritten)
		if _, err := service.Delete(fixture.ctx, soul.DeleteRequest{
			Target:         fixture.target,
			ExpectedDigest: current.Soul.Digest,
		}); !errors.Is(err, refused) {
			t.Fatalf("Delete() error = %v, want %v", err, refused)
		}
		assertFileContent(t, fixture.soulPath, handWritten)
	})

	t.Run("Should reject a write when the SOUL file is edited while its text is stored", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		if err := os.WriteFile(
			fixture.soulPath, []byte(validSoulBody("coder", "Written in an editor.")), 0o600,
		); err != nil {
			t.Fatalf("WriteFile(SOUL.md) error = %v", err)
		}
		current, err := fixture.service.Validate(fixture.ctx, soul.ValidateRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Validate(current) error = %v", err)
		}
		newer := validSoulBody("coder", "Saved again in the editor.")
		service, err := soul.NewManagedSoulAuthoringService(authoringStoreHook{
			AuthoringStore: fixture.db,
			appendRevision: func(ctx context.Context, revision soul.Revision) (soul.Revision, error) {
				if err := os.WriteFile(fixture.soulPath, []byte(newer), 0o600); err != nil {
					return soul.Revision{}, err
				}
				return fixture.db.AppendSoulRevision(ctx, revision)
			},
		})
		if err != nil {
			t.Fatalf("NewManagedSoulAuthoringService() error = %v", err)
		}
		_, err = service.Put(fixture.ctx, soul.PutRequest{
			Target:         fixture.target,
			Body:           validSoulBody("coder", "Must not replace the newer text."),
			ExpectedDigest: current.Soul.Digest,
		})
		if !errors.Is(err, soul.ErrAuthoringConflict) {
			t.Fatalf("Put() error = %v, want ErrAuthoringConflict", err)
		}
		assertFileContent(t, fixture.soulPath, newer)
	})

	t.Run("Should reject missing rollback revisions without mutating history", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		body := validSoulBody("coder", "Rollback must select a real revision.")
		created, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   body,
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}

		_, err = fixture.service.Rollback(fixture.ctx, soul.RollbackRequest{
			Target:         fixture.target,
			RevisionID:     "srev-missing",
			ExpectedDigest: created.Soul.Digest,
		})
		if !errors.Is(err, soul.ErrRevisionNotFound) {
			t.Fatalf("Rollback(missing revision) error = %v, want ErrRevisionNotFound", err)
		}
		requireAuthoringCode(t, err, "revision_not_found")
		assertFileContent(t, fixture.soulPath, body)
		assertRevisionCount(t, fixture, 1)
	})

	t.Run("Should persist revision history across database reopen", func(t *testing.T) {
		t.Parallel()

		dbPath := filepath.Join(t.TempDir(), "compozy.db")
		cloneSoulTestStoreSeed(t, dbPath)
		firstFixture := newAuthoringFixtureWithDBPath(t, dbPath)
		first, err := firstFixture.service.Put(firstFixture.ctx, soul.PutRequest{
			Target: firstFixture.target,
			Body:   validSoulBody("first", "Persist first."),
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}
		second, err := firstFixture.service.Put(firstFixture.ctx, soul.PutRequest{
			Target:         firstFixture.target,
			Body:           validSoulBody("second", "Persist second."),
			ExpectedDigest: first.Soul.Digest,
		})
		if err != nil {
			t.Fatalf("Put(second) error = %v", err)
		}
		if err := firstFixture.db.Close(firstFixture.ctx); err != nil {
			t.Fatalf("Close(first db) error = %v", err)
		}

		reopened, err := globaldb.OpenGlobalDB(firstFixture.ctx, dbPath)
		if err != nil {
			t.Fatalf("OpenGlobalDB(reopen) error = %v", err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(testutil.Context(t)); err != nil {
				t.Errorf("Close(reopened db) error = %v", err)
			}
		})
		service, err := soul.NewManagedSoulAuthoringService(reopened)
		if err != nil {
			t.Fatalf("NewManagedSoulAuthoringService(reopen) error = %v", err)
		}
		history, err := service.History(firstFixture.ctx, soul.HistoryRequest{Target: firstFixture.target})
		if err != nil {
			t.Fatalf("History(reopen) error = %v", err)
		}
		if got, want := len(history.Revisions), 2; got != want {
			t.Fatalf("len(History(reopen).Revisions) = %d, want %d", got, want)
		}
		if history.Revisions[0].NewDigest != second.Soul.Digest ||
			history.Revisions[1].NewDigest != first.Soul.Digest {
			t.Fatalf("History(reopen).Revisions = %#v, want persisted newest-first order", history.Revisions)
		}
	})
}

func TestManagedSoulAuthoringServiceSafetyBoundaries(t *testing.T) {
	t.Parallel()

	t.Run("Should reserve all identifiers before writing the authored file", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		entropyErr := errors.New("entropy unavailable")
		calls := 0
		service, err := soul.NewManagedSoulAuthoringService(
			fixture.db,
			soul.WithSoulAuthoringIDGenerator(func(prefix string) (string, error) {
				calls++
				if calls == 2 {
					return "", entropyErr
				}
				return prefix + "-reserved", nil
			}),
		)
		if err != nil {
			t.Fatalf("NewManagedSoulAuthoringService() error = %v", err)
		}

		result, err := service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   validSoulBody("coder", "Entropy failure must precede file publication."),
		})
		if !errors.Is(err, entropyErr) {
			t.Fatalf("Put() error = %v, want %v", err, entropyErr)
		}
		if result.Soul.Present || result.Snapshot.ID != "" || result.Revision.ID != "" {
			t.Fatalf("Put() result = %#v, want zero publication", result)
		}
		if _, statErr := os.Stat(fixture.soulPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Stat(SOUL.md) error = %v, want not exist", statErr)
		}
		history, historyErr := service.History(fixture.ctx, soul.HistoryRequest{Target: fixture.target})
		if historyErr != nil {
			t.Fatalf("History() error = %v", historyErr)
		}
		if len(history.Revisions) != 0 {
			t.Fatalf("History().Revisions = %#v, want empty", history.Revisions)
		}
	})

	t.Run("Should reject traversal symlink and missing agent targets deterministically", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		outsidePath := filepath.Join(filepath.Dir(fixture.root), "outside", "AGENT.md")
		_, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: withAgentPath(fixture.target, outsidePath),
			Body:   validSoulBody("coder", "Traversal attempt."),
		})
		if !errors.Is(err, soul.ErrAuthoringPathRejected) {
			t.Fatalf("Put(traversal) error = %v, want ErrAuthoringPathRejected", err)
		}
		requireAuthoringCode(t, err, "path_escape")

		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privileges on windows")
		}
		linkedTarget := filepath.Join(fixture.root, "linked-soul.md")
		if err := os.WriteFile(linkedTarget, []byte("linked target"), 0o644); err != nil {
			t.Fatalf("WriteFile(linked target) error = %v", err)
		}
		if err := os.Symlink(linkedTarget, fixture.soulPath); err != nil {
			t.Fatalf("Symlink(SOUL.md) error = %v", err)
		}
		_, err = fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   validSoulBody("coder", "Symlink attempt."),
		})
		if !errors.Is(err, soul.ErrAuthoringPathRejected) {
			t.Fatalf("Put(symlink) error = %v, want ErrAuthoringPathRejected", err)
		}
		requireAuthoringCode(t, err, "path_escape")
		assertFileContent(t, linkedTarget, "linked target")

		missingTarget := fixture.target
		missingTarget.AgentName = "missing"
		_, err = fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: missingTarget})
		if !errors.Is(err, soul.ErrAuthoringAgentNotFound) {
			t.Fatalf("History(missing agent) error = %v, want ErrAuthoringAgentNotFound", err)
		}
		requireAuthoringCode(t, err, "agent_not_found")
	})

	t.Run("Should reject an agent directory symlink swapped after CAS validation", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privileges on windows")
		}

		fixture := newAuthoringFixture(t)
		externalAgentDir := filepath.Join(t.TempDir(), "external-agent")
		if err := os.MkdirAll(externalAgentDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(external agent) error = %v", err)
		}
		externalSoulPath := filepath.Join(externalAgentDir, soul.FileName)
		if err := os.WriteFile(externalSoulPath, []byte("external sentinel"), 0o644); err != nil {
			t.Fatalf("WriteFile(external SOUL.md) error = %v", err)
		}

		agentDir := filepath.Dir(fixture.agentPath)
		movedAgentDir := agentDir + "-before-swap"
		calls := 0
		service, err := soul.NewManagedSoulAuthoringService(
			fixture.db,
			soul.WithSoulAuthoringIDGenerator(func(prefix string) (string, error) {
				calls++
				if calls == 1 {
					if err := os.Rename(agentDir, movedAgentDir); err != nil {
						t.Fatalf("Rename(agent directory) error = %v", err)
					}
					if err := os.Symlink(externalAgentDir, agentDir); err != nil {
						t.Fatalf("Symlink(swapped agent directory) error = %v", err)
					}
				}
				return prefix + "-swap", nil
			}),
		)
		if err != nil {
			t.Fatalf("NewManagedSoulAuthoringService() error = %v", err)
		}

		_, err = service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   validSoulBody("coder", "A swapped agent directory must not redirect managed authoring."),
		})
		if !errors.Is(err, soul.ErrAuthoringPathRejected) {
			t.Fatalf("Put(swapped parent) error = %v, want ErrAuthoringPathRejected", err)
		}
		requireAuthoringCode(t, err, "soul_path_error")
		assertFileContent(t, externalSoulPath, "external sentinel")
	})

	t.Run("Should preserve active session and loop execution ownership metadata across writes", func(t *testing.T) {
		t.Parallel()

		fixture := newAuthoringFixture(t)
		first, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target: fixture.target,
			Body:   validSoulBody("first", "Session starts with this soul."),
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}
		session := store.SessionInfo{
			ID:             "sess-authoring",
			AgentName:      "coder",
			WorkspaceID:    fixture.workspaceID,
			ProfileID:      store.DefaultProfileID,
			RuntimeStatus:  store.SessionRuntimeUnbound,
			State:          "active",
			SoulSnapshotID: first.Snapshot.ID,
			SoulDigest:     first.Soul.Digest,
		}
		if err := fixture.db.RegisterSession(fixture.ctx, &(session)); err != nil {
			t.Fatalf("RegisterSession() error = %v", err)
		}
		claimedBy := actorpkg.Ref{Kind: actorpkg.KindAgentSession, Ref: session.ID}
		claimedAt := time.Date(2026, 5, 2, 14, 0, 0, 0, time.UTC)
		seededExec := seedSoulLeasedRunningExecution(
			fixture.ctx,
			t,
			fixture.db,
			fixture.workspaceID,
			session.ID,
			claimedBy,
			claimedAt,
		)

		second, err := fixture.service.Put(fixture.ctx, soul.PutRequest{
			Target:         fixture.target,
			Body:           validSoulBody("second", "New sessions can use this later."),
			ExpectedDigest: first.Soul.Digest,
		})
		if err != nil {
			t.Fatalf("Put(second) error = %v", err)
		}
		if second.Soul.Digest == first.Soul.Digest {
			t.Fatalf("Put(second).Soul.Digest = %q, want changed digest", second.Soul.Digest)
		}

		sessions, err := fixture.db.ListSessions(fixture.ctx, store.SessionListQuery{
			ReadScope: store.ReadScope{ProfileID: store.DefaultProfileID},
			AgentName: "coder",
		})
		if err != nil {
			t.Fatalf("ListSessions() error = %v", err)
		}
		gotSession := findSession(t, sessions, session.ID)
		if gotSession.SoulSnapshotID != first.Snapshot.ID || gotSession.SoulDigest != first.Soul.Digest {
			t.Fatalf(
				"session soul provenance = %q/%q, want original %q/%q",
				gotSession.SoulSnapshotID,
				gotSession.SoulDigest,
				first.Snapshot.ID,
				first.Soul.Digest,
			)
		}
		gotExec, err := fixture.db.GetExecution(fixture.ctx, seededExec.ID)
		if err != nil {
			t.Fatalf("GetExecution() error = %v", err)
		}
		if gotExec.Status != seededExec.Status ||
			gotExec.SessionID != seededExec.SessionID ||
			gotExec.ClaimTokenHash != seededExec.ClaimTokenHash ||
			!gotExec.LeaseUntil.Equal(seededExec.LeaseUntil) ||
			!gotExec.HeartbeatAt.Equal(seededExec.HeartbeatAt) ||
			gotExec.ClaimedBy != claimedBy {
			t.Fatalf("loop execution after authoring = %#v, want ownership and lease unchanged", gotExec)
		}
	})
}

func seedSoulLeasedRunningExecution(
	ctx context.Context,
	t *testing.T,
	db *globaldb.GlobalDB,
	workspaceID string,
	sessionID string,
	claimedBy actorpkg.Ref,
	claimedAt time.Time,
) executionpkg.Execution {
	t.Helper()

	const loopRunID = "lrun-soul-authoring"
	const execID = "exec-soul-authoring"
	queuedAt := claimedAt.Add(-time.Minute)
	leaseUntil := claimedAt.Add(time.Hour)

	if _, err := db.DB().ExecContext(
		ctx,
		`INSERT INTO loop_runs
			(id, profile_id, workspace_id, loop_name, status, last_progress_at, inputs_json)
		 VALUES (?, ?, ?, 'soul-authoring', 'running', ?, '{}')`,
		loopRunID,
		store.DefaultProfileID,
		workspaceID,
		store.FormatTimestamp(claimedAt),
	); err != nil {
		t.Fatalf("insert loop_runs fixture: %v", err)
	}
	if _, err := db.DB().ExecContext(
		ctx,
		`INSERT INTO loop_executions (
			id, profile_id, workspace_id, loop_run_id, kind,
			generation, node_id, item_index, attempt, cell_epoch,
			status, claimed_by_kind, claimed_by_ref, claim_token_hash,
			lease_until, heartbeat_at, session_id,
			origin_kind, origin_ref, queued_at, claimed_at, started_at
		) VALUES (
			?, ?, ?, ?, 'worker',
			1, 'authoring', 0, 1, 0,
			'running', ?, ?, 'hash-soul-authoring',
			?, ?, ?,
			'cli', 'test', ?, ?, ?
		)`,
		execID,
		store.DefaultProfileID,
		workspaceID,
		loopRunID,
		string(claimedBy.Kind),
		claimedBy.Ref,
		store.FormatTimestamp(leaseUntil),
		store.FormatTimestamp(claimedAt),
		sessionID,
		store.FormatTimestamp(queuedAt),
		store.FormatTimestamp(claimedAt),
		store.FormatTimestamp(claimedAt),
	); err != nil {
		t.Fatalf("insert loop_executions fixture: %v", err)
	}
	got, err := db.GetExecution(ctx, execID)
	if err != nil {
		t.Fatalf("GetExecution(%q) error = %v", execID, err)
	}
	return got
}

type authoringFixture struct {
	ctx         context.Context
	db          *globaldb.GlobalDB
	service     *soul.ManagedSoulAuthoringService
	root        string
	workspaceID string
	agentPath   string
	soulPath    string
	target      soul.AuthoringTarget
}

type cancelAfterFirstErrContext struct {
	context.Context
	mu    sync.Mutex
	calls int
}

func (c *cancelAfterFirstErrContext) Done() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	if c.calls <= 1 {
		return nil
	}
	closed := make(chan struct{})
	close(closed)
	return closed
}

func (c *cancelAfterFirstErrContext) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.calls > 1 {
		return context.Canceled
	}
	return nil
}

// authoringStoreHook replaces the revision append of a real store.
type authoringStoreHook struct {
	soul.AuthoringStore
	appendRevision func(context.Context, soul.Revision) (soul.Revision, error)
}

func (s authoringStoreHook) AppendSoulRevision(
	ctx context.Context,
	revision soul.Revision,
) (soul.Revision, error) {
	return s.appendRevision(ctx, revision)
}

func newAuthoringFixture(t *testing.T) authoringFixture {
	t.Helper()

	dbPath := filepath.Join(t.TempDir(), "compozy.db")
	cloneSoulTestStoreSeed(t, dbPath)
	return newAuthoringFixtureWithDBPath(t, dbPath)
}

func cloneSoulTestStoreSeed(t *testing.T, dbPath string) {
	t.Helper()
	if soulTestStoreSeed == nil {
		t.Fatal("soul test store seed is not initialized")
	}
	if err := soulTestStoreSeed.Clone(dbPath); err != nil {
		t.Fatalf("Clone(store seed) error = %v", err)
	}
}

func newAuthoringFixtureWithDBPath(t *testing.T, dbPath string) authoringFixture {
	t.Helper()

	ctx := testutil.Context(t)
	root := t.TempDir()
	agentPath := writeAgentDefinition(t, root, "coder")
	globalDB, err := globaldb.OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := globalDB.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close(GlobalDB) error = %v", err)
		}
	})
	workspaceID := "ws-authoring"
	if err := globalDB.InsertWorkspace(ctx, compozyworkspace.Workspace{
		ID:      workspaceID,
		RootDir: root,
		Name:    "authoring",
	}); err != nil {
		t.Fatalf("InsertWorkspace() error = %v", err)
	}
	service, err := soul.NewManagedSoulAuthoringService(
		globalDB,
		soul.WithSoulAuthoringClock(deterministicClock(time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC))),
		soul.WithSoulAuthoringIDGenerator(deterministicIDGenerator()),
	)
	if err != nil {
		t.Fatalf("NewManagedSoulAuthoringService() error = %v", err)
	}
	target := soul.AuthoringTarget{
		WorkspaceID:   workspaceID,
		WorkspaceRoot: root,
		AgentName:     "coder",
		AgentPath:     agentPath,
		Config:        compozyconfig.DefaultSoulConfig(),
		ConfigSource:  "test",
	}
	return authoringFixture{
		ctx:         ctx,
		db:          globalDB,
		service:     service,
		root:        root,
		workspaceID: workspaceID,
		agentPath:   agentPath,
		soulPath:    filepath.Join(filepath.Dir(agentPath), soul.FileName),
		target:      target,
	}
}

func writeAgentDefinition(t *testing.T, root string, agentName string) string {
	t.Helper()

	agentDir := filepath.Join(root, compozyconfig.DirName, compozyconfig.AgentsDirName, agentName)
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(agent dir) error = %v", err)
	}
	agentPath := filepath.Join(agentDir, "AGENT.md")
	content := fmt.Sprintf(`---
name: %s
provider: codex
---
You are %s.
`, agentName, agentName)
	if err := os.WriteFile(agentPath, []byte(content), 0o644); err != nil {
		t.Fatalf("WriteFile(AGENT.md) error = %v", err)
	}
	return agentPath
}

func validSoulBody(role string, body string) string {
	return fmt.Sprintf(`---
version: "1"
role: %s
tone:
  - concise
principles:
  - Keep scope tight
---
%s
`, role, body)
}

func assertFileContent(t *testing.T, path string, want string) {
	t.Helper()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("ReadFile(%q) = %q, want %q", path, string(got), want)
	}
}

func assertRevisionCount(t *testing.T, fixture authoringFixture, want int) {
	t.Helper()

	history, err := fixture.service.History(fixture.ctx, soul.HistoryRequest{Target: fixture.target})
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if got := len(history.Revisions); got != want {
		t.Fatalf("len(History().Revisions) = %d, want %d", got, want)
	}
}

func requireAuthoringCode(t *testing.T, err error, code string) []soul.Diagnostic {
	t.Helper()

	authoringErr, authoringErrMatched := errors.AsType[*soul.AuthoringError](err)
	if !authoringErrMatched {
		t.Fatalf("error = %T %[1]v, want *soul.AuthoringError", err)
	}
	if authoringErr.Code != code {
		t.Fatalf(
			"AuthoringError.Code = %q, want %q; diagnostics=%#v",
			authoringErr.Code,
			code,
			authoringErr.Diagnostics,
		)
	}
	return authoringErr.Diagnostics
}

func withAgentPath(target soul.AuthoringTarget, agentPath string) soul.AuthoringTarget {
	target.AgentPath = agentPath
	return target
}

func deterministicClock(start time.Time) func() time.Time {
	var mu sync.Mutex
	next := start
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		current := next
		next = next.Add(time.Second)
		return current
	}
}

func deterministicIDGenerator() func(prefix string) (string, error) {
	var mu sync.Mutex
	counters := make(map[string]int)
	return func(prefix string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		counters[prefix]++
		return fmt.Sprintf("%s-%02d", prefix, counters[prefix]), nil
	}
}

func findSession(t *testing.T, sessions []store.SessionInfo, id string) store.SessionInfo {
	t.Helper()

	for i := range sessions {
		if sessions[i].ID == id {
			return sessions[i]
		}
	}
	t.Fatalf("session %q not found in %#v", id, sessions)
	return store.SessionInfo{}
}
