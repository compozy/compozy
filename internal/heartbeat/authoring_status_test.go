package heartbeat_test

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
	"github.com/compozy/compozy/internal/diagnostics"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/loop/execution"
	compozystore "github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	globalseed "github.com/compozy/compozy/internal/testutil/storeseed/global"
	compozyworkspace "github.com/compozy/compozy/internal/workspace"
)

var heartbeatTestStoreSeed *globalseed.Seed

func TestMain(m *testing.M) {
	os.Exit(runHeartbeatTests(m))
}

func runHeartbeatTests(m *testing.M) (code int) {
	seed, err := globalseed.New(context.Background())
	if err != nil {
		reportHeartbeatTestMainError("create store seed: %v", err)
		return 1
	}
	defer func() {
		if err := seed.Close(); err != nil {
			reportHeartbeatTestMainError("close store seed: %v", err)
			if code == 0 {
				code = 1
			}
		}
	}()

	heartbeatTestStoreSeed = seed
	return m.Run()
}

func reportHeartbeatTestMainError(format string, args ...any) {
	if _, err := fmt.Fprintf(os.Stderr, "heartbeat tests: "+format+"\n", args...); err != nil {
		panic(err)
	}
}

func TestManagedHeartbeatAuthoringServicePutValidateAndCAS(t *testing.T) {
	t.Parallel()

	t.Run("Should preserve disabled collectors through save reload and snapshot rollback", func(t *testing.T) {
		t.Parallel()
		fixture := newHeartbeatFixture(t)
		body := "---\nversion: 1\nenabled: true\ncontext:\n  include: []\n---\nCheck pending work.\n"
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{Target: fixture.target, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		snapshot, found, err := fixture.db.FindHeartbeatSnapshotByDigest(
			fixture.ctx, fixture.workspaceID, "coder", created.Policy.Digest, "",
		)
		if err != nil || !found {
			t.Fatalf("reload snapshot: found=%v error=%v", found, err)
		}
		envelope, err := snapshot.ResolvedEnvelope()
		if err != nil {
			t.Fatal(err)
		}
		if envelope.Preferences.Context.Include == nil || len(envelope.Preferences.Context.Include) != 0 {
			t.Fatalf("reloaded include=%#v", envelope.Preferences.Context.Include)
		}
		second, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target, Body: "Check other work.", ExpectedDigest: created.Policy.Digest,
		})
		if err != nil {
			t.Fatal(err)
		}
		rolledBack, err := fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
			Target: fixture.target, TargetDigest: created.Policy.Digest, ExpectedDigest: second.Policy.Digest,
		})
		if err != nil {
			t.Fatal(err)
		}
		include := rolledBack.Policy.Preferences.Context.Include
		if include == nil || len(include) != 0 {
			t.Fatalf("rollback include=%#v", include)
		}
		digest, err := heartbeat.CollectDigest(
			heartbeat.CollectorScope{MainSessionID: "main"},
			heartbeat.CollectorFacts{
				Monitors: []heartbeat.MonitorFact{{ID: "fired", SessionID: "main", NeedsAttention: true}},
			},
			include,
			rolledBack.Policy.Digest,
			rolledBack.Policy.GuidanceMarkdown,
		)
		if err != nil || len(digest.Items) != 0 {
			t.Fatalf("disabled collectors: digest=%+v error=%v", digest, err)
		}
	})

	t.Run("Should keep user scoped snapshots and history separate across profiles", func(t *testing.T) {
		t.Parallel()
		fixture := newHeartbeatFixture(t)
		first := fixture.target
		first.WorkspaceID = ""
		first.ProfileID = "profile-authoring-first"
		second := first
		second.ProfileID = "profile-authoring-second"
		second.WorkspaceRoot = t.TempDir()
		second.AgentPath = writeHeartbeatAgentDefinition(t, second.WorkspaceRoot, "coder")
		body := validHeartbeatBody("Separate profiles", "Separate profile history.")
		one, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{Target: first, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		two, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{Target: second, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		if one.Snapshot.ID == two.Snapshot.ID || one.Snapshot.ProfileID != first.ProfileID ||
			two.Snapshot.ProfileID != second.ProfileID {
			t.Fatalf("profile snapshots collided: %#v %#v", one.Snapshot, two.Snapshot)
		}
		for _, target := range []heartbeat.AuthoringTarget{first, second} {
			history, err := fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: target})
			if err != nil || len(history.Revisions) != 1 || history.Revisions[0].ProfileID != target.ProfileID {
				t.Fatalf("profile history: %#v %v", history, err)
			}
		}
		if err := fixture.authoring.PurgeAgentHistory(
			fixture.ctx,
			heartbeat.WorkspaceRef{ProfileID: first.ProfileID},
			"coder",
			first.AgentPath,
		); err != nil {
			t.Fatal(err)
		}
		empty, err := fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: first})
		if err != nil || len(empty.Revisions) != 0 {
			t.Fatalf("purged history: %#v %v", empty, err)
		}
		kept, err := fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: second})
		if err != nil || len(kept.Revisions) != 1 || kept.Revisions[0].ID != two.Revision.ID {
			t.Fatalf("other profile history: %#v %v", kept, err)
		}
	})

	t.Run("Should reject nil authoring store", func(t *testing.T) {
		t.Parallel()

		service, err := heartbeat.NewManagedHeartbeatAuthoringService(nil)
		if err == nil || !strings.Contains(err.Error(), "heartbeat: authoring store is required") {
			t.Fatalf("NewManagedHeartbeatAuthoringService(nil) = %#v, error = %v", service, err)
		}
	})

	t.Run("Should purge only revisions owned by the effective definition source", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		if err := fixture.db.DeleteHeartbeatAgentHistory(
			fixture.ctx,
			"",
			"coder",
			"agents/coder/HEARTBEAT.md",
			"",
		); err == nil || !strings.Contains(err.Error(), "requires workspace id, agent name, and source path") {
			t.Fatalf("DeleteHeartbeatAgentHistory(empty workspace) error = %v", err)
		}
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body: validHeartbeatBody(
				"Inspect workspace source",
				"Inspect the workspace source before waking.",
			),
			Actor: heartbeat.AuthoringIdentity{Kind: string(heartbeat.ActorKindUser), Ref: "tester"},
		})
		if err != nil {
			t.Fatalf("Put(workspace source) error = %v", err)
		}
		survivor := created.Revision
		survivor.ID = "hrev-global-survivor"
		survivor.SourcePath = "agents/coder/HEARTBEAT.md"
		survivor.CreatedAt = survivor.CreatedAt.Add(time.Minute)
		if _, err := fixture.db.AppendHeartbeatRevision(fixture.ctx, survivor); err != nil {
			t.Fatalf("AppendHeartbeatRevision(global survivor) error = %v", err)
		}
		if err := fixture.authoring.PurgeAgentHistory(
			fixture.ctx,
			heartbeat.WorkspaceRef{WorkspaceID: fixture.workspaceID},
			"coder",
			fixture.agentPath,
		); err != nil {
			t.Fatalf("PurgeAgentHistory() error = %v", err)
		}
		revisions, err := fixture.db.ListHeartbeatRevisions(fixture.ctx, heartbeat.RevisionListQuery{
			WorkspaceID: fixture.workspaceID,
			AgentName:   "coder",
		})
		if err != nil {
			t.Fatalf("ListHeartbeatRevisions() error = %v", err)
		}
		if len(revisions) != 1 || revisions[0].ID != survivor.ID || revisions[0].SourcePath != survivor.SourcePath {
			t.Fatalf("surviving revisions = %#v, want only global source", revisions)
		}
	})

	t.Run("Should reject incomplete or untrusted purge targets", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		tests := []struct {
			name       string
			service    *heartbeat.ManagedHeartbeatAuthoringService
			ctx        context.Context
			workspace  string
			agentName  string
			sourcePath string
			wantError  string
		}{
			{
				name: "nil context", service: fixture.authoring,
				workspace: fixture.workspaceID, agentName: "coder", sourcePath: fixture.agentPath,
				wantError: "context is required",
			},
			{
				name: "nil service", ctx: fixture.ctx,
				workspace: fixture.workspaceID, agentName: "coder", sourcePath: fixture.agentPath,
				wantError: "store is required",
			},
			{
				name: "missing workspace and profile", service: fixture.authoring, ctx: fixture.ctx,
				agentName: "coder", sourcePath: fixture.agentPath,
				wantError: "workspace id or profile id is required",
			},
			{
				name: "missing agent", service: fixture.authoring, ctx: fixture.ctx,
				workspace: fixture.workspaceID, sourcePath: fixture.agentPath,
				wantError: "agent name is required",
			},
			{
				name: "non-agent source", service: fixture.authoring, ctx: fixture.ctx,
				workspace: fixture.workspaceID, agentName: "coder", sourcePath: fixture.heartbeatPath,
				wantError: "requires an AGENT.md source path",
			},
			{
				name: "outside agents root", service: fixture.authoring, ctx: fixture.ctx,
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
					heartbeat.WorkspaceRef{WorkspaceID: tc.workspace},
					tc.agentName,
					tc.sourcePath,
				)
				if err == nil || !strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("PurgeAgentHistory(invalid target) error = %v, want %q", err, tc.wantError)
				}
			})
		}
	})

	t.Run("Should validate and write HEARTBEAT content with snapshots and revisions", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		body := validHeartbeatBody(
			"Inspect before waking",
			"Inspect context, then send at most one synthetic wake prompt.",
		)
		validation, err := fixture.authoring.Validate(fixture.ctx, heartbeat.ValidateRequest{
			Target: fixture.target,
			Body:   &body,
		})
		if err != nil {
			t.Fatalf("Validate(body) error = %v", err)
		}
		if !validation.Policy.Valid || validation.Policy.Digest == "" {
			t.Fatalf("Validate(body).Policy = %#v, want valid digest", validation.Policy)
		}

		first, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   body,
			Actor:  heartbeat.AuthoringIdentity{Kind: string(heartbeat.ActorKindAgent), Ref: "coder"},
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}
		if !first.Policy.Valid || !first.Policy.Present || first.Policy.Digest == "" {
			t.Fatalf("Put(create).Policy = %#v, want present valid digest", first.Policy)
		}
		if first.Snapshot.ID == "" || first.Snapshot.Digest != first.Policy.Digest {
			t.Fatalf("Put(create).Snapshot = %#v, want persisted current digest", first.Snapshot)
		}
		if first.Revision.Operation != heartbeat.RevisionOperationWrite ||
			first.Revision.PreviousDigest != "" ||
			first.Revision.NewDigest != first.Policy.Digest ||
			first.Revision.NewSnapshotID != first.Snapshot.ID ||
			first.Revision.Body != body {
			t.Fatalf("Put(create).Revision = %#v, want create write revision", first.Revision)
		}
		assertHeartbeatFileContent(t, fixture.heartbeatPath, body)

		updatedBody := validHeartbeatBody(
			"Review health before waking",
			"Check session health, then send a single synthetic wake prompt if the session is idle.",
		)
		second, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target:         fixture.target,
			Body:           updatedBody,
			ExpectedDigest: first.Policy.Digest,
			Actor:          heartbeat.AuthoringIdentity{Kind: string(heartbeat.ActorKindUser), Ref: "tester"},
		})
		if err != nil {
			t.Fatalf("Put(update) error = %v", err)
		}
		if second.Policy.Digest == first.Policy.Digest {
			t.Fatalf("Put(update).Policy.Digest = %q, want new digest", second.Policy.Digest)
		}
		if second.Revision.PreviousDigest != first.Policy.Digest ||
			second.Revision.NewDigest != second.Policy.Digest {
			t.Fatalf("Put(update).Revision = %#v, want digest transition", second.Revision)
		}
		assertHeartbeatFileContent(t, fixture.heartbeatPath, updatedBody)

		currentValidation, err := fixture.authoring.Validate(fixture.ctx, heartbeat.ValidateRequest{
			Target: fixture.target,
		})
		if err != nil {
			t.Fatalf("Validate(current) error = %v", err)
		}
		if currentValidation.Policy.Digest != second.Policy.Digest {
			t.Fatalf(
				"Validate(current).Policy.Digest = %q, want %q",
				currentValidation.Policy.Digest,
				second.Policy.Digest,
			)
		}

		history, err := fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("History() error = %v", err)
		}
		if got, want := len(history.Revisions), 2; got != want {
			t.Fatalf("len(History().Revisions) = %d, want %d", got, want)
		}
		if history.Revisions[0].NewDigest != second.Policy.Digest ||
			history.Revisions[1].NewDigest != first.Policy.Digest {
			t.Fatalf("History().Revisions = %#v, want newest-first digest order", history.Revisions)
		}
	})

	t.Run("Should reject invalid content without modifying file or appending revisions", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		original := validHeartbeatBody("Keep current policy", "Inspect state before sending a wake prompt.")
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   original,
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}

		invalid := "---\nversion: 2\n---\nWake gently.\n"
		result, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target:         fixture.target,
			Body:           invalid,
			ExpectedDigest: created.Policy.Digest,
		})
		if !errors.Is(err, heartbeat.ErrInvalid) {
			t.Fatalf("Put(invalid) error = %v, want ErrInvalid", err)
		}
		diagnostics := requireHeartbeatAuthoringCode(t, err, "heartbeat_invalid")
		assertHeartbeatDiagnosticCode(t, diagnostics, "heartbeat_invalid_field_type")
		if result.Policy.Valid {
			t.Fatalf("Put(invalid).Policy.Valid = true, want false")
		}
		assertHeartbeatFileContent(t, fixture.heartbeatPath, original)
		assertHeartbeatRevisionCount(t, fixture, 1)
		assertHeartbeatSnapshotCount(t, fixture, 1)
	})

	t.Run("Should repair invalid current HEARTBEAT content without an expected digest", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		invalid := "---\nversion: 2\n---\nWake gently.\n"
		if err := os.WriteFile(fixture.heartbeatPath, []byte(invalid), 0o644); err != nil {
			t.Fatalf("WriteFile(invalid HEARTBEAT.md) error = %v", err)
		}
		status, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Status(invalid policy) error = %v", err)
		}
		if !status.Present || status.Valid || status.Digest != "" {
			t.Fatalf("Status(invalid policy) = %#v, want present invalid policy without digest", status)
		}

		repairedBody := validHeartbeatBody(
			"Repair invalid policy",
			"Repair this invalid policy through the managed authoring boundary.",
		)
		repaired, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   repairedBody,
			Actor:  heartbeat.AuthoringIdentity{Kind: string(heartbeat.ActorKindAgent), Ref: "coder"},
		})
		if err != nil {
			t.Fatalf("Put(repair invalid current) error = %v", err)
		}
		if !repaired.Policy.Valid || !repaired.Policy.Present || repaired.Policy.Digest == "" {
			t.Fatalf("Put(repair invalid current).Policy = %#v, want valid present policy", repaired.Policy)
		}
		if repaired.Revision.Operation != heartbeat.RevisionOperationWrite ||
			repaired.Revision.PreviousDigest != "" ||
			repaired.Revision.NewDigest != repaired.Policy.Digest ||
			repaired.Revision.Body != repairedBody {
			t.Fatalf("Put(repair invalid current).Revision = %#v, want repair write revision", repaired.Revision)
		}
		assertHeartbeatFileContent(t, fixture.heartbeatPath, repairedBody)
		requirePreservedHeartbeat(t, fixture, repaired.Revision.ID, invalid)
		assertHeartbeatRevisionCount(t, fixture, 2)
		assertHeartbeatSnapshotCount(t, fixture, 1)
	})

	t.Run("Should reject missing and stale expected digests without appending revisions", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		original := validHeartbeatBody("Keep this digest", "Do not accept stale authoring input.")
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   original,
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}

		_, err = fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Missing CAS", "Missing expected digest must not update the policy."),
		})
		if !errors.Is(err, heartbeat.ErrAuthoringConflict) {
			t.Fatalf("Put(missing expected digest) error = %v, want ErrAuthoringConflict", err)
		}
		requireHeartbeatAuthoringCode(t, err, "heartbeat_conflict")

		_, err = fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target:         fixture.target,
			Body:           validHeartbeatBody("Stale CAS", "Stale expected digest must not update the policy."),
			ExpectedDigest: "sha256:stale",
		})
		if !errors.Is(err, heartbeat.ErrAuthoringConflict) {
			t.Fatalf("Put(stale) error = %v, want ErrAuthoringConflict", err)
		}
		requireHeartbeatAuthoringCode(t, err, "heartbeat_conflict")
		assertHeartbeatFileContent(t, fixture.heartbeatPath, original)
		assertHeartbeatRevisionCount(t, fixture, 1)

		current, err := fixture.authoring.Validate(fixture.ctx, heartbeat.ValidateRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Validate(current) error = %v", err)
		}
		if current.Policy.Digest != created.Policy.Digest {
			t.Fatalf("current digest = %q, want unchanged %q", current.Policy.Digest, created.Policy.Digest)
		}
	})
}

func TestManagedHeartbeatAuthoringServiceDeleteRollbackHistoryAndPersistence(t *testing.T) {
	t.Parallel()

	for _, scope := range []string{"workspace", "personal", "personal .compozy"} {
		t.Run("Should isolate same-named "+scope+" profile history and rollback", func(t *testing.T) {
			t.Parallel()

			fixture := newHeartbeatFixture(t)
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
			baseBody := validHeartbeatBody("Default profile", "Inspect the default profile.")
			original, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{Target: base, Body: baseBody})
			if err != nil {
				t.Fatalf("Put(default) error = %v", err)
			}
			profileBody := validHeartbeatBody("Design profile", "Inspect the design profile.")
			other, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{Target: profile, Body: profileBody})
			if err != nil {
				t.Fatalf("Put(profile) error = %v", err)
			}
			wantSource, err := filepath.Rel(
				base.WorkspaceRoot,
				filepath.Join(filepath.Dir(profile.AgentPath), heartbeat.FileName),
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
				target heartbeat.AuthoringTarget
				id     string
			}{{base, original.Revision.ID}, {profile, other.Revision.ID}} {
				history, err := fixture.authoring.History(
					fixture.ctx,
					heartbeat.HistoryRequest{Target: selected.target, Limit: 1},
				)
				if err != nil {
					t.Fatalf("History() error = %v", err)
				}
				if len(history.Revisions) != 1 || history.Revisions[0].ID != selected.id {
					t.Errorf("History() = %#v, want only %q", history.Revisions, selected.id)
				}
			}
			for _, request := range []heartbeat.RollbackRequest{
				{Target: base, RevisionID: other.Revision.ID, ExpectedDigest: original.Policy.Digest},
				{Target: base, TargetDigest: other.Policy.Digest, ExpectedDigest: original.Policy.Digest},
			} {
				_, err := fixture.authoring.Rollback(fixture.ctx, request)
				if !errors.Is(err, heartbeat.ErrRevisionNotFound) {
					t.Errorf("Rollback(foreign source) error = %v, want ErrRevisionNotFound", err)
				}
				assertHeartbeatFileContent(t, filepath.Join(filepath.Dir(base.AgentPath), heartbeat.FileName), baseBody)
			}
			assertHeartbeatFileContent(
				t,
				filepath.Join(filepath.Dir(profile.AgentPath), heartbeat.FileName),
				profileBody,
			)
			history, err := fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: base})
			if err != nil || len(history.Revisions) != 1 || history.Revisions[0].ID != original.Revision.ID {
				t.Fatalf("History(after rejected rollback) = %#v, error = %v", history, err)
			}

			rolledBack, err := fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
				Target: base, TargetDigest: original.Policy.Digest, ExpectedDigest: original.Policy.Digest,
			})
			if err != nil || rolledBack.Policy.Digest != original.Policy.Digest {
				t.Fatalf("Rollback(own source) = %#v, error = %v", rolledBack, err)
			}
			shared, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
				Target: profile, Body: baseBody, ExpectedDigest: other.Policy.Digest,
			})
			if err != nil || shared.Snapshot.ID != original.Snapshot.ID {
				t.Fatalf("Put(shared digest) = %#v, error = %v; want reused snapshot", shared, err)
			}
			sharedRollback, err := fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
				Target: profile, TargetDigest: original.Policy.Digest, ExpectedDigest: shared.Policy.Digest,
			})
			if err != nil || sharedRollback.Policy.Digest != original.Policy.Digest {
				t.Fatalf("Rollback(own shared digest) = %#v, error = %v", sharedRollback, err)
			}

			if err := fixture.authoring.PurgeAgentHistory(
				fixture.ctx,
				heartbeat.WorkspaceRef{WorkspaceID: fixture.workspaceID},
				"coder",
				profile.AgentPath,
			); err != nil {
				t.Fatalf("PurgeAgentHistory(profile) error = %v", err)
			}
			profileHistory, err := fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: profile})
			if err != nil || len(profileHistory.Revisions) != 0 {
				t.Fatalf("History(purged profile) = %#v, error = %v", profileHistory, err)
			}
			baseHistory, err := fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: base})
			if err != nil || len(baseHistory.Revisions) != 2 {
				t.Fatalf("History(preserved default) = %#v, error = %v", baseHistory, err)
			}
		})
	}

	t.Run("Should delete only the managed HEARTBEAT file and append a delete revision", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Delete me", "Delete this advisory wake policy through the service."),
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}

		deleted, err := fixture.authoring.Delete(fixture.ctx, heartbeat.DeleteRequest{
			Target:         fixture.target,
			ExpectedDigest: created.Policy.Digest,
			Actor:          heartbeat.AuthoringIdentity{Kind: string(heartbeat.ActorKindUser), Ref: "tester"},
		})
		if err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if deleted.Policy.Present || deleted.Policy.Digest != "" || !deleted.Policy.Valid {
			t.Fatalf("Delete().Policy = %#v, want missing valid state", deleted.Policy)
		}
		if deleted.Snapshot.ID == "" ||
			deleted.Snapshot.Digest == "" ||
			deleted.Snapshot.Digest == created.Policy.Digest {
			t.Fatalf("Delete().Snapshot = %#v, want persisted absent-state snapshot", deleted.Snapshot)
		}
		if deleted.Revision.Operation != heartbeat.RevisionOperationDelete ||
			deleted.Revision.PreviousDigest != created.Policy.Digest ||
			deleted.Revision.NewDigest != "" ||
			deleted.Revision.NewSnapshotID != deleted.Snapshot.ID ||
			deleted.Revision.Body != "" {
			t.Fatalf("Delete().Revision = %#v, want delete transition", deleted.Revision)
		}
		if stat, err := os.Stat(fixture.heartbeatPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(HEARTBEAT.md) = %#v, error = %v, want %v", stat, err, os.ErrNotExist)
		}
		if stat, err := os.Stat(fixture.agentPath); err != nil {
			t.Fatalf("Stat(AGENT.md) = %#v, error = %v, want managed delete to leave agent file", stat, err)
		}
		assertHeartbeatRevisionCount(t, fixture, 2)
		assertHeartbeatSnapshotCount(t, fixture, 2)
	})

	t.Run("Should reject deleting absent HEARTBEAT content deterministically", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		_, err := fixture.authoring.Delete(fixture.ctx, heartbeat.DeleteRequest{
			Target: fixture.target,
		})
		if !errors.Is(err, heartbeat.ErrAuthoringNoPolicy) {
			t.Fatalf("Delete(absent) error = %v, want ErrAuthoringNoPolicy", err)
		}
		requireHeartbeatAuthoringCode(t, err, "heartbeat_no_policy")
		assertHeartbeatRevisionCount(t, fixture, 0)
	})

	t.Run("Should delete invalid current HEARTBEAT content without an expected digest", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		invalid := "---\nversion: 2\n---\nWake gently.\n"
		if err := os.WriteFile(fixture.heartbeatPath, []byte(invalid), 0o644); err != nil {
			t.Fatalf("WriteFile(invalid HEARTBEAT.md) error = %v", err)
		}
		status, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Status(invalid policy) error = %v", err)
		}
		if !status.Present || status.Valid || status.Digest != "" {
			t.Fatalf("Status(invalid policy) = %#v, want present invalid policy without digest", status)
		}

		deleted, err := fixture.authoring.Delete(fixture.ctx, heartbeat.DeleteRequest{
			Target: fixture.target,
			Actor:  heartbeat.AuthoringIdentity{Kind: string(heartbeat.ActorKindUser), Ref: "tester"},
		})
		if err != nil {
			t.Fatalf("Delete(invalid current) error = %v", err)
		}
		if deleted.Policy.Present || deleted.Policy.Digest != "" || !deleted.Policy.Valid {
			t.Fatalf("Delete(invalid current).Policy = %#v, want missing valid state", deleted.Policy)
		}
		if deleted.Revision.Operation != heartbeat.RevisionOperationDelete ||
			deleted.Revision.PreviousDigest != "" ||
			deleted.Revision.NewDigest != "" ||
			deleted.Revision.NewSnapshotID != deleted.Snapshot.ID {
			t.Fatalf("Delete(invalid current).Revision = %#v, want invalid delete transition", deleted.Revision)
		}
		if stat, err := os.Stat(fixture.heartbeatPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(HEARTBEAT.md) = %#v, error = %v, want %v", stat, err, os.ErrNotExist)
		}
		requirePreservedHeartbeat(t, fixture, deleted.Revision.ID, invalid)
		assertHeartbeatRevisionCount(t, fixture, 2)
		assertHeartbeatSnapshotCount(t, fixture, 1)
	})

	t.Run("Should stop wake prompts after managed delete", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Delete wake policy", "This policy must not survive deletion."),
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}
		if _, err := fixture.authoring.Delete(fixture.ctx, heartbeat.DeleteRequest{
			Target:         fixture.target,
			ExpectedDigest: created.Policy.Digest,
		}); err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		if err := fixture.db.RegisterSession(fixture.ctx, new(compozystore.SessionInfo{
			ID:            "sess-delete",
			AgentName:     "coder",
			Provider:      "claude",
			WorkspaceID:   fixture.workspaceID,
			ProfileID:     compozystore.DefaultProfileID,
			RuntimeStatus: compozystore.SessionRuntimeUnbound,
			State:         string(heartbeat.SessionHealthStateIdle),
			CreatedAt:     fixture.now,
			UpdatedAt:     fixture.now,
		})); err != nil {
			t.Fatalf("RegisterSession(sess-delete) error = %v", err)
		}

		prompter := &recordingHeartbeatPrompter{}
		wakeService, err := heartbeat.NewManagedWakeService(
			fixture.db,
			managedHeartbeatHealthReader{health: eligibleManagedWakeHealth(fixture, "sess-delete")},
			prompter,
			compozyconfig.DefaultHeartbeatConfig(),
			heartbeat.WithWakeClock(deterministicHeartbeatClock(fixture.now)),
		)
		if err != nil {
			t.Fatalf("NewManagedWakeService() error = %v", err)
		}

		decision, err := wakeService.Wake(fixture.ctx, heartbeat.WakeRequest{
			WorkspaceID: fixture.workspaceID,
			AgentName:   "coder",
			SessionID:   "sess-delete",
			Source:      heartbeat.WakeSourceManual,
		})
		if err != nil {
			t.Fatalf("Wake(after delete) error = %v", err)
		}
		if decision.Result != heartbeat.WakeResultSkipped ||
			decision.Reason != heartbeat.WakeReasonHeartbeatNoPolicy {
			t.Fatalf("Wake(after delete) = %#v, want no-policy skip", decision)
		}
		if got := len(prompter.requestsSnapshot()); got != 0 {
			t.Fatalf("wake prompts = %d, want 0 after managed delete", got)
		}
	})

	t.Run("Should rollback to delete revisions as absent policy", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		first, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Delete rollback first", "This policy will be deleted."),
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}
		deleted, err := fixture.authoring.Delete(fixture.ctx, heartbeat.DeleteRequest{
			Target:         fixture.target,
			ExpectedDigest: first.Policy.Digest,
		})
		if err != nil {
			t.Fatalf("Delete(first) error = %v", err)
		}
		second, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Delete rollback second", "Rollback should remove this policy."),
		})
		if err != nil {
			t.Fatalf("Put(second) error = %v", err)
		}

		rolledBack, err := fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
			Target:         fixture.target,
			RevisionID:     deleted.Revision.ID,
			ExpectedDigest: second.Policy.Digest,
		})
		if err != nil {
			t.Fatalf("Rollback(delete revision) error = %v", err)
		}
		if rolledBack.Policy.Present || rolledBack.Policy.Digest != "" || !rolledBack.Policy.Valid {
			t.Fatalf("Rollback(delete revision).Policy = %#v, want absent valid policy", rolledBack.Policy)
		}
		if rolledBack.Revision.Operation != heartbeat.RevisionOperationRollback ||
			rolledBack.Revision.PreviousDigest != second.Policy.Digest ||
			rolledBack.Revision.NewDigest != "" ||
			rolledBack.Revision.Body != "" {
			t.Fatalf("Rollback(delete revision).Revision = %#v, want rollback to absence", rolledBack.Revision)
		}
		if stat, err := os.Stat(fixture.heartbeatPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Stat(HEARTBEAT.md) = %#v, error = %v, want %v", stat, err, os.ErrNotExist)
		}
	})

	t.Run("Should restore prior policy bodies through validation CAS and append rollback history", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		firstBody := validHeartbeatBodyWithWindows("First policy", "Review the initial runtime state before waking.")
		first, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   firstBody,
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}
		secondBody := validHeartbeatBody("Second policy", "Review the newer runtime state before waking.")
		second, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target:         fixture.target,
			Body:           secondBody,
			ExpectedDigest: first.Policy.Digest,
		})
		if err != nil {
			t.Fatalf("Put(second) error = %v", err)
		}

		rolledBack, err := fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
			Target:         fixture.target,
			RevisionID:     first.Revision.ID,
			ExpectedDigest: second.Policy.Digest,
			Actor:          heartbeat.AuthoringIdentity{Kind: string(heartbeat.ActorKindAgent), Ref: "coder"},
		})
		if err != nil {
			t.Fatalf("Rollback(revision) error = %v", err)
		}
		if rolledBack.Policy.Digest != first.Policy.Digest {
			t.Fatalf("Rollback(revision).Policy.Digest = %q, want %q", rolledBack.Policy.Digest, first.Policy.Digest)
		}
		if rolledBack.Revision.Operation != heartbeat.RevisionOperationRollback ||
			rolledBack.Revision.PreviousDigest != second.Policy.Digest ||
			rolledBack.Revision.NewDigest != first.Policy.Digest ||
			rolledBack.Revision.Body != firstBody {
			t.Fatalf("Rollback(revision).Revision = %#v, want rollback to first body", rolledBack.Revision)
		}
		assertHeartbeatFileContent(t, fixture.heartbeatPath, firstBody)

		secondAgain, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target:         fixture.target,
			Body:           secondBody,
			ExpectedDigest: rolledBack.Policy.Digest,
		})
		if err != nil {
			t.Fatalf("Put(second again) error = %v", err)
		}
		rolledBackByDigest, err := fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
			Target:         fixture.target,
			TargetDigest:   first.Policy.Digest,
			ExpectedDigest: secondAgain.Policy.Digest,
		})
		if err != nil {
			t.Fatalf("Rollback(target digest) error = %v", err)
		}
		if rolledBackByDigest.Policy.Digest != first.Policy.Digest {
			t.Fatalf(
				"Rollback(target digest).Policy.Digest = %q, want %q",
				rolledBackByDigest.Policy.Digest,
				first.Policy.Digest,
			)
		}
		assertHeartbeatRevisionCount(t, fixture, 5)
	})

	for _, tc := range []struct {
		name   string
		mutate func(heartbeatFixture, string) (heartbeat.MutationResult, error)
	}{
		{
			name: "write",
			mutate: func(fixture heartbeatFixture, digest string) (heartbeat.MutationResult, error) {
				return fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
					Target:         fixture.target,
					Body:           validHeartbeatBody("Changed", "One line changed in the web app."),
					ExpectedDigest: digest,
				})
			},
		},
		{
			name: "delete",
			mutate: func(fixture heartbeatFixture, digest string) (heartbeat.MutationResult, error) {
				return fixture.authoring.Delete(fixture.ctx, heartbeat.DeleteRequest{
					Target:         fixture.target,
					ExpectedDigest: digest,
				})
			},
		},
	} {
		t.Run("Should restore hand-written HEARTBEAT text after a managed "+tc.name, func(t *testing.T) {
			t.Parallel()

			fixture := newHeartbeatFixture(t)
			handWritten := validHeartbeatBody("Mine", "Written in an editor.")
			if err := os.WriteFile(fixture.heartbeatPath, []byte(handWritten), 0o600); err != nil {
				t.Fatalf("WriteFile(HEARTBEAT.md) error = %v", err)
			}
			current, err := fixture.authoring.Validate(fixture.ctx, heartbeat.ValidateRequest{Target: fixture.target})
			if err != nil {
				t.Fatalf("Validate(current) error = %v", err)
			}
			changed, err := tc.mutate(fixture, current.Policy.Digest)
			if err != nil {
				t.Fatalf("%s error = %v", tc.name, err)
			}

			preserved := requirePreservedHeartbeat(t, fixture, changed.Revision.ID, handWritten)
			if preserved.NewDigest != current.Policy.Digest {
				t.Fatalf("preserved digest = %q, want %q", preserved.NewDigest, current.Policy.Digest)
			}
			if _, err := fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
				Target:         fixture.target,
				RevisionID:     preserved.ID,
				ExpectedDigest: changed.Policy.Digest,
			}); err != nil {
				t.Fatalf("Rollback(hand-written) error = %v", err)
			}
			assertHeartbeatFileContent(t, fixture.heartbeatPath, handWritten)
			assertHeartbeatRevisionCount(t, fixture, 3)
		})
	}

	t.Run("Should keep HEARTBEAT text that a rollback replaces or removes", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("First", "Written through the service."),
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}
		deleted, err := fixture.authoring.Delete(fixture.ctx, heartbeat.DeleteRequest{
			Target: fixture.target, ExpectedDigest: created.Policy.Digest,
		})
		if err != nil {
			t.Fatalf("Delete() error = %v", err)
		}
		for _, revisionID := range []string{created.Revision.ID, deleted.Revision.ID} {
			handWritten := validHeartbeatBody("Mine", "Written before the rollback to "+revisionID+".")
			if err := os.WriteFile(fixture.heartbeatPath, []byte(handWritten), 0o600); err != nil {
				t.Fatalf("WriteFile(HEARTBEAT.md) error = %v", err)
			}
			current, err := fixture.authoring.Validate(fixture.ctx, heartbeat.ValidateRequest{Target: fixture.target})
			if err != nil {
				t.Fatalf("Validate(current) error = %v", err)
			}
			rolledBack, err := fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
				Target: fixture.target, RevisionID: revisionID, ExpectedDigest: current.Policy.Digest,
			})
			if err != nil {
				t.Fatalf("Rollback(%s) error = %v", revisionID, err)
			}
			requirePreservedHeartbeat(t, fixture, rolledBack.Revision.ID, handWritten)
		}
	})

	t.Run("Should leave hand-written HEARTBEAT text in place when the history refuses it", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		handWritten := validHeartbeatBody("Mine", "Written in an editor.")
		if err := os.WriteFile(fixture.heartbeatPath, []byte(handWritten), 0o600); err != nil {
			t.Fatalf("WriteFile(HEARTBEAT.md) error = %v", err)
		}
		current, err := fixture.authoring.Validate(fixture.ctx, heartbeat.ValidateRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Validate(current) error = %v", err)
		}
		refused := errors.New("history is not available")
		service, err := heartbeat.NewManagedHeartbeatAuthoringService(
			refusingRevisionStore{AuthoringStore: fixture.db, err: refused},
		)
		if err != nil {
			t.Fatalf("NewManagedHeartbeatAuthoringService() error = %v", err)
		}
		if _, err := service.Put(fixture.ctx, heartbeat.PutRequest{
			Target:         fixture.target,
			Body:           validHeartbeatBody("Other", "Must not replace the original."),
			ExpectedDigest: current.Policy.Digest,
		}); !errors.Is(err, refused) {
			t.Fatalf("Put() error = %v, want %v", err, refused)
		}
		assertHeartbeatFileContent(t, fixture.heartbeatPath, handWritten)
		if _, err := service.Delete(fixture.ctx, heartbeat.DeleteRequest{
			Target:         fixture.target,
			ExpectedDigest: current.Policy.Digest,
		}); !errors.Is(err, refused) {
			t.Fatalf("Delete() error = %v, want %v", err, refused)
		}
		assertHeartbeatFileContent(t, fixture.heartbeatPath, handWritten)
	})

	t.Run("Should reject missing rollback revisions without mutating history", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		body := validHeartbeatBody("Rollback guard", "Rollback must select a real revision or snapshot.")
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   body,
		})
		if err != nil {
			t.Fatalf("Put(create) error = %v", err)
		}

		_, err = fixture.authoring.Rollback(fixture.ctx, heartbeat.RollbackRequest{
			Target:         fixture.target,
			RevisionID:     "hrev-missing",
			ExpectedDigest: created.Policy.Digest,
		})
		if !errors.Is(err, heartbeat.ErrRevisionNotFound) {
			t.Fatalf("Rollback(missing revision) error = %v, want ErrRevisionNotFound", err)
		}
		requireHeartbeatAuthoringCode(t, err, "revision_not_found")
		assertHeartbeatFileContent(t, fixture.heartbeatPath, body)
		assertHeartbeatRevisionCount(t, fixture, 1)
	})

	t.Run("Should persist revision history and snapshots across database reopen", func(t *testing.T) {
		t.Parallel()

		dbPath := filepath.Join(t.TempDir(), compozystore.GlobalDatabaseName)
		firstFixture := newHeartbeatFixtureWithDBPath(t, dbPath, compozyconfig.DefaultHeartbeatConfig())
		first, err := firstFixture.authoring.Put(firstFixture.ctx, heartbeat.PutRequest{
			Target: firstFixture.target,
			Body:   validHeartbeatBody("Persist first", "Persist the first policy snapshot."),
		})
		if err != nil {
			t.Fatalf("Put(first) error = %v", err)
		}
		second, err := firstFixture.authoring.Put(firstFixture.ctx, heartbeat.PutRequest{
			Target:         firstFixture.target,
			Body:           validHeartbeatBody("Persist second", "Persist the second policy snapshot."),
			ExpectedDigest: first.Policy.Digest,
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
		authoring, err := heartbeat.NewManagedHeartbeatAuthoringService(reopened)
		if err != nil {
			t.Fatalf("NewManagedHeartbeatAuthoringService(reopen) error = %v", err)
		}
		history, err := authoring.History(firstFixture.ctx, heartbeat.HistoryRequest{Target: firstFixture.target})
		if err != nil {
			t.Fatalf("History(reopen) error = %v", err)
		}
		if got, want := len(history.Revisions), 2; got != want {
			t.Fatalf("len(History(reopen).Revisions) = %d, want %d", got, want)
		}
		if history.Revisions[0].NewDigest != second.Policy.Digest ||
			history.Revisions[1].NewDigest != first.Policy.Digest {
			t.Fatalf("History(reopen).Revisions = %#v, want persisted newest-first order", history.Revisions)
		}
		snapshot, found, err := reopened.FindHeartbeatSnapshotByDigest(
			firstFixture.ctx,
			firstFixture.workspaceID,
			"coder",
			second.Policy.Digest,
			"",
		)
		if err != nil {
			t.Fatalf("FindHeartbeatSnapshotByDigest(reopen) error = %v", err)
		}
		if !found || snapshot.Digest != second.Policy.Digest {
			t.Fatalf("FindHeartbeatSnapshotByDigest(reopen) = %#v found=%v, want second digest", snapshot, found)
		}
	})
}

func TestManagedHeartbeatAuthoringServiceSafetyBoundaries(t *testing.T) {
	t.Parallel()

	t.Run("Should reserve all identifiers before writing the authored file", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		entropyErr := errors.New("entropy unavailable")
		calls := 0
		service, err := heartbeat.NewManagedHeartbeatAuthoringService(
			fixture.db,
			heartbeat.WithHeartbeatAuthoringIDGenerator(func(prefix string) (string, error) {
				calls++
				if calls == 2 {
					return "", entropyErr
				}
				return prefix + "-reserved", nil
			}),
		)
		if err != nil {
			t.Fatalf("NewManagedHeartbeatAuthoringService() error = %v", err)
		}

		result, err := service.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body: validHeartbeatBody(
				"Entropy failure",
				"Entropy failure must precede file publication.",
			),
		})
		if !errors.Is(err, entropyErr) {
			t.Fatalf("Put() error = %v, want %v", err, entropyErr)
		}
		if result.Policy.Present || result.Snapshot.ID != "" || result.Revision.ID != "" {
			t.Fatalf("Put() result = %#v, want zero publication", result)
		}
		if _, statErr := os.Stat(fixture.heartbeatPath); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("Stat(HEARTBEAT.md) error = %v, want not exist", statErr)
		}
		history, historyErr := service.History(
			fixture.ctx,
			heartbeat.HistoryRequest{Target: fixture.target},
		)
		if historyErr != nil {
			t.Fatalf("History() error = %v", historyErr)
		}
		if len(history.Revisions) != 0 {
			t.Fatalf("History().Revisions = %#v, want empty", history.Revisions)
		}
	})

	t.Run("Should reject path escapes, symlink targets, and missing agents deterministically", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		outsidePath := filepath.Join(filepath.Dir(fixture.root), "outside", "AGENT.md")
		_, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: withHeartbeatAgentPath(fixture.target, outsidePath),
			Body:   validHeartbeatBody("Traversal attempt", "Traversal attempts must not mutate files."),
		})
		if !errors.Is(err, heartbeat.ErrAuthoringPathRejected) {
			t.Fatalf("Put(traversal) error = %v, want ErrAuthoringPathRejected", err)
		}
		requireHeartbeatAuthoringCode(t, err, "heartbeat_path_escape")

		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privileges on windows")
		}
		linkedTarget := filepath.Join(fixture.root, "linked-heartbeat.md")
		if err := os.WriteFile(linkedTarget, []byte("linked target"), 0o644); err != nil {
			t.Fatalf("WriteFile(linked target) error = %v", err)
		}
		if err := os.Symlink(linkedTarget, fixture.heartbeatPath); err != nil {
			t.Fatalf("Symlink(HEARTBEAT.md) error = %v", err)
		}
		_, err = fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Symlink attempt", "Symlink attempts must not mutate files."),
		})
		if !errors.Is(err, heartbeat.ErrAuthoringPathRejected) {
			t.Fatalf("Put(symlink) error = %v, want ErrAuthoringPathRejected", err)
		}
		requireHeartbeatAuthoringCode(t, err, "heartbeat_path_escape")
		assertHeartbeatFileContent(t, linkedTarget, "linked target")

		missingTarget := fixture.target
		missingTarget.AgentName = "missing"
		_, err = fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: missingTarget})
		if !errors.Is(err, heartbeat.ErrAuthoringAgentNotFound) {
			t.Fatalf("History(missing agent) error = %v, want ErrAuthoringAgentNotFound", err)
		}
		requireHeartbeatAuthoringCode(t, err, "agent_not_found")
	})

	t.Run("Should reject an agent directory symlink swapped after CAS validation", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires elevated privileges on windows")
		}

		fixture := newHeartbeatFixture(t)
		externalAgentDir := filepath.Join(t.TempDir(), "external-agent")
		if err := os.MkdirAll(externalAgentDir, 0o755); err != nil {
			t.Fatalf("MkdirAll(external agent) error = %v", err)
		}
		externalHeartbeatPath := filepath.Join(externalAgentDir, heartbeat.FileName)
		if err := os.WriteFile(externalHeartbeatPath, []byte("external sentinel"), 0o644); err != nil {
			t.Fatalf("WriteFile(external HEARTBEAT.md) error = %v", err)
		}

		agentDir := filepath.Dir(fixture.agentPath)
		movedAgentDir := agentDir + "-before-swap"
		calls := 0
		service, err := heartbeat.NewManagedHeartbeatAuthoringService(
			fixture.db,
			heartbeat.WithHeartbeatAuthoringIDGenerator(func(prefix string) (string, error) {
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
			t.Fatalf("NewManagedHeartbeatAuthoringService() error = %v", err)
		}

		_, err = service.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body: validHeartbeatBody(
				"Reject swapped parent",
				"A swapped agent directory must not redirect managed authoring.",
			),
		})
		if !errors.Is(err, heartbeat.ErrAuthoringPathRejected) {
			t.Fatalf("Put(swapped parent) error = %v, want ErrAuthoringPathRejected", err)
		}
		requireHeartbeatAuthoringCode(t, err, "heartbeat_path_error")
		assertHeartbeatFileContent(t, externalHeartbeatPath, "external sentinel")
	})

	t.Run(
		"Should preserve session health, wake audit, and execution leases across authoring writes",
		func(t *testing.T) {
			t.Parallel()

			fixture := newHeartbeatFixture(t)
			session := compozystore.SessionInfo{
				ID:            "sess-authoring",
				AgentName:     "coder",
				Provider:      "claude",
				WorkspaceID:   fixture.workspaceID,
				ProfileID:     compozystore.DefaultProfileID,
				RuntimeStatus: compozystore.SessionRuntimeUnbound,
				State:         "active",
				CreatedAt:     fixture.now,
				UpdatedAt:     fixture.now,
			}
			if err := fixture.db.RegisterSession(fixture.ctx, &(session)); err != nil {
				t.Fatalf("RegisterSession() error = %v", err)
			}
			healthBefore, err := fixture.db.UpsertSessionHealth(
				fixture.ctx,
				managedHeartbeatSessionHealth(fixture.workspaceID, session.ID, fixture.now.Add(time.Minute)),
			)
			if err != nil {
				t.Fatalf("UpsertSessionHealth(before) error = %v", err)
			}

			claimedAt := time.Date(2026, 5, 2, 14, 0, 0, 0, time.UTC)
			execRecord := seedHeartbeatLeasedRunningExecution(
				fixture.ctx,
				t,
				fixture.db,
				fixture.workspaceID,
				session.ID,
				claimedAt,
			)

			first, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
				Target: fixture.target,
				Body:   validHeartbeatBody("Initial safety policy", "Initial policy does not touch runtime state."),
			})
			if err != nil {
				t.Fatalf("Put(first) error = %v", err)
			}
			second, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
				Target: fixture.target,
				Body: validHeartbeatBody(
					"Updated safety policy",
					"Updated policy remains advisory and does not touch runtime state.",
				),
				ExpectedDigest: first.Policy.Digest,
			})
			if err != nil {
				t.Fatalf("Put(second) error = %v", err)
			}
			if second.Policy.Digest == first.Policy.Digest {
				t.Fatalf("Put(second).Policy.Digest = %q, want changed digest", second.Policy.Digest)
			}

			healthAfter, err := fixture.db.GetSessionHealth(fixture.ctx, session.ID)
			if err != nil {
				t.Fatalf("GetSessionHealth(after) error = %v", err)
			}
			if healthAfter.Health != healthBefore.Health ||
				healthAfter.State != healthBefore.State ||
				healthAfter.ActivePrompt != healthBefore.ActivePrompt ||
				healthAfter.EligibleForWake != healthBefore.EligibleForWake ||
				!healthAfter.UpdatedAt.Equal(healthBefore.UpdatedAt) {
				t.Fatalf("session health after authoring = %#v, want unchanged %#v", healthAfter, healthBefore)
			}
			states, err := fixture.db.ListHeartbeatWakeState(fixture.ctx, heartbeat.WakeStateListQuery{
				WorkspaceID: fixture.workspaceID,
				AgentName:   "coder",
			})
			if err != nil {
				t.Fatalf("ListHeartbeatWakeState() error = %v", err)
			}
			if got := len(states); got != 0 {
				t.Fatalf("len(ListHeartbeatWakeState()) = %d, want 0", got)
			}
			events, err := fixture.db.ListHeartbeatWakeEvents(fixture.ctx, heartbeat.WakeEventListQuery{
				WorkspaceID: fixture.workspaceID,
				AgentName:   "coder",
			})
			if err != nil {
				t.Fatalf("ListHeartbeatWakeEvents() error = %v", err)
			}
			if got := len(events); got != 0 {
				t.Fatalf("len(ListHeartbeatWakeEvents()) = %d, want 0", got)
			}
			gotExec, err := fixture.db.GetExecution(fixture.ctx, execRecord.ID)
			if err != nil {
				t.Fatalf("GetExecution() error = %v", err)
			}
			if gotExec.Status != execRecord.Status ||
				gotExec.SessionID != execRecord.SessionID ||
				gotExec.ClaimTokenHash != execRecord.ClaimTokenHash ||
				!gotExec.LeaseUntil.Equal(execRecord.LeaseUntil) ||
				!gotExec.HeartbeatAt.Equal(execRecord.HeartbeatAt) ||
				gotExec.ClaimedBy != execRecord.ClaimedBy {
				t.Fatalf("execution after authoring = %#v, want ownership and lease unchanged", gotExec)
			}
		},
	)
}

func seedHeartbeatLeasedRunningExecution(
	ctx context.Context,
	t *testing.T,
	db *globaldb.GlobalDB,
	workspaceID string,
	sessionID string,
	claimedAt time.Time,
) execution.Execution {
	t.Helper()

	const runID = "looprun-authoring"
	ts := compozystore.FormatTimestamp(claimedAt.Add(-2 * time.Minute))
	if _, err := db.DB().ExecContext(
		ctx,
		`INSERT INTO loop_runs (
			id, profile_id, workspace_id, loop_name, status,
			generation, last_progress_at, inputs_json, created_at, started_at
		) VALUES (?, ?, ?, ?, 'running', 1, ?, '{}', ?, ?)`,
		runID, compozystore.DefaultProfileID, workspaceID, "heartbeat-safety", ts, ts, ts,
	); err != nil {
		t.Fatalf("insert loop_run %q: %v", runID, err)
	}
	svc, err := execution.NewService(
		execution.WithStore(db),
		execution.WithClock(func() time.Time { return claimedAt }),
	)
	if err != nil {
		t.Fatalf("execution.NewService() error = %v", err)
	}
	principal, err := actorpkg.DeriveDaemonContext("heartbeat-fixture", "heartbeat.authoring-fixture")
	if err != nil {
		t.Fatalf("DeriveDaemonContext() error = %v", err)
	}
	key := execution.Key{
		ReadScope:   actorpkg.ReadScope{ProfileID: compozystore.DefaultProfileID},
		WorkspaceID: workspaceID,
		RunID:       runID,
		ExecutionID: "exec-authoring",
	}
	gen := int64(1)
	idx := int64(0)
	if _, err := svc.Reserve(ctx, execution.Reservation{
		Key:            key,
		Kind:           execution.KindWorker,
		Generation:     &gen,
		NodeID:         "work",
		ItemIndex:      &idx,
		Origin:         principal.Origin,
		IdempotencyKey: "heartbeat-fixture-reserve",
		QueuedAt:       claimedAt.Add(-time.Minute),
	}, principal); err != nil {
		t.Fatalf("Reserve() error = %v", err)
	}
	claim, err := svc.Claim(ctx, execution.ClaimRequest{
		Key:           key,
		LeaseDuration: time.Hour,
		At:            claimedAt,
	}, principal)
	if err != nil {
		t.Fatalf("Claim() error = %v", err)
	}
	fence := execution.Fence{
		Key:        key,
		CellEpoch:  claim.Lease.CellEpoch,
		ClaimToken: claim.ClaimToken,
	}
	if _, err := svc.StartAction(ctx, fence, principal); err != nil {
		t.Fatalf("StartAction() error = %v", err)
	}
	if err := svc.BindSession(ctx, fence, sessionID); err != nil {
		t.Fatalf("BindSession() error = %v", err)
	}
	got, err := db.GetExecution(ctx, key.ExecutionID)
	if err != nil {
		t.Fatalf("GetExecution(seed) error = %v", err)
	}
	return got
}

func TestManagedHeartbeatStatusService(t *testing.T) {
	t.Parallel()

	t.Run("Should inspect policy using raised configured check-in caps", func(t *testing.T) {
		t.Parallel()
		fixture := newHeartbeatFixture(t)
		target := fixture.target
		target.CheckInLimits = &heartbeat.CheckInLimits{MaxToolCalls: 50, MaxWriteCalls: 10}
		written, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: target,
			Body:   "---\ncheck_ins:\n  max_tool_calls: 30\n  max_write_calls: 7\n---\nCheck pending work.\n",
		})
		if err != nil {
			t.Fatal(err)
		}
		got, err := fixture.status.Inspect(fixture.ctx, heartbeat.InspectRequest{Target: target})
		if err != nil || !got.Policy.Valid || got.Policy.Digest != written.Policy.Digest {
			t.Fatalf("inspect=%+v error=%v", got, err)
		}
	})

	// Invariant: external policy resolution preserves profile-specific persisted snapshots.
	// Owner: heartbeat status; canonical suite: TestManagedHeartbeatStatusService.
	t.Run("Should resolve external policy snapshots within the requested profile", func(t *testing.T) {
		t.Parallel()
		fixture := newHeartbeatFixture(t)
		target := fixture.target
		target.WorkspaceID = ""
		target.ProfileID = "profile-external"
		written, err := fixture.authoring.Put(
			fixture.ctx,
			heartbeat.PutRequest{Target: target, Body: validHeartbeatBody("External policy", "Profile policy.")},
		)
		if err != nil {
			t.Fatal(err)
		}
		service, err := heartbeat.NewManagedHeartbeatStatusService(
			fixture.db,
			heartbeat.WithHeartbeatStatusPolicyResolver(
				heartbeatPolicyResolverFunc(
					func(context.Context, heartbeat.AuthoringTarget) (heartbeat.ResolvedPolicy, bool, error) {
						return written.Policy, true, nil
					},
				),
			),
		)
		if err != nil {
			t.Fatal(err)
		}
		got, err := service.Inspect(fixture.ctx, heartbeat.InspectRequest{Target: target})
		if err != nil || got.Snapshot == nil || got.Snapshot.ID != written.Snapshot.ID ||
			got.Snapshot.ProfileID != target.ProfileID {
			t.Fatalf("inspect=%+v error=%v", got, err)
		}
	})

	t.Run("Should reject nil status store", func(t *testing.T) {
		t.Parallel()

		service, err := heartbeat.NewManagedHeartbeatStatusService(nil)
		if err == nil {
			t.Fatalf("NewManagedHeartbeatStatusService(nil) = %#v, want error", service)
		}
	})

	t.Run("Should compose policy, config, wake state, and session health", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		written, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Compose status", "Compose advisory policy with runtime health."),
		})
		if err != nil {
			t.Fatalf("Put(policy) error = %v", err)
		}
		registerManagedHeartbeatSession(t, fixture, "sess-status")
		health, err := fixture.db.UpsertSessionHealth(
			fixture.ctx,
			managedHeartbeatStaleSessionHealth(fixture.workspaceID, "sess-status", fixture.now.Add(time.Minute)),
		)
		if err != nil {
			t.Fatalf("UpsertSessionHealth() error = %v", err)
		}
		wakeState, err := fixture.db.UpsertHeartbeatWakeState(fixture.ctx, heartbeat.WakeState{
			WorkspaceID:      fixture.workspaceID,
			AgentName:        "coder",
			SessionID:        "sess-status",
			PolicySnapshotID: written.Snapshot.ID,
			LastWakeAt:       fixture.now.Add(2 * time.Minute),
			NextAllowedAt:    fixture.now.Add(time.Hour),
			CoalescedCount:   2,
			LastResult:       heartbeat.WakeResultCoalesced,
			LastReason:       heartbeat.WakeReasonCoalesced,
			UpdatedAt:        fixture.now.Add(3 * time.Minute),
		})
		if err != nil {
			t.Fatalf("UpsertHeartbeatWakeState() error = %v", err)
		}

		status, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{
			Target:               fixture.target,
			SessionID:            "sess-status",
			IncludeSessionHealth: true,
		})
		if err != nil {
			t.Fatalf("Status() error = %v", err)
		}
		if !status.Valid || !status.Present || !status.Active ||
			status.Digest != written.Policy.Digest ||
			status.SnapshotID != written.Snapshot.ID ||
			status.ConfigDigest != written.Policy.ConfigDigest {
			t.Fatalf("Status() = %#v, want current policy snapshot and config digest", status)
		}
		if status.WakeState == nil || status.WakeState.SessionID != wakeState.SessionID ||
			status.WakeState.LastReason != heartbeat.WakeReasonCoalesced {
			t.Fatalf("Status().WakeState = %#v, want composed wake state %#v", status.WakeState, wakeState)
		}
		if status.SessionHealth == nil || status.SessionHealth.SessionID != health.SessionID ||
			status.SessionHealth.Health != heartbeat.SessionHealthStale ||
			status.SessionHealth.EligibleForWake {
			t.Fatalf(
				"Status().SessionHealth = %#v, want stale wake-ineligible health %#v",
				status.SessionHealth,
				health,
			)
		}
		if len(status.Diagnostics) != 0 {
			t.Fatalf("Status().Diagnostics = %#v, want none", status.Diagnostics)
		}
	})

	t.Run("Should skip session health reads when session health is not requested", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		written, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Wake-only status", "Wake-state reads do not require session health."),
		})
		if err != nil {
			t.Fatalf("Put(policy) error = %v", err)
		}
		registerManagedHeartbeatSession(t, fixture, "sess-wake-only")
		wakeState, err := fixture.db.UpsertHeartbeatWakeState(fixture.ctx, heartbeat.WakeState{
			WorkspaceID:      fixture.workspaceID,
			AgentName:        "coder",
			SessionID:        "sess-wake-only",
			PolicySnapshotID: written.Snapshot.ID,
			LastWakeAt:       fixture.now.Add(2 * time.Minute),
			NextAllowedAt:    fixture.now.Add(time.Hour),
			CoalescedCount:   1,
			LastResult:       heartbeat.WakeResultSent,
			LastReason:       heartbeat.WakeReasonSent,
			UpdatedAt:        fixture.now.Add(3 * time.Minute),
		})
		if err != nil {
			t.Fatalf("UpsertHeartbeatWakeState() error = %v", err)
		}
		statusWithoutReader, err := heartbeat.NewManagedHeartbeatStatusService(fixture.db)
		if err != nil {
			t.Fatalf("NewManagedHeartbeatStatusService(no health reader) error = %v", err)
		}

		status, err := statusWithoutReader.Status(fixture.ctx, heartbeat.StatusRequest{
			Target:    fixture.target,
			SessionID: "sess-wake-only",
		})
		if err != nil {
			t.Fatalf("Status(wake-only) error = %v", err)
		}
		if status.SessionHealth != nil {
			t.Fatalf("Status(wake-only).SessionHealth = %#v, want nil", status.SessionHealth)
		}
		if status.WakeState == nil || status.WakeState.SessionID != wakeState.SessionID ||
			status.WakeState.LastReason != heartbeat.WakeReasonSent {
			t.Fatalf("Status(wake-only).WakeState = %#v, want wake state %#v", status.WakeState, wakeState)
		}
	})

	t.Run("Should inspect missing policy with config provenance and no snapshot", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		status, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Status(missing policy) error = %v", err)
		}
		if status.Present || status.Active || !status.Valid ||
			status.Digest != "" ||
			status.SnapshotID != "" ||
			status.ConfigDigest == "" ||
			status.ConfigProvenance.Digest != status.ConfigDigest {
			t.Fatalf("Status(missing policy) = %#v, want valid missing policy with config provenance", status)
		}
	})

	t.Run("Should inspect invalid policy as closed diagnostics without raw data leak", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		secret := "hb-secret-do-not-leak"
		cleanup := diagnostics.RegisterDynamicSecret(secret)
		t.Cleanup(cleanup)
		invalid := `---
summary: "` + secret + `
---
Wake gently.
`
		if err := os.WriteFile(fixture.heartbeatPath, []byte(invalid), 0o644); err != nil {
			t.Fatalf("WriteFile(invalid HEARTBEAT.md) error = %v", err)
		}

		status, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Status(invalid policy) error = %v", err)
		}
		if !status.Present || status.Valid || status.Active || status.SnapshotID != "" {
			t.Fatalf("Status(invalid policy) = %#v, want present invalid inactive policy without snapshot", status)
		}
		assertHeartbeatDiagnosticCode(t, status.Diagnostics, "heartbeat_malformed_frontmatter")
		if heartbeatDiagnosticsContain(status.Diagnostics, secret) {
			t.Fatalf("Status(invalid policy).Diagnostics leaked registered secret: %#v", status.Diagnostics)
		}
	})

	t.Run("Should report disabled config while keeping authored policy valid", func(t *testing.T) {
		t.Parallel()

		cfg := compozyconfig.DefaultHeartbeatConfig()
		cfg.Enabled = false
		fixture := newHeartbeatFixtureWithDBPath(t, filepath.Join(t.TempDir(), compozystore.GlobalDatabaseName), cfg)
		written, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Disabled config", "The policy remains authored but inactive while disabled."),
		})
		if err != nil {
			t.Fatalf("Put(disabled config) error = %v", err)
		}
		status, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{Target: fixture.target})
		if err != nil {
			t.Fatalf("Status(disabled config) error = %v", err)
		}
		if status.Enabled || status.Active || !status.Valid || !status.Present ||
			status.Digest != written.Policy.Digest ||
			status.ConfigDigest != written.Policy.ConfigDigest {
			t.Fatalf("Status(disabled config) = %#v, want present valid inactive policy", status)
		}
	})

	t.Run("Should reject missing and unsupported session health with closed status errors", func(t *testing.T) {
		t.Parallel()

		fixture := newHeartbeatFixture(t)
		if _, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{
			Target: fixture.target,
			Body:   validHeartbeatBody("Health error policy", "Session health errors stay closed."),
		}); err != nil {
			t.Fatalf("Put(policy) error = %v", err)
		}
		_, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{
			Target:               fixture.target,
			IncludeSessionHealth: true,
		})
		if !errors.Is(err, heartbeat.ErrSessionHealthNotFound) {
			t.Fatalf("Status(health without session id) error = %v, want ErrSessionHealthNotFound", err)
		}
		requireHeartbeatStatusCode(t, err, "session_not_found")

		statusWithoutReader, err := heartbeat.NewManagedHeartbeatStatusService(fixture.db)
		if err != nil {
			t.Fatalf("NewManagedHeartbeatStatusService(no health reader) error = %v", err)
		}
		_, err = statusWithoutReader.Status(fixture.ctx, heartbeat.StatusRequest{
			Target:               fixture.target,
			SessionID:            "sess-missing",
			IncludeSessionHealth: true,
		})
		if !errors.Is(err, heartbeat.ErrSessionHealthNotFound) {
			t.Fatalf("Status(no health reader) error = %v, want ErrSessionHealthNotFound", err)
		}
		requireHeartbeatStatusCode(t, err, "session_not_found")

		_, err = fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{
			Target:               fixture.target,
			SessionID:            "sess-missing",
			IncludeSessionHealth: true,
		})
		if !errors.Is(err, heartbeat.ErrSessionHealthNotFound) {
			t.Fatalf("Status(missing health) error = %v, want ErrSessionHealthNotFound", err)
		}
		requireHeartbeatStatusCode(t, err, "session_not_found")

		reader := managedHeartbeatHealthReader{
			health: heartbeat.SessionHealth{
				SessionID:   "sess-unsupported",
				WorkspaceID: fixture.workspaceID,
				AgentName:   "coder",
				State:       heartbeat.SessionHealthState("unsupported"),
				Health:      heartbeat.SessionHealthHealthy,
				UpdatedAt:   fixture.now,
			},
		}
		statusService, err := heartbeat.NewManagedHeartbeatStatusService(
			fixture.db,
			heartbeat.WithHeartbeatStatusSessionHealthReader(reader),
		)
		if err != nil {
			t.Fatalf("NewManagedHeartbeatStatusService(custom reader) error = %v", err)
		}
		_, err = statusService.Status(fixture.ctx, heartbeat.StatusRequest{
			Target:               fixture.target,
			SessionID:            "sess-unsupported",
			IncludeSessionHealth: true,
		})
		if !errors.Is(err, heartbeat.ErrInvalidSessionHealth) {
			t.Fatalf("Status(unsupported health) error = %v, want ErrInvalidSessionHealth", err)
		}
		requireHeartbeatStatusCode(t, err, "session_health_unsupported")
	})
}

func TestManagedHeartbeatDiskWake(t *testing.T) {
	t.Parallel()

	// Owner: managed heartbeat wake; autonomous sources select disk policy, not immutable snapshot recency.
	for _, source := range []heartbeat.WakeSource{heartbeat.WakeSourceScheduler, heartbeat.WakeSourceHarnessReentry} {
		t.Run("Should follow current policy reverts and deletion for "+string(source), func(t *testing.T) {
			t.Parallel()
			fixture := newHeartbeatFixture(t)
			registerManagedHeartbeatSession(t, fixture, "sess-current")
			now := fixture.now
			prompter := &recordingHeartbeatPrompter{}
			service, err := heartbeat.NewManagedWakeService(
				fixture.db,
				managedHeartbeatHealthReader{health: eligibleManagedWakeHealth(fixture, "sess-current")},
				prompter, fixture.target.Config,
				heartbeat.WithWakeClock(func() time.Time { return now }),
				heartbeat.WithWakeTargetResolver(func(
					context.Context, heartbeat.WakeRequest,
				) (heartbeat.AuthoringTarget, error) {
					return fixture.target, nil
				}),
			)
			if err != nil {
				t.Fatal(err)
			}
			req := heartbeat.WakeRequest{WorkspaceID: fixture.workspaceID,
				AgentName: "coder", SessionID: "sess-current", Source: source}
			var originalID string
			for index, summary := range []string{"Policy A", "Policy B", "Policy A"} {
				body := validHeartbeatBody(summary, "Inspect context.")
				if err := os.WriteFile(fixture.heartbeatPath, []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
				now = now.Add(10 * time.Minute)
				decision, err := service.Wake(fixture.ctx, req)
				if err != nil || decision.Result != heartbeat.WakeResultSent {
					t.Fatalf("wake %d = %+v, %v", index, decision, err)
				}
				if index == 0 {
					originalID = decision.PolicySnapshotID
				}
				if index == 2 && decision.PolicySnapshotID != originalID {
					t.Fatalf("reverted snapshot = %q, want %q", decision.PolicySnapshotID, originalID)
				}
				requests := prompter.requestsSnapshot()
				if len(requests) != index+1 || !strings.Contains(requests[index].Message, summary) {
					t.Fatalf("wake prompts = %+v", requests)
				}
			}
			assertHeartbeatSnapshotCount(t, fixture, 2)
			if err := os.Remove(fixture.heartbeatPath); err != nil {
				t.Fatal(err)
			}
			now = now.Add(10 * time.Minute)
			decision, err := service.Wake(fixture.ctx, req)
			if err != nil || decision.Reason != heartbeat.WakeReasonHeartbeatNoPolicy ||
				len(prompter.requestsSnapshot()) != 3 {
				t.Fatalf("deleted policy wake = %+v, %v", decision, err)
			}
		})
	}

	t.Run("Should bound resolved target limits by the shared scheduler cycle count", func(t *testing.T) {
		t.Parallel()
		fixture := newHeartbeatFixture(t)
		if err := os.WriteFile(fixture.heartbeatPath,
			[]byte(validHeartbeatBody("Batch policy", "Inspect context.")), 0o600); err != nil {
			t.Fatal(err)
		}
		limits := map[string]int{"sess-first": 1, "sess-lower": 1, "sess-higher": 3, "sess-global": 3}
		requests := make([]heartbeat.WakeRequest, 0, len(limits))
		for _, id := range []string{"sess-first", "sess-lower", "sess-higher", "sess-global"} {
			registerManagedHeartbeatSession(t, fixture, id)
			requests = append(requests, heartbeat.WakeRequest{WorkspaceID: fixture.workspaceID,
				AgentName: "coder", SessionID: id, Source: heartbeat.WakeSourceScheduler})
		}
		cfg := fixture.target.Config
		cfg.MaxWakesPerCycle = 2
		resolved := 0
		prompter := &recordingHeartbeatPrompter{}
		service, err := heartbeat.NewManagedWakeService(
			fixture.db,
			managedHeartbeatHealthReader{health: eligibleManagedWakeHealth(fixture, "sess-first")},
			prompter, cfg,
			heartbeat.WithWakeClock(func() time.Time { return fixture.now }),
			heartbeat.WithWakeTargetResolver(func(
				_ context.Context, req heartbeat.WakeRequest,
			) (heartbeat.AuthoringTarget, error) {
				resolved++
				target := fixture.target
				target.Config.MaxWakesPerCycle = limits[req.SessionID]
				return target, nil
			}),
		)
		if err != nil {
			t.Fatal(err)
		}
		decisions, err := service.WakeMany(fixture.ctx, requests)
		if err != nil || len(decisions) != len(requests) || resolved != len(requests) {
			t.Fatalf("batch = %+v, %v; resolved %d targets", decisions, err, resolved)
		}
		for index, want := range []heartbeat.WakeResult{
			heartbeat.WakeResultSent, heartbeat.WakeResultRateLimited,
			heartbeat.WakeResultSent, heartbeat.WakeResultRateLimited,
		} {
			if decisions[index].Result != want {
				t.Fatalf("decision %d = %+v, want %s", index, decisions[index], want)
			}
			if want == heartbeat.WakeResultRateLimited &&
				decisions[index].Reason != heartbeat.WakeReasonHeartbeatRateLimited {
				t.Fatalf("rate-limited decision %d = %+v", index, decisions[index])
			}
			state, err := fixture.db.GetHeartbeatWakeState(fixture.ctx,
				fixture.workspaceID, "coder", requests[index].SessionID)
			if err != nil || state.LastResult != want {
				t.Fatalf("persisted decision %d = %+v, %v", index, state, err)
			}
		}
		prompts := prompter.requestsSnapshot()
		if len(prompts) != 2 || prompts[0].SessionID != "sess-first" || prompts[1].SessionID != "sess-higher" {
			t.Fatalf("batch prompts = %+v", prompts)
		}
	})

	t.Run("Should use daemon config for a zero-config target and reject a different agent", func(t *testing.T) {
		t.Parallel()
		fixture := newHeartbeatFixture(t)
		cfg := fixture.target.Config
		cfg.WakeCooldown = 90 * time.Second
		body := validHeartbeatBody("Daemon config", "Inspect context.")
		if err := os.WriteFile(fixture.heartbeatPath, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		registerManagedHeartbeatSession(t, fixture, "sess-config")
		service, err := heartbeat.NewManagedWakeService(
			fixture.db,
			managedHeartbeatHealthReader{health: eligibleManagedWakeHealth(fixture, "sess-config")},
			&recordingHeartbeatPrompter{}, cfg,
		)
		if err != nil {
			t.Fatal(err)
		}
		target := fixture.target
		target.Config = compozyconfig.HeartbeatConfig{}
		req := heartbeat.WakeRequest{PolicyTarget: &target, WorkspaceID: fixture.workspaceID,
			AgentName: "coder", SessionID: "sess-config", Source: heartbeat.WakeSourceManual, DryRun: true}
		provenance, err := heartbeat.ConfigProvenanceFor(cfg)
		if err != nil {
			t.Fatal(err)
		}
		decision, err := service.Wake(fixture.ctx, req)
		if err != nil || decision.Result != heartbeat.WakeResultSent || decision.ConfigDigest != provenance.Digest {
			t.Fatalf("zero-config wake = %+v, %v", decision, err)
		}
		target.AgentName = "other"
		req.DryRun = false
		if _, err := service.Wake(fixture.ctx, req); !errors.Is(err, heartbeat.ErrInvalid) {
			t.Fatalf("mismatched target error = %v", err)
		}
		assertHeartbeatSnapshotCount(t, fixture, 0)
	})

	// Invariant: manual wake uses the same current disk policy as status, without an authoring revision.
	t.Run("Should resolve disk edits and persist only real wake snapshots", func(t *testing.T) {
		t.Parallel()
		fixture := newHeartbeatFixture(t)
		fixture.target.Config.WakeCooldown = 90 * time.Second
		registerManagedHeartbeatSession(t, fixture, "sess-disk")
		prompter := &recordingHeartbeatPrompter{}
		service, err := heartbeat.NewManagedWakeService(fixture.db,
			managedHeartbeatHealthReader{health: eligibleManagedWakeHealth(fixture, "sess-disk")},
			prompter, compozyconfig.DefaultHeartbeatConfig(),
			heartbeat.WithWakeClock(deterministicHeartbeatClock(fixture.now)),
			heartbeat.WithWakeIDGenerator(deterministicHeartbeatIDGenerator()))
		if err != nil {
			t.Fatal(err)
		}
		req := heartbeat.WakeRequest{PolicyTarget: &fixture.target, WorkspaceID: fixture.workspaceID,
			AgentName: "coder", SessionID: "sess-disk", Source: heartbeat.WakeSourceManual, DryRun: true}
		for _, summary := range []string{"Initial disk policy", "Edited disk policy"} {
			if err := os.WriteFile(
				fixture.heartbeatPath,
				[]byte(validHeartbeatBody(summary, "Inspect context.")),
				0o600,
			); err != nil {
				t.Fatal(err)
			}
			status, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{Target: fixture.target})
			if err != nil || !status.Active || status.SnapshotID != "" {
				t.Fatalf("disk status = %+v, %v", status, err)
			}
			decision, err := service.Wake(fixture.ctx, req)
			if err != nil || decision.Result != heartbeat.WakeResultSent || decision.PolicyDigest != status.Digest {
				t.Fatalf("disk wake = %+v, %v", decision, err)
			}
			assertHeartbeatRevisionCount(t, fixture, 0)
			assertHeartbeatSnapshotCount(t, fixture, 0)
		}
		req.DryRun = false
		decision, err := service.Wake(fixture.ctx, req)
		if err != nil || decision.Result != heartbeat.WakeResultSent || decision.PolicySnapshotID == "" {
			t.Fatalf("real disk wake = %+v, %v", decision, err)
		}
		assertHeartbeatSnapshotCount(t, fixture, 1)
		assertHeartbeatRevisionCount(t, fixture, 0)
		status, err := fixture.status.Status(fixture.ctx, heartbeat.StatusRequest{Target: fixture.target})
		if err != nil || status.SnapshotID != decision.PolicySnapshotID {
			t.Fatalf("persisted status = %+v, %v", status, err)
		}
		requests := prompter.requestsSnapshot()
		if len(requests) != 1 || !strings.Contains(requests[0].Message, "Edited disk policy") {
			t.Fatalf("prompts = %+v", requests)
		}
		req.DryRun = true
		dryRun, err := service.Wake(fixture.ctx, req)
		if err != nil || dryRun.PolicySnapshotID != decision.PolicySnapshotID {
			t.Fatalf("matching dry run = %+v, %v; want persisted snapshot identity", dryRun, err)
		}
		assertHeartbeatSnapshotCount(t, fixture, 1)
		assertHeartbeatRevisionCount(t, fixture, 0)
		if err := os.WriteFile(fixture.heartbeatPath, []byte("---\nsummary: [\n---\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		decision, err = service.Wake(fixture.ctx, req)
		if err != nil || decision.Reason != heartbeat.WakeReasonHeartbeatInvalid {
			t.Fatalf("invalid disk wake = %+v, %v", decision, err)
		}
		if err := os.Remove(fixture.heartbeatPath); err != nil {
			t.Fatal(err)
		}
		decision, err = service.Wake(fixture.ctx, req)
		if err != nil || decision.Reason != heartbeat.WakeReasonHeartbeatNoPolicy {
			t.Fatalf("removed disk wake = %+v, %v", decision, err)
		}
	})
}

type heartbeatFixture struct {
	ctx           context.Context
	db            *globaldb.GlobalDB
	authoring     *heartbeat.ManagedHeartbeatAuthoringService
	status        *heartbeat.ManagedHeartbeatStatusService
	root          string
	workspaceID   string
	agentPath     string
	heartbeatPath string
	target        heartbeat.AuthoringTarget
	now           time.Time
}

type managedHeartbeatHealthReader struct {
	health heartbeat.SessionHealth
	err    error
}

type recordingHeartbeatPrompter struct {
	mu       sync.Mutex
	requests []heartbeat.SyntheticWakePromptRequest
}

func (r managedHeartbeatHealthReader) GetSessionHealth(
	context.Context,
	string,
) (heartbeat.SessionHealth, error) {
	if r.err != nil {
		return heartbeat.SessionHealth{}, r.err
	}
	return r.health, nil
}

func (p *recordingHeartbeatPrompter) PromptHeartbeatWake(
	_ context.Context,
	req heartbeat.SyntheticWakePromptRequest,
) (heartbeat.SyntheticWakePromptResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	return heartbeat.SyntheticWakePromptResult{SyntheticPromptID: req.TurnID}, nil
}

func (p *recordingHeartbeatPrompter) requestsSnapshot() []heartbeat.SyntheticWakePromptRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]heartbeat.SyntheticWakePromptRequest(nil), p.requests...)
}

func eligibleManagedWakeHealth(fixture heartbeatFixture, sessionID string) heartbeat.SessionHealth {
	return heartbeat.SessionHealth{
		SessionID:       sessionID,
		WorkspaceID:     fixture.workspaceID,
		AgentName:       "coder",
		State:           heartbeat.SessionHealthStateIdle,
		Health:          heartbeat.SessionHealthHealthy,
		Attachable:      true,
		EligibleForWake: true,
		LastActivityAt:  fixture.now.Add(-2 * time.Minute),
		LastPresenceAt:  fixture.now.Add(-time.Minute),
		UpdatedAt:       fixture.now,
	}
}

func newHeartbeatFixture(t *testing.T) heartbeatFixture {
	t.Helper()

	return newHeartbeatFixtureWithDBPath(
		t,
		filepath.Join(t.TempDir(), compozystore.GlobalDatabaseName),
		compozyconfig.DefaultHeartbeatConfig(),
	)
}

func newHeartbeatFixtureWithDBPath(
	t *testing.T,
	dbPath string,
	cfg compozyconfig.HeartbeatConfig,
) heartbeatFixture {
	t.Helper()

	ctx := testutil.Context(t)
	root := t.TempDir()
	agentPath := writeHeartbeatAgentDefinition(t, root, "coder")
	if err := heartbeatTestStoreSeed.Clone(dbPath); err != nil {
		t.Fatalf("Clone(store seed) error = %v", err)
	}
	globalDB, err := globaldb.OpenGlobalDB(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenGlobalDB() error = %v", err)
	}
	t.Cleanup(func() {
		if err := globalDB.Close(testutil.Context(t)); err != nil {
			t.Errorf("Close(GlobalDB) error = %v", err)
		}
	})
	workspaceID := "ws-heartbeat-authoring"
	if err := globalDB.InsertWorkspace(ctx, compozyworkspace.Workspace{
		ID:      workspaceID,
		RootDir: root,
		Name:    "heartbeat-authoring",
	}); err != nil {
		t.Fatalf("InsertWorkspace() error = %v", err)
	}
	now := time.Date(2026, 5, 2, 12, 0, 0, 0, time.UTC)
	authoring, err := heartbeat.NewManagedHeartbeatAuthoringService(
		globalDB,
		heartbeat.WithHeartbeatAuthoringClock(deterministicHeartbeatClock(now)),
		heartbeat.WithHeartbeatAuthoringIDGenerator(deterministicHeartbeatIDGenerator()),
	)
	if err != nil {
		t.Fatalf("NewManagedHeartbeatAuthoringService() error = %v", err)
	}
	status, err := heartbeat.NewManagedHeartbeatStatusService(
		globalDB,
		heartbeat.WithHeartbeatStatusSessionHealthReader(globalDB),
	)
	if err != nil {
		t.Fatalf("NewManagedHeartbeatStatusService() error = %v", err)
	}
	target := heartbeat.AuthoringTarget{
		WorkspaceID:   workspaceID,
		WorkspaceRoot: root,
		AgentName:     "coder",
		AgentPath:     agentPath,
		Config:        cfg,
	}
	return heartbeatFixture{
		ctx:           ctx,
		db:            globalDB,
		authoring:     authoring,
		status:        status,
		root:          root,
		workspaceID:   workspaceID,
		agentPath:     agentPath,
		heartbeatPath: filepath.Join(filepath.Dir(agentPath), heartbeat.FileName),
		target:        target,
		now:           now,
	}
}

func writeHeartbeatAgentDefinition(t *testing.T, root string, agentName string) string {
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

func validHeartbeatBody(summary string, body string) string {
	return fmt.Sprintf(`---
version: "1"
enabled: true
summary: "%s"
preferences:
  min_interval: "30m"
context:
  include:
    - self
    - session_health
    - task
---
%s
`, summary, body)
}

func validHeartbeatBodyWithWindows(summary string, body string) string {
	return fmt.Sprintf(`---
version: "1"
enabled: true
summary: "%s"
preferences:
  min_interval: "30m"
  active_hours:
    - timezone: "America/Sao_Paulo"
      start: "08:00"
      end: "20:00"
  quiet_windows:
    - timezone: "America/Sao_Paulo"
      start: "22:00"
      end: "08:00"
context:
  include:
    - self
    - session_health
    - task
---
%s
`, summary, body)
}

func assertHeartbeatFileContent(t *testing.T, path string, want string) {
	t.Helper()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile(%q) error = %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("ReadFile(%q) = %q, want %q", path, string(got), want)
	}
}

func assertHeartbeatRevisionCount(t *testing.T, fixture heartbeatFixture, want int) {
	t.Helper()

	history, err := fixture.authoring.History(fixture.ctx, heartbeat.HistoryRequest{Target: fixture.target})
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if got := len(history.Revisions); got != want {
		t.Fatalf("len(History().Revisions) = %d, want %d", got, want)
	}
}

// requirePreservedHeartbeat checks that the change changeID directly follows a revision of body.
func requirePreservedHeartbeat(
	t *testing.T,
	fixture heartbeatFixture,
	changeID string,
	body string,
) heartbeat.Revision {
	t.Helper()

	history, err := fixture.authoring.History(
		fixture.ctx,
		heartbeat.HistoryRequest{Target: fixture.target, Limit: 2},
	)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if len(history.Revisions) != 2 || history.Revisions[0].ID != changeID ||
		history.Revisions[1].Operation != heartbeat.RevisionOperationWrite ||
		history.Revisions[1].ActorKind != heartbeat.ActorKindSystem ||
		history.Revisions[1].Body != body {
		t.Fatalf("History().Revisions = %#v, want %q over the preserved text %q", history.Revisions, changeID, body)
	}
	return history.Revisions[1]
}

// refusingRevisionStore refuses each new revision of a real store.
type refusingRevisionStore struct {
	heartbeat.AuthoringStore
	err error
}

func (s refusingRevisionStore) AppendHeartbeatRevision(
	context.Context,
	heartbeat.Revision,
) (heartbeat.Revision, error) {
	return heartbeat.Revision{}, s.err
}

func assertHeartbeatSnapshotCount(t *testing.T, fixture heartbeatFixture, want int) {
	t.Helper()

	snapshots, err := fixture.db.ListHeartbeatSnapshots(fixture.ctx, heartbeat.SnapshotListQuery{
		WorkspaceID: fixture.workspaceID,
		AgentName:   "coder",
	})
	if err != nil {
		t.Fatalf("ListHeartbeatSnapshots() error = %v", err)
	}
	if got := len(snapshots); got != want {
		t.Fatalf("len(ListHeartbeatSnapshots()) = %d, want %d", got, want)
	}
}

func requireHeartbeatAuthoringCode(t *testing.T, err error, code string) []heartbeat.Diagnostic {
	t.Helper()

	authoringErr, authoringErrMatched := errors.AsType[*heartbeat.AuthoringError](err)
	if !authoringErrMatched {
		t.Fatalf("error = %T %[1]v, want *heartbeat.AuthoringError", err)
	}
	if message := authoringErr.Error(); strings.TrimSpace(message) == "" {
		t.Fatal("AuthoringError.Error() = empty, want deterministic message")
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

func requireHeartbeatStatusCode(t *testing.T, err error, code string) {
	t.Helper()

	statusErr, statusErrMatched := errors.AsType[*heartbeat.StatusError](err)
	if !statusErrMatched {
		t.Fatalf("error = %T %[1]v, want *heartbeat.StatusError", err)
	}
	if message := statusErr.Error(); strings.TrimSpace(message) == "" {
		t.Fatal("StatusError.Error() = empty, want deterministic message")
	}
	if statusErr.Code != code {
		t.Fatalf(
			"StatusError.Code = %q, want %q; diagnostics=%#v",
			statusErr.Code,
			code,
			statusErr.Diagnostics,
		)
	}
}

func assertHeartbeatDiagnosticCode(t *testing.T, list []heartbeat.Diagnostic, code string) {
	t.Helper()

	for index := range list {
		if list[index].Code == code {
			return
		}
	}
	t.Fatalf("diagnostics = %#v, want code %q", list, code)
}

func heartbeatDiagnosticsContain(list []heartbeat.Diagnostic, needle string) bool {
	for index := range list {
		if strings.Contains(list[index].Message, needle) ||
			strings.Contains(list[index].Field, needle) ||
			strings.Contains(list[index].Section, needle) ||
			strings.Contains(list[index].SourcePath, needle) {
			return true
		}
	}
	return false
}

func withHeartbeatAgentPath(target heartbeat.AuthoringTarget, agentPath string) heartbeat.AuthoringTarget {
	target.AgentPath = agentPath
	return target
}

func deterministicHeartbeatClock(start time.Time) func() time.Time {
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

func deterministicHeartbeatIDGenerator() func(prefix string) (string, error) {
	var mu sync.Mutex
	counters := make(map[string]int)
	return func(prefix string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		counters[prefix]++
		return fmt.Sprintf("%s-%02d", prefix, counters[prefix]), nil
	}
}

func registerManagedHeartbeatSession(t *testing.T, fixture heartbeatFixture, sessionID string) {
	t.Helper()

	if err := fixture.db.RegisterSession(fixture.ctx, new(compozystore.SessionInfo{
		ID:            sessionID,
		AgentName:     "coder",
		Provider:      "claude",
		WorkspaceID:   fixture.workspaceID,
		ProfileID:     compozystore.DefaultProfileID,
		RuntimeStatus: compozystore.SessionRuntimeUnbound,
		State:         "active",
		CreatedAt:     fixture.now,
		UpdatedAt:     fixture.now,
	})); err != nil {
		t.Fatalf("RegisterSession(%q) error = %v", sessionID, err)
	}
}

func managedHeartbeatSessionHealth(
	workspaceID string,
	sessionID string,
	updatedAt time.Time,
) heartbeat.SessionHealth {
	return heartbeat.SessionHealth{
		SessionID:       sessionID,
		WorkspaceID:     workspaceID,
		AgentName:       "coder",
		State:           heartbeat.SessionHealthStateIdle,
		Health:          heartbeat.SessionHealthHealthy,
		Attachable:      true,
		EligibleForWake: true,
		LastActivityAt:  updatedAt.Add(-2 * time.Minute),
		LastPresenceAt:  updatedAt.Add(-time.Minute),
		UpdatedAt:       updatedAt,
	}
}

func managedHeartbeatStaleSessionHealth(
	workspaceID string,
	sessionID string,
	updatedAt time.Time,
) heartbeat.SessionHealth {
	health := managedHeartbeatSessionHealth(workspaceID, sessionID, updatedAt)
	health.Health = heartbeat.SessionHealthStale
	health.EligibleForWake = false
	health.IneligibilityReason = string(heartbeat.SessionHealthReasonStale)
	return health
}

type heartbeatPolicyResolverFunc func(
	context.Context,
	heartbeat.AuthoringTarget,
) (heartbeat.ResolvedPolicy, bool, error)

func (f heartbeatPolicyResolverFunc) ResolveHeartbeatPolicy(
	ctx context.Context,
	target heartbeat.AuthoringTarget,
) (heartbeat.ResolvedPolicy, bool, error) {
	return f(ctx, target)
}

var _ heartbeat.PolicyResolver = heartbeatPolicyResolverFunc(nil)

func TestHeartbeatSourceRoundTrip(t *testing.T) {
	t.Run("Should preserve source order and parameters through managed authoring [UT-002]", func(t *testing.T) {
		t.Parallel()
		fixture := newHeartbeatFixture(t)
		body := "---\ncontext:\n  include: []\n  sources:\n    - id: second\n      script: poll\n      with: {b: 2, a: 1}\n    - id: first\n      kind: sample/issues\n---\nWatch external facts.\n"
		created, err := fixture.authoring.Put(fixture.ctx, heartbeat.PutRequest{Target: fixture.target, Body: body})
		if err != nil {
			t.Fatal(err)
		}
		reloaded, err := fixture.authoring.Validate(fixture.ctx, heartbeat.ValidateRequest{Target: fixture.target})
		if err != nil {
			t.Fatal(err)
		}
		refs := reloaded.Policy.Preferences.Context.Sources
		if len(refs) != 2 || refs[0].ID != "second" || refs[1].ID != "first" ||
			string(refs[0].With) != `{"a":1,"b":2}` ||
			created.Policy.Digest != reloaded.Policy.Digest {
			t.Fatalf("sources=%+v", refs)
		}
		persisted, err := os.ReadFile(filepath.Join(filepath.Dir(fixture.target.AgentPath), heartbeat.FileName))
		if err != nil || string(persisted) != body {
			t.Fatalf("persisted=%s err=%v", persisted, err)
		}
	})
}
