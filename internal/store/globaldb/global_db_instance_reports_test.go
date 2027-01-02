package globaldb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/agentmemory"
	automation "github.com/compozy/compozy/internal/automation/model"
	"github.com/compozy/compozy/internal/heartbeat"
	"github.com/compozy/compozy/internal/heartbeat/source"
	"github.com/compozy/compozy/internal/notifications"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb/sqlcgen"
	"github.com/compozy/compozy/internal/telemetry"
	"github.com/compozy/compozy/internal/testutil/otlptest"
	toolspkg "github.com/compozy/compozy/internal/tools"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestInstanceSkillReviewLedger(t *testing.T) {
	t.Run("Should propose an inert draft and link its report [UT-040]", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('proposal-instance',?,'coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`, store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		scanRoot := filepath.Join(root, "skills")
		service := agentinstance.SkillProposalService{
			Store:     db.SkillReviews(),
			Evidence:  instanceScopedEvidence{},
			DraftRoot: filepath.Join(root, "drafts"),
			ScanRoots: []string{scanRoot},
		}
		instance := agentinstance.Instance{
			ID:        "proposal-instance",
			ProfileID: store.DefaultProfileID,
			AgentName: "coder",
		}
		input := testSkillProposalInput("review-changes", "Review changes", "Read the diff and report findings.")
		proposed, err := service.Propose(ctx, workspaceaccess.ActorRef{Operator: true}, instance, scanRoot, input)
		if err != nil {
			t.Fatal(err)
		}
		review := proposed.Review
		if review.State != "pending" {
			t.Fatalf("state=%s", review.State)
		}
		if _, err := os.Stat(scanRoot); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("proposal created a scan root: %v", err)
		}
		if _, err := agentinstance.ReadSkillDraft(t.Context(), review.DraftPath, review.Digest); err != nil {
			t.Fatal(err)
		}
		var payload, reportID string
		if err := db.DB().QueryRowContext(ctx, "SELECT payload,id FROM agent_instance_reports WHERE source_key = ?",
			"skill_review:"+review.ID).Scan(&payload, &reportID); err != nil {
			t.Fatal(err)
		}
		notice, err := db.Instances().Notice(ctx, instance.ID, "report:"+reportID)
		if err != nil || notice.Counted || notice.Decision != agentinstance.NoticeSent {
			t.Fatal(notice, err)
		}
		var report struct {
			SkillReviewID string `json:"skill_review_id"`
		}
		if err := json.Unmarshal([]byte(payload), &report); err != nil || report.SkillReviewID != review.ID {
			t.Fatalf("report link: %+v %v", report, err)
		}
		// UT-049: the pending duplicate is returned unchanged, keeping its lesson and its one draft.
		retryInput := input
		retryInput.Lesson.Lesson = "A different lesson for the same contents."
		retry, err := service.Propose(ctx, workspaceaccess.ActorRef{Operator: true}, instance, scanRoot, retryInput)
		if err != nil || !retry.Duplicate || retry.Review.ID != review.ID ||
			retry.Review.Lesson != review.Lesson {
			t.Fatalf("retry: %+v %v", retry, err)
		}
		entries, err := os.ReadDir(service.DraftRoot)
		if err != nil || len(entries) != 1 {
			t.Fatalf("draft retention: %d %v", len(entries), err)
		}
		if err := service.Reject(
			ctx,
			workspaceaccess.ActorRef{},
			instance,
			review.ID,
			review.Digest,
			"operator",
			scanRoot,
		); !errors.Is(
			err,
			agentinstance.ErrSkillReviewOperatorOnly,
		) {
			t.Fatalf("agent rejection: %v", err)
		}
		operator := workspaceaccess.ActorRef{Operator: true}
		foreign := instance
		foreign.WorkspaceID = "foreign-workspace"
		if _, _, err := service.Review(
			ctx,
			operator,
			foreign,
			review.ID,
		); !errors.Is(
			err,
			agentinstance.ErrSkillReviewNotFound,
		) {
			t.Fatalf("foreign review: %v", err)
		}
		if err := service.Reject(
			ctx,
			operator,
			instance,
			review.ID,
			"stale-digest",
			"operator",
			scanRoot,
		); !errors.Is(
			err,
			agentinstance.ErrSkillReviewStale,
		) {
			t.Fatalf("stale rejection: %v", err)
		}
		if err := service.Reject(ctx, operator, instance, review.ID, review.Digest, "operator", scanRoot); err != nil {
			t.Fatal(err)
		}
		rejected, err := service.Propose(ctx, operator, instance, scanRoot, input)
		if !errors.Is(err, agentinstance.ErrSkillProposePreviouslyRejected) ||
			!strings.Contains(err.Error(), review.ID) || rejected.Review.ID != review.ID {
			t.Fatalf("rejected reproposal: %+v %v", rejected, err)
		}
		if entries, err := os.ReadDir(service.DraftRoot); err != nil || len(entries) != 1 {
			t.Fatalf("refused reproposal kept a draft: %d %v", len(entries), err)
		}
		rows, err := service.Reviews(ctx, operator, instance, agentinstance.SkillReviewQuery{Limit: 10})
		if err != nil || len(rows) != 1 || rows[0].State != "rejected" {
			t.Fatalf("reviews: %+v %v", rows, err)
		}
		input.Body = "Read the diff and verify the changed behavior."
		changedResult, err := service.Propose(ctx, operator, instance, scanRoot, input)
		if err != nil {
			t.Fatal(err)
		}
		changed := changedResult.Review
		if _, err := service.Approve(
			ctx,
			workspaceaccess.ActorRef{},
			instance,
			changed.ID,
			changed.Digest,
			"operator",
			scanRoot,
		); !errors.Is(
			err,
			agentinstance.ErrSkillReviewOperatorOnly,
		) {
			t.Fatalf("agent approval: %v", err)
		}
		if _, err := service.Approve(
			ctx,
			operator,
			instance,
			changed.ID,
			"old-digest",
			"operator",
			scanRoot,
		); !errors.Is(
			err,
			agentinstance.ErrSkillReviewStale,
		) {
			t.Fatalf("stale approval: %v", err)
		}
		if _, err := service.Approve(
			ctx,
			operator,
			instance,
			changed.ID,
			changed.Digest,
			"operator",
			scanRoot,
		); err != nil {
			t.Fatal(err)
		}
		draft, err := agentinstance.ReadSkillDraft(t.Context(), changed.DraftPath, changed.Digest)
		if err != nil {
			t.Fatal(err)
		}
		installed, err := os.ReadFile(filepath.Join(scanRoot, input.Name, "SKILL.md"))
		if err != nil || string(installed) != draft.Files[0].Content {
			t.Fatalf("installed contents: %v", err)
		}
		if _, err := service.Approve(
			ctx,
			operator,
			instance,
			changed.ID,
			changed.Digest,
			"operator",
			scanRoot,
		); err != nil {
			t.Fatalf("approval retry: %v", err)
		}
		approved, err := db.SkillReviews().GetReview(ctx, changed.ID)
		if err != nil || approved.State != "approved" || approved.DecidedVia != "operator" {
			t.Fatalf("approval ledger: %+v %v", approved, err)
		}
		// Business Rule 4: approved contents are installed, so proposing them again is refused
		// instead of opening another pending review.
		if again, err := service.Propose(ctx, operator, instance, scanRoot, input); !errors.Is(
			err,
			agentinstance.ErrSkillProposeNameTaken,
		) {
			t.Fatalf("reproposal of installed contents: %+v %v", again, err)
		}
		if pending, err := service.Reviews(
			ctx, operator, instance, agentinstance.SkillReviewQuery{State: "pending", Limit: 10},
		); err != nil || len(pending) != 0 {
			t.Fatalf("pending after refused reproposal: %+v %v", pending, err)
		}
	})
	t.Run("Should keep a committed install and project it on the next reconcile [UT-069]", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('rollback-instance',?,'coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`, store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		scanRoot := filepath.Join(root, "skills")
		projectErr := errors.New("ledger write failed")
		failing := agentinstance.SkillProposalService{
			Store:     failingProjectionStore{SkillReviewStore: db.SkillReviews(), err: projectErr},
			Evidence:  instanceScopedEvidence{},
			DraftRoot: filepath.Join(root, "drafts"),
			ScanRoots: []string{scanRoot},
			HomeID:    "home-a",
		}
		instance := agentinstance.Instance{
			ID: "rollback-instance", ProfileID: store.DefaultProfileID, AgentName: "coder",
		}
		operator := workspaceaccess.ActorRef{Operator: true}
		proposed, err := failing.Propose(
			ctx, operator, instance, scanRoot,
			testSkillProposalInput("rollback-skill", "Rollback", "Check the rollback."),
		)
		if err != nil {
			t.Fatal(err)
		}
		review := proposed.Review
		result, err := failing.Approve(ctx, operator, instance, review.ID, review.Digest, "operator", scanRoot)
		if err != nil || !result.Committed || !errors.Is(result.Warning, projectErr) {
			t.Fatalf("Approve() = %+v, %v; want committed with the projection warning", result, err)
		}
		installed := filepath.Join(scanRoot, "rollback-skill")
		digest, err := agentinstance.SkillTreeDigest(t.Context(), installed)
		if err != nil {
			t.Fatalf("committed skill missing after the projection failed: %v", err)
		}
		pending, err := db.SkillReviews().GetReview(ctx, review.ID)
		if err != nil || pending.State != "pending" {
			t.Fatalf("review after failed projection = %+v, %v; want pending", pending, err)
		}
		healthy := failing
		healthy.Store = db.SkillReviews()
		if err := healthy.ReconcileTargetRoot(ctx, scanRoot); err != nil {
			t.Fatalf("ReconcileTargetRoot() = %v", err)
		}
		approved, err := db.SkillReviews().GetReview(ctx, review.ID)
		if err != nil || approved.State != "approved" || approved.InstalledDigest != digest ||
			approved.DecidedVia != "operator" || approved.PrevInstallMarker != nil {
			t.Fatalf("reconciled review = %+v, %v; want approved with the installed digest", approved, err)
		}
		if after, err := agentinstance.SkillTreeDigest(t.Context(), installed); err != nil || after != digest {
			t.Fatalf("reconcile changed committed files: %s %v", after, err)
		}
	})

	t.Run("Should refuse rejected edit contents against the same base only [UT-050]", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('edit-instance',?,'coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`, store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		scanRoot := filepath.Join(root, "skills")
		skillDir := filepath.Join(scanRoot, "review-changes")
		if err := os.MkdirAll(skillDir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: review-changes\n"+
			"description: Base\n---\n\nBase body"), 0o600); err != nil {
			t.Fatal(err)
		}
		service := agentinstance.SkillProposalService{
			Store:     db.SkillReviews(),
			Evidence:  instanceScopedEvidence{},
			DraftRoot: filepath.Join(root, "drafts"),
			ScanRoots: []string{scanRoot},
			HomeID:    "home-a",
		}
		instance := agentinstance.Instance{ID: "edit-instance", ProfileID: store.DefaultProfileID, AgentName: "coder"}
		operator := workspaceaccess.ActorRef{Operator: true}
		input := testSkillProposalInput("review-changes", "Review changes", "Read the diff twice.")
		input.Mode = agentinstance.SkillProposalEdit
		first, err := service.Propose(ctx, operator, instance, scanRoot, input)
		if err != nil {
			t.Fatal(err)
		}
		stored, err := db.SkillReviews().GetReview(ctx, first.Review.ID)
		if err != nil || stored.Kind != agentinstance.SkillProposalEdit || stored.SnapshotPath == "" ||
			stored.SnapshotPath != first.Review.SnapshotPath || stored.ProposedDigest != first.Review.ProposedDigest ||
			stored.BaseDigest != first.Review.BaseDigest {
			t.Fatalf("stored edit review = %+v, %v", stored, err)
		}
		if err := service.Reject(ctx, operator, instance, stored.ID, stored.Digest, "operator", scanRoot); err != nil {
			t.Fatal(err)
		}
		again, err := service.Propose(ctx, operator, instance, scanRoot, input)
		if !errors.Is(err, agentinstance.ErrSkillProposePreviouslyRejected) || again.Review.ID != stored.ID {
			t.Fatalf("same base: %+v %v", again, err)
		}
		// Snapshots live as long as their review: the refused proposal leaves only the first draft and snapshot.
		if entries, err := os.ReadDir(service.DraftRoot); err != nil || len(entries) != 2 {
			t.Fatalf("drafts after a refused edit: %d %v", len(entries), err)
		}
		if err := os.WriteFile(filepath.Join(skillDir, "notes.md"), []byte("operator notes"), 0o600); err != nil {
			t.Fatal(err)
		}
		changed, err := service.Propose(ctx, operator, instance, scanRoot, input)
		if err != nil || changed.Duplicate || changed.Review.ID == stored.ID ||
			changed.Review.State != "pending" || changed.Review.Digest != stored.Digest ||
			changed.Review.BaseDigest == stored.BaseDigest {
			t.Fatalf("changed base: %+v %v", changed, err)
		}
	})

	t.Run("Should project reverts, accept reverted contents again and keep snapshots [UT-051 IT-020]",
		func(t *testing.T) {
			t.Parallel()
			db := openTestGlobalDB(t)
			ctx := t.Context()
			_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('revert-instance',?,'coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`,
				store.DefaultProfileID)
			if err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			scanRoot := filepath.Join(root, "skills")
			newService := func() agentinstance.SkillProposalService {
				return agentinstance.SkillProposalService{
					Store:     db.SkillReviews(),
					Evidence:  instanceScopedEvidence{},
					DraftRoot: filepath.Join(root, "drafts"),
					ScanRoots: []string{scanRoot},
					HomeID:    "home-a",
				}
			}
			service := newService()
			instance := agentinstance.Instance{
				ID:        "revert-instance",
				ProfileID: store.DefaultProfileID,
				AgentName: "coder",
			}
			operator := workspaceaccess.ActorRef{Operator: true}
			input := testSkillProposalInput("review-changes", "Review changes", "Read the diff twice.")
			first, err := service.Propose(ctx, operator, instance, scanRoot, input)
			if err != nil {
				t.Fatal(err)
			}
			review := first.Review
			if _, err := service.Approve(ctx, operator, instance, review.ID, review.Digest, "operator:p",
				scanRoot); err != nil {
				t.Fatal(err)
			}
			// An edit approved and reverted, and one rejected: both keep their base snapshots.
			edit := testSkillProposalInput("review-changes", "Review changes", "Read the diff three times.")
			edit.Mode = agentinstance.SkillProposalEdit
			approvedEdit, err := service.Propose(ctx, operator, instance, scanRoot, edit)
			if err != nil {
				t.Fatal(err)
			}
			rejectInput := testSkillProposalInput("review-changes", "Review changes", "Skip the diff.")
			rejectInput.Mode = agentinstance.SkillProposalEdit
			rejectedEdit, err := service.Propose(ctx, operator, instance, scanRoot, rejectInput)
			if err != nil {
				t.Fatal(err)
			}
			if err := service.Reject(ctx, operator, instance, rejectedEdit.Review.ID, rejectedEdit.Review.Digest,
				"operator:p", scanRoot); err != nil {
				t.Fatal(err)
			}
			editID, editDigest := approvedEdit.Review.ID, approvedEdit.Review.Digest
			if _, err := service.Approve(
				ctx,
				operator,
				instance,
				editID,
				editDigest,
				"operator:p",
				scanRoot,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := service.Revert(
				ctx,
				operator,
				instance,
				editID,
				editDigest,
				"operator:p",
				scanRoot,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := service.Revert(ctx, operator, instance, review.ID, review.Digest, "operator:p",
				scanRoot); err != nil {
				t.Fatal(err)
			}
			reverted, err := db.SkillReviews().GetReview(ctx, review.ID)
			if err != nil || reverted.State != agentinstance.SkillReviewReverted ||
				reverted.RevertedBy != "operator:p" ||
				reverted.RevertedAt == nil {
				t.Fatalf("reverted review = %+v, %v", reverted, err)
			}
			if _, err := os.Stat(filepath.Join(scanRoot, "review-changes")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("reverted skill still installed: %v", err)
			}
			again, err := service.Propose(ctx, operator, instance, scanRoot, input)
			if err != nil || again.Duplicate || again.Review.ID == review.ID || again.Review.State != "pending" ||
				again.Review.Digest != review.Digest {
				t.Fatalf("re-proposal after revert = %+v, %v", again, err)
			}
			// A restarted home reconciles the target root; terminal reviews keep their snapshots.
			restarted := newService()
			if err := restarted.ReconcileTargetRoot(ctx, scanRoot); err != nil {
				t.Fatal(err)
			}
			for _, id := range []string{approvedEdit.Review.ID, rejectedEdit.Review.ID} {
				stored, err := db.SkillReviews().GetReview(ctx, id)
				if err != nil {
					t.Fatal(err)
				}
				contents, err := agentinstance.ReadSkillReviewContents(t.Context(), stored)
				if err != nil || contents.SnapshotProblem != nil || len(contents.Base) == 0 {
					t.Fatalf("%s review %s contents = %+v, %v", stored.State, id, contents, err)
				}
			}
		})

	t.Run("Should order two homes' approvals by the shared install log [IT-015]", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		scanRoot := filepath.Join(t.TempDir(), "skills")
		operator := workspaceaccess.ActorRef{Operator: true}
		instance := agentinstance.Instance{ID: "home-instance", ProfileID: store.DefaultProfileID, AgentName: "coder"}
		type home struct {
			db      *GlobalDB
			service agentinstance.SkillProposalService
		}
		homes := make([]home, 2)
		for i, id := range []string{"home-a", "home-b"} {
			db := openTestGlobalDB(t)
			_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('home-instance',?,'coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`,
				store.DefaultProfileID)
			if err != nil {
				t.Fatal(err)
			}
			homes[i] = home{db: db, service: agentinstance.SkillProposalService{
				Store:     db.SkillReviews(),
				Evidence:  instanceScopedEvidence{},
				DraftRoot: filepath.Join(t.TempDir(), "drafts"),
				ScanRoots: []string{scanRoot},
				HomeID:    id,
			}}
		}
		input := testSkillProposalInput("review-changes", "Review changes", "Read the diff twice.")
		ids := make([]string, 2)
		for i := range homes {
			if i == 1 {
				input.Mode, input.Body = agentinstance.SkillProposalEdit, "Read the diff three times."
			}
			proposed, err := homes[i].service.Propose(ctx, operator, instance, scanRoot, input)
			if err != nil {
				t.Fatal(err)
			}
			ids[i] = proposed.Review.ID
			if _, err := homes[i].service.Approve(ctx, operator, instance, ids[i], proposed.Review.Digest, "operator:p",
				scanRoot); err != nil {
				t.Fatal(err)
			}
		}
		data, err := os.ReadFile(filepath.Join(scanRoot, ".skill-installs", "review-changes.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		var writers []string
		for line := range bytes.Lines(data) {
			var entry struct {
				HomeID  string `json:"home_id"`
				Current struct {
					ReviewID string `json:"review_id"`
				} `json:"current"`
			}
			if err := json.Unmarshal(bytes.TrimSpace(line), &entry); err != nil {
				t.Fatal(err)
			}
			writers = append(writers, entry.HomeID+"/"+entry.Current.ReviewID)
		}
		if want := []string{"home-a/" + ids[0], "home-b/" + ids[1]}; !slices.Equal(writers, want) {
			t.Fatalf("install log writers = %v, want %v", writers, want)
		}
		for i := range homes {
			own, err := homes[i].db.SkillReviews().GetReview(ctx, ids[i])
			if err != nil || own.State != "approved" || own.InstalledDigest == "" {
				t.Fatalf("home %d own review = %+v, %v", i, own, err)
			}
			if err := homes[i].service.ReconcileTargetRoot(ctx, scanRoot); err != nil {
				t.Fatal(err)
			}
			if _, err := homes[i].db.SkillReviews().GetReview(ctx, ids[1-i]); !errors.Is(err,
				agentinstance.ErrSkillReviewNotFound) {
				t.Fatalf("home %d projected the other home's review: %v", i, err)
			}
		}
	})

	t.Run("Should atomically create reviews and reports and reject stale decisions", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		var repo agentinstance.SkillReviewStore = db.SkillReviews()
		ctx := t.Context()
		input := agentinstance.SkillReview{
			ID:         "review",
			InstanceID: "review-instance",
			ProfileID:  store.DefaultProfileID,
			SkillName:  "skill",
			Digest:     "digest",
			DraftPath:  "/drafts/skill",
		}
		report := agentinstance.ReportInput{
			SourceKey: "turn:skill-review",
			Kind:      "proposal",
			Payload: []byte(
				`{"skill_review_id":"review","proposals":[{"title":"Review skill","body":"Inspect proposed contents"}]}`,
			),
		}
		if _, _, err := repo.CreateReview(ctx, input, report); err == nil {
			t.Fatal("missing report instance must fail")
		}
		if _, err := repo.GetReview(ctx, input.ID); !errors.Is(err, agentinstance.ErrSkillReviewNotFound) {
			t.Fatalf("rollback: %v", err)
		}
		_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES ('review-instance',?,'coder','active','human','operator','2026-11-03T00:00:00Z','2026-11-03T00:00:00Z')`, store.DefaultProfileID)
		if err != nil {
			t.Fatal(err)
		}
		created, duplicate, err := repo.CreateReview(ctx, input, report)
		if err != nil || duplicate || created.State != "pending" {
			t.Fatalf("create: %+v %v %v", created, duplicate, err)
		}
		input.ID = "retry"
		retried, duplicate, err := repo.CreateReview(ctx, input, report)
		if err != nil || !duplicate || retried.ID != created.ID {
			t.Fatalf("retry: %+v %v %v", retried, duplicate, err)
		}
		if err := repo.DecideReject(
			ctx,
			created.ID,
			"old-digest",
			"operator",
		); !errors.Is(
			err,
			agentinstance.ErrSkillReviewStale,
		) {
			t.Fatalf("stale: %v", err)
		}
		if err := repo.DecideReject(ctx, created.ID, created.Digest, "operator"); err != nil {
			t.Fatal(err)
		}
		rows, err := repo.ListReviews(
			ctx,
			agentinstance.SkillReviewQuery{ProfileID: store.DefaultProfileID, State: "rejected", Limit: 10},
		)
		if err != nil || len(rows) != 1 || rows[0].DecidedAt == nil {
			t.Fatalf("list: %+v %v", rows, err)
		}
		var count int
		if err := db.DB().
			QueryRowContext(ctx, "SELECT count(*) FROM agent_instance_reports WHERE instance_id = ?", input.InstanceID).
			Scan(&count); err != nil ||
			count != 1 {
			t.Fatalf("reports: %d %v", count, err)
		}
	})
	t.Run("Should cap pending reviews and retain rejected content [UT-041 UT-044]", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		q := sqlcgen.New(db.DB())
		ctx := t.Context()
		input := sqlcgen.InsertAgentSkillReviewParams{
			InstanceID: "review-instance", ProfileID: store.DefaultProfileID,
			SkillName: "review-skill", DraftPath: "/drafts/skill", CreatedAt: "2026-11-03T00:00:00Z",
			Kind: "new", Lesson: "{}", EvidenceSessionIds: "[]",
		}
		for i := range 6 {
			input.ID = fmt.Sprintf("review-%d", i)
			input.Digest = fmt.Sprintf("digest-%d", i)
			count, err := q.InsertAgentSkillReview(ctx, input)
			want := int64(1)
			if i == 5 {
				want = 0
			}
			if err != nil || count != want {
				t.Fatalf("insert %d: count=%d err=%v", i, count, err)
			}
		}
		count, err := q.RejectAgentSkillReview(ctx, sqlcgen.RejectAgentSkillReviewParams{
			ID: "review-0", Digest: "digest-0", DecidedBy: "operator",
		})
		if err != nil || count != 1 {
			t.Fatalf("reject: count=%d err=%v", count, err)
		}
		match, err := q.GetAgentSkillReviewByIdentity(ctx, sqlcgen.GetAgentSkillReviewByIdentityParams{
			InstanceID: input.InstanceID, SkillName: input.SkillName, Digest: "digest-0",
		})
		if err != nil || match.ID != "review-0" || match.State != "rejected" {
			t.Fatalf("rejected identity: %+v err=%v", match, err)
		}
		input.ID, input.Digest = "changed", "changed-digest"
		count, err = q.InsertAgentSkillReview(ctx, input)
		if err != nil || count != 1 {
			t.Fatalf("changed content: count=%d err=%v", count, err)
		}
		row, err := q.GetAgentSkillReview(ctx, "review-0")
		if err != nil || row.State != "rejected" {
			t.Fatalf("retained rejection: state=%s err=%v", row.State, err)
		}
	})
}

func TestInstanceReports(t *testing.T) {
	t.Run("Should replay a direct notice only for its owner [IT-009]", testDirectNoticeReplay)
	t.Run("Should keep local notices and remove ineligible pushes [IT-009]", testNoticePushProfiles)
	t.Run("Should serialize the final notice across reports and direct notices [IT-009]", testNoticeRace)
	t.Run("Should derive a wait from unanswered impressions and clear it after an action [IT-009]", testIgnoredWait)
	t.Run("Should remember all daily keys across midnight, rotation and restart [IT-007]", testBriefingDay)
	t.Run("Should isolate command rules and page decisions with identical timestamps", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		db, main := catalogMainFixture(t)
		repo := db.Instances()
		now := main.CreatedAt.Add(time.Hour)
		repo.now = func() time.Time { return now }
		d := agentinstance.ActionDecision{
			InstanceID:  main.ID,
			SessionID:   main.MainSessionID,
			ToolID:      "compozy__terminal_exec",
			Subject:     "command:git push",
			InputDigest: "private-hash",
			Verdict:     "ask",
			DecidedBy:   "reviewer",
			Risk:        "medium",
			Reason:      "Confirm the destination",
			Summary:     "git push",
		}
		for range 3 {
			if _, err := repo.RecordActionDecision(ctx, d); err != nil {
				t.Fatal(err)
			}
		}
		query := agentinstance.DecisionQuery{InstanceID: main.ID, Limit: 2}
		page, next, err := repo.ActionDecisions(ctx, query)
		if err != nil || len(page) != 2 || next == "" || page[0].Subject != d.Subject || page[0].InputDigest != "" {
			t.Fatalf("page %+v %q %v", page, next, err)
		}
		query.Cursor = next
		tail, cursor, err := repo.ActionDecisions(ctx, query)
		if err != nil || len(tail) != 1 || cursor != "" || tail[0].ID >= page[1].ID {
			t.Fatalf("tail %+v %q %v", tail, cursor, err)
		}
		scoped := query
		scoped.WithoutQuestion = true
		if _, _, err := repo.ActionDecisions(ctx, scoped); !errors.Is(err, agentinstance.ErrDecisionQuery) {
			t.Fatalf("cursor crossed the decision filter: %v", err)
		}
		scoped.Cursor = ""
		d.Verdict = "run"
		for _, actor := range []string{"reviewer", "policy", "person", "person", "person"} {
			now = now.Add(time.Second)
			d.DecidedBy = actor
			if _, err := repo.RecordActionDecision(ctx, d); err != nil {
				t.Fatal(err)
			}
		}
		automatic, after, err := repo.ActionDecisions(ctx, scoped)
		if err != nil || len(automatic) != 2 || after != "" || automatic[0].DecidedBy != "policy" ||
			automatic[1].DecidedBy != "reviewer" {
			t.Fatalf("automatic decisions before pagination: %+v, %q, %v", automatic, after, err)
		}
		query.InstanceID = "unrelated"
		if _, _, err := repo.ActionDecisions(ctx, query); !errors.Is(err, agentinstance.ErrDecisionQuery) {
			t.Fatalf("different scope: %v", err)
		}
		for _, enabled := range []bool{true, true, false} {
			if err := repo.SetAlwaysAsk(ctx, main.ID, d.Subject, enabled); err != nil {
				t.Fatal(err)
			}
			if got, err := repo.AlwaysAsk(ctx, main.ID, d.Subject); err != nil || got != enabled {
				t.Fatalf("rule = %t, %v", got, err)
			}
			if got, err := repo.AlwaysAsk(ctx, main.ID, "command:git status"); err != nil || got {
				t.Fatalf("status = %t, %v", got, err)
			}
		}
		if _, err := db.InstanceReports().SweepTerminalReports(ctx, now.Add(31*24*time.Hour), 0, 10); err != nil {
			t.Fatal(err)
		}
		query.InstanceID = main.ID
		query.Cursor = ""
		if rows, _, err := repo.ActionDecisions(ctx, query); err != nil || len(rows) != 0 {
			t.Fatalf("retained decisions %v %v", rows, err)
		}
	})
	for _, retention := range []time.Duration{time.Hour, 72 * time.Hour} {
		t.Run(
			fmt.Sprintf("Should retain active reports and honor terminal cutoff for %s", retention),
			func(t *testing.T) {
				t.Parallel()
				db, workspace, main, now := subagentFixture(t)
				instance, err := db.Instances().
					Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace, PermissionCeiling: "{}", CreatedByKind: "human"}, main, 10)
				if err != nil {
					t.Fatal(err)
				}
				cutoff := now.Add(-max(retention, 48*time.Hour))
				for _, row := range []struct {
					id, state string
					at        time.Time
				}{
					{"pending", "pending", cutoff.Add(-time.Hour)}, {"reserved", "reserved", cutoff.Add(-time.Hour)},
					{"delivered", "delivered", cutoff.Add(-time.Second)}, {"indeterminate", "indeterminate", cutoff.Add(-time.Second)},
					{"boundary", "delivered", cutoff}, {"recent", "delivered", now},
				} {
					_, err := db.DB().
						ExecContext(t.Context(), `INSERT INTO agent_instance_reports(id,instance_id,source_key,kind,payload,state,created_at,delivered_at) VALUES (?,?,?,'failure','{}',?,?,?)`, row.id, instance.ID, "occ:"+row.id, row.state, store.FormatTimestamp(cutoff.Add(-24*time.Hour)), store.FormatTimestamp(row.at))
					if err != nil {
						t.Fatal(err)
					}
				}
				for range 2 {
					count, err := db.InstanceReports().SweepTerminalReports(t.Context(), now, retention, 1)
					if err != nil || count != 1 {
						t.Fatalf("sweep = %d, %v", count, err)
					}
				}
				count, err := db.InstanceReports().SweepTerminalReports(t.Context(), now, retention, 100)
				if err != nil || count != 0 {
					t.Fatalf("repeat sweep = %d, %v", count, err)
				}
				rows, err := db.InstanceReports().
					ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 100})
				if err != nil || len(rows) != 4 {
					t.Fatalf("retained = %#v, %v", rows, err)
				}
				for _, row := range rows {
					if row.ID == "delivered" || row.ID == "indeterminate" {
						t.Fatalf("expired report retained: %s", row.ID)
					}
				}
			},
		)
	}

	t.Run("Should read the newest bounded reports without changing chronological pages", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		start := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
		for _, id := range []string{"recent", "foreign"} {
			_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
                (id,profile_id,agent_name,state,created_by_kind,created_by_id,created_at,updated_at)
                VALUES (?,?,?,'active','human','operator',?,?)`, id, store.DefaultProfileID, id,
				store.FormatTimestamp(start), store.FormatTimestamp(start))
			if err != nil {
				t.Fatal(err)
			}
			for i := 29; i >= 0; i-- {
				at := start.Add(time.Duration(i/2) * time.Minute)
				if id == "foreign" {
					at = at.Add(24 * time.Hour)
				}
				state := "pending"
				if i%2 == 0 {
					state = "delivered"
				}
				reportID := fmt.Sprintf("%s-%02d", id, i)
				_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instance_reports
                    (id,instance_id,source_key,kind,payload,state,created_at)
                    VALUES (?,?,?,'failure','{"reason":"failed","detail":"Details"}',?,?)`,
					reportID, id, "occ:"+reportID, state, store.FormatTimestamp(at))
				if err != nil {
					t.Fatal(err)
				}
			}
		}
		repo := db.InstanceReports()
		recent, err := repo.RecentReports(ctx, "recent", 20)
		if err != nil || len(recent) != 20 {
			t.Fatalf("recent=%+v error=%v", recent, err)
		}
		for i, report := range recent {
			if report.ID != fmt.Sprintf("recent-%02d", 29-i) || report.InstanceID != "recent" {
				t.Fatalf("recent row %d=%+v", i, report)
			}
		}
		page, err := repo.ListReports(ctx, agentinstance.ReportQuery{InstanceID: "recent", Limit: 20})
		if err != nil || len(page) != 20 {
			t.Fatalf("page=%+v error=%v", page, err)
		}
		for i, report := range page {
			if report.ID != fmt.Sprintf("recent-%02d", i) {
				t.Fatalf("chronological row %d=%+v", i, report)
			}
		}
		for _, limit := range []int{0, 101} {
			if _, err := repo.RecentReports(ctx, "recent", limit); err == nil {
				t.Fatalf("accepted limit=%d", limit)
			}
		}
		if _, err := repo.RecentReports(ctx, "", 20); err == nil {
			t.Fatal("accepted empty instance")
		}
	})

	t.Run("Should persist deduplicated reports and fence publication across main session changes", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		db, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "reports", "sess-reports")
		_, successor := registerHeartbeatWorkspaceAndSession(t, db, "reports-successor", "sess-reports-successor")
		now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
		db.now = func() time.Time { return now }
		_, err = db.DB().
			ExecContext(ctx, `INSERT INTO agent_instances (id,profile_id,agent_name,workspace_id,state,main_session_id,created_by_kind,created_by_id,created_at,updated_at) VALUES (?,?,?,?,'active',?,'human','',?,?)`, "ainst-reports", store.DefaultProfileID, "coder", workspace, main, store.FormatTimestamp(now), store.FormatTimestamp(now))
		if err != nil {
			t.Fatal(err)
		}
		repo := db.InstanceReports()
		input := agentinstance.ReportInput{
			SourceKey: "occ:reports-1",
			Kind:      "failure",
			Payload:   []byte(`{"reason":"failed","detail":"provider exited"}`),
		}
		first, err := repo.AppendReport(ctx, "ainst-reports", input)
		if err != nil {
			t.Fatal(err)
		}
		retry, err := repo.AppendReport(ctx, "ainst-reports", input)
		if err != nil {
			t.Fatal(err)
		}
		if retry.ID != first.ID {
			t.Fatalf("retry ID %s != %s", retry.ID, first.ID)
		}
		input.SourceKey = "occ:reports-2"
		if _, err := repo.AppendReport(ctx, "ainst-reports", input); err != nil {
			t.Fatal(err)
		}
		page, err := repo.ListReports(ctx, agentinstance.ReportQuery{InstanceID: "ainst-reports", Limit: 1})
		if err != nil || len(page) != 1 {
			t.Fatalf("page: %v %v", page, err)
		}
		next, err := repo.ListReports(
			ctx,
			agentinstance.ReportQuery{
				InstanceID:     "ainst-reports",
				Limit:          1,
				AfterCreatedAt: page[0].CreatedAt,
				AfterID:        page[0].ID,
			},
		)
		if err != nil || len(next) != 1 || next[0].ID == page[0].ID {
			t.Fatalf("next: %v %v", next, err)
		}
		if err := repo.MarkReportPublished(ctx, first.ID, main, 1); err != nil {
			t.Fatal(err)
		}
		pending, err := repo.UnpublishedReports(ctx, "", 10)
		if err != nil || len(pending) != 1 {
			t.Fatalf("pending: %v %v", pending, err)
		}
		if _, err := db.DB().
			ExecContext(ctx, `UPDATE agent_instances SET main_session_id=? WHERE id=?`, successor, "ainst-reports"); err != nil {
			t.Fatal(err)
		}
		if err := repo.MarkReportPublished(ctx, first.ID, main, 99); err != nil {
			t.Fatal(err)
		}
		pending, err = repo.UnpublishedReports(ctx, "", 10)
		if err != nil || len(pending) != 2 {
			t.Fatalf("rotated: %v %v", pending, err)
		}
		for _, r := range pending {
			if r.MainSessionID != successor {
				t.Fatalf("publication target: %s", r.MainSessionID)
			}
			if r.Report.ID == first.ID && r.Report.EventSeq != 1 {
				t.Fatal("stale publication overwrote event sequence")
			}
		}
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		reopened, err := OpenGlobalDB(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := reopened.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		reports, err := reopened.InstanceReports().
			ListReports(ctx, agentinstance.ReportQuery{InstanceID: "ainst-reports", Limit: 10})
		if err != nil || len(reports) != 2 {
			t.Fatalf("reopened: %v %v", reports, err)
		}
	})
}

const pendingInteractionCrashDBEnv = "COMPOZY_B4_CRASH_DB"

func TestPendingInteractionReportsAtomicity(t *testing.T) {
	if path := os.Getenv(pendingInteractionCrashDBEnv); path != "" {
		db, err := OpenGlobalDB(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		if os.Getenv("COMPOZY_B4_CRASH_PHASE") == "after" {
			var transition store.PendingInteractionTransition
			if err := json.Unmarshal([]byte(os.Getenv("COMPOZY_B4_CRASH_TRANSITION")), &transition); err != nil {
				t.Fatal(err)
			}
			if _, err := db.TransitionPendingInteraction(t.Context(), transition); err != nil {
				t.Fatal(err)
			}
		}
		// Simulate process loss: no database Close, checkpoint, or deferred cleanup.
		os.Exit(23)
	}
	t.Parallel()
	for _, tc := range []struct{ name, status, kind, key, expiredBy, cause string }{
		{"Should atomically report expiry once", store.PendingInteractionStatusTimedOut, "approval_expired", "interaction:pending-report", "timeout", ""},
		{"Should preserve provider expiry across crashes", store.PendingInteractionStatusTimedOut, "approval_expired", "interaction:pending-report", "provider", ""},
		{"Should atomically report interruption once", store.PendingInteractionStatusCanceled, "interrupted", "turn:turn-report", "", "daemon_restart"},
		{"Should report provider interruption on resume", store.PendingInteractionStatusOrphaned, "interrupted", "turn:turn-report", "", "provider_interrupted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), GlobalDatabaseName)
			db, err := OpenGlobalDB(t.Context(), path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := db.Close(context.Background()); err != nil {
					t.Error(err)
				}
			})
			workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "pending-report", "main-report")
			instance, err := db.Instances().
				Adopt(t.Context(), agentinstance.Instance{ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace, PermissionCeiling: "{}", CreatedByKind: "human"}, main, 10)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
			registerSubagentSession(t, db, workspace, "child-report", main, store.SubagentSpawnRole, now)
			toolID := ""
			if tc.expiredBy == "timeout" {
				toolID = "compozy__terminal_exec"
			}
			_, err = db.CreatePendingInteraction(
				t.Context(),
				store.PendingInteractionCreate{
					InteractionID: "pending-report",
					SessionID:     "child-report",
					Title:         "Read workspace files",
					Payload: store.PendingInteractionPayload{
						ToolID:   toolID,
						Action:   "session/request_permission",
						Resource: "make build",
						ToolKind: "execute",
					},
					Kind:              store.PendingInteractionKindPermission,
					ProviderRequestID: "request-report",
					TurnID:            "turn-report",
					CreatedAt:         now,
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			notice, err := db.Instances().Notice(t.Context(), instance.ID, "interaction:pending-report")
			if err != nil || notice.Counted || notice.Decision != agentinstance.NoticeSent {
				t.Fatal(notice, err)
			}
			_, err = db.DB().
				ExecContext(t.Context(), `CREATE TRIGGER reject_report BEFORE INSERT ON agent_instance_reports BEGIN SELECT RAISE(ABORT, 'injected report failure'); END`)
			if err != nil {
				t.Fatal(err)
			}
			transition := store.PendingInteractionTransition{
				InteractionID: "pending-report",
				Status:        tc.status,
				At:            now.Add(time.Hour),
				Resolution:    "reject_once",
				ResolvedBy:    "timeout",
			}
			if tc.expiredBy == "provider" {
				transition.Resolution, transition.ResolvedBy = "expired-by-provider", "provider"
			}
			if tc.status == store.PendingInteractionStatusOrphaned {
				transition.Resolution, transition.ResolvedBy = "", ""
			}
			if tc.status == store.PendingInteractionStatusCanceled {
				transition.Resolution, transition.ResolvedBy = "failed-by-restart", "system"
			}
			if _, err := db.TransitionPendingInteraction(t.Context(), transition); err == nil {
				t.Fatal("expected report insert failure")
			}
			rows, err := db.ListPendingInteractions(
				t.Context(),
				"child-report",
				[]string{store.PendingInteractionStatusPending},
			)
			if err != nil || len(rows) != 1 {
				t.Fatalf("rollback rows = %#v, %v", rows, err)
			}
			if _, err := db.DB().ExecContext(t.Context(), `DROP TRIGGER reject_report`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().
				ExecContext(t.Context(), `CREATE TRIGGER reject_transition BEFORE UPDATE ON session_pending_interactions BEGIN SELECT RAISE(ABORT, 'injected transition failure'); END`); err != nil {
				t.Fatal(err)
			}
			if _, err := db.TransitionPendingInteraction(t.Context(), transition); err == nil {
				t.Fatal("expected transition failure")
			}
			rolledBack, err := db.InstanceReports().
				ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 10})
			if err != nil || len(rolledBack) != 0 {
				t.Fatalf("report escaped rollback: %#v, %v", rolledBack, err)
			}
			if _, err := db.DB().ExecContext(t.Context(), `DROP TRIGGER reject_transition`); err != nil {
				t.Fatal(err)
			}

			for _, phase := range []string{"before", "after", "after"} {
				if err := db.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(transition)
				if err != nil {
					t.Fatal(err)
				}
				child := exec.CommandContext(
					t.Context(),
					os.Args[0],
					"-test.run=^TestPendingInteractionReportsAtomicity$",
				)
				child.Env = append(
					os.Environ(),
					pendingInteractionCrashDBEnv+"="+path,
					"COMPOZY_B4_CRASH_PHASE="+phase,
					"COMPOZY_B4_CRASH_TRANSITION="+string(encoded),
				)
				output, childErr := child.CombinedOutput()
				exitErr, ok := errors.AsType[*exec.ExitError](childErr)
				if !ok || exitErr.ExitCode() != 23 {
					t.Fatalf("crash child: %v: %s", childErr, output)
				}
				db, err = OpenGlobalDB(t.Context(), path)
				if err != nil {
					t.Fatal(err)
				}
				if phase == "before" {
					pending, err := db.ListPendingInteractions(
						t.Context(),
						"child-report",
						[]string{store.PendingInteractionStatusPending},
					)
					if err != nil || len(pending) != 1 {
						t.Fatalf("pre-commit crash pending = %#v, %v", pending, err)
					}
					continue
				}
				if _, err := db.TransitionPendingInteraction(t.Context(), transition); err != nil {
					t.Fatal(err)
				}
			}
			if tc.status != store.PendingInteractionStatusOrphaned {
				late, err := db.TransitionPendingInteraction(t.Context(), store.PendingInteractionTransition{
					InteractionID: "pending-report", Status: store.PendingInteractionStatusResolved,
					At: now.Add(2 * time.Hour), Resolution: "allow_once", ResolvedBy: "human",
				})
				if err != nil || late.Outcome != store.PendingInteractionOutcomeAlreadyResolved {
					t.Fatalf("late answer = %#v, %v", late, err)
				}
			}

			reports, err := db.InstanceReports().
				ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 10})
			if err != nil || len(reports) != 1 || reports[0].Kind != tc.kind || reports[0].SourceKey != tc.key {
				t.Fatalf("reports = %#v, %v", reports, err)
			}
			if tc.expiredBy != "" {
				var payload struct {
					Action    string `json:"action"`
					Resource  string `json:"resource"`
					ExpiredBy string `json:"expired_by"`
					Tool      string `json:"tool"`
				}
				if err := json.Unmarshal(reports[0].Payload, &payload); err != nil {
					t.Fatal(err)
				}
				wantTool := "Read workspace files"
				if toolID != "" {
					wantTool = toolID
				}
				if payload.Tool != wantTool {
					t.Fatalf("tool = %q", payload.Tool)
				}
				// The tool kind names the action; the ACP operation never reaches the report.
				if payload.Action != "execute" || payload.Resource != "make build" {
					t.Fatalf("expiry details: %+v", payload)
				}
				if payload.ExpiredBy != tc.expiredBy {
					t.Fatalf("expired_by = %q, want %q", payload.ExpiredBy, tc.expiredBy)
				}
			}
			if tc.cause != "" {
				var payload struct {
					Cause string `json:"cause"`
				}
				if err := json.Unmarshal(reports[0].Payload, &payload); err != nil {
					t.Fatal(err)
				}
				if payload.Cause != tc.cause {
					t.Fatalf("cause = %q, want %q", payload.Cause, tc.cause)
				}
			}
			rows, err = db.ListPendingInteractions(t.Context(), "child-report", []string{tc.status})
			if err != nil || len(rows) != 1 {
				t.Fatalf("transition rows = %#v, %v", rows, err)
			}
		})
	}
}

func TestInstanceReportPromptReservation(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		human     bool
		operation string
		want      int
		exit      string
	}{
		{"Should reserve at most twenty published reports for a human prompt", true, store.SessionPromptOperationPrompt, 20, ""},
		{"Should not reserve reports for agent prompts", false, store.SessionPromptOperationPrompt, 0, ""},
		{"Should not reserve reports for steering", true, store.SessionPromptOperationSteer, 0, ""},
		{"Should release direct reservations when the prompt becomes a live steer", true, store.SessionPromptOperationPrompt, 20, "live-steer"},

		{"Should release reports when canceled", true, store.SessionPromptOperationPrompt, 20, "cancel"},
		{"Should release reports when cleared", true, store.SessionPromptOperationPrompt, 20, "clear"},
		{"Should release reports when replaced", true, store.SessionPromptOperationPrompt, 20, "replace"},
		{"Should release reports when promoted to steer", true, store.SessionPromptOperationPrompt, 20, "steer"},
		{"Should release reports when a task invalidates queued input", true, store.SessionPromptOperationPrompt, 20, "task-cancel"},
		{"Should release reports when stopped", true, store.SessionPromptOperationPrompt, 20, "stop"},
		{"Should deliver reports once at provider dispatch", true, store.SessionPromptOperationPrompt, 20, "dispatch"},
		{"Should fence uncertain report delivery", true, store.SessionPromptOperationPrompt, 20, "indeterminate"},
		{"Should release reports after start failure", true, store.SessionPromptOperationPrompt, 20, "start-failure"},
		{"Should release reservations on restart", true, store.SessionPromptOperationPrompt, 20, "restart"},
		{"Should fence dispatch interrupted by restart", true, store.SessionPromptOperationPrompt, 20, "restart-dispatched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := openTestGlobalDB(t)
			ctx := t.Context()
			workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "reserve", "sess-reserve")
			now := time.Now().UTC()
			instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
				ProfileID: store.DefaultProfileID, WorkspaceID: workspace, AgentName: "coder",
				PermissionCeiling: "{}", CreatedByKind: "human",
			}, 10)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().
				ExecContext(ctx, "UPDATE agent_instances SET state='active', main_session_id=? WHERE id=?", main, instance.ID); err != nil {
				t.Fatal(err)
			}
			for i := range 23 {
				report, err := db.InstanceReports().AppendReport(ctx, instance.ID, agentinstance.ReportInput{
					SourceKey: fmt.Sprintf(
						"occ:reserve-%d",
						i,
					),
					Kind:    "failure",
					Payload: []byte(`{"reason":"failed","detail":"test"}`),
				})
				if err != nil {
					t.Fatal(err)
				}
				if i < 22 {
					if err := db.InstanceReports().MarkReportPublished(ctx, report.ID, main, int64(i+1)); err != nil {
						t.Fatal(err)
					}
				}
			}
			req := promptAdmissionRequest(workspace, main, "reports", now)
			req.HumanIngress, req.Operation = tc.human, tc.operation
			if tc.operation == store.SessionPromptOperationSteer || tc.exit == "live-steer" {
				req.Mode = store.SessionInputQueueModeSteer
			}
			req.DirectDispatch = tc.exit == "live-steer"
			first, created, err := db.ClaimSessionPromptAdmission(ctx, req)
			if err != nil || !created {
				t.Fatalf("admission: %#v %v %v", first, created, err)
			}
			reports, err := db.InstanceReports().
				ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, State: "reserved", Limit: 100})
			if err != nil || len(reports) != tc.want {
				t.Fatalf("reserved: %d, want %d: %v", len(reports), tc.want, err)
			}
			for _, report := range reports {
				if report.PromptAdmissionID != first.ID || report.EventSeq == 0 {
					t.Fatalf("invalid reservation: %#v", report)
				}
			}
			replayed, createdAgain, replayErr := db.ClaimSessionPromptAdmission(ctx, req)
			if replayErr != nil || createdAgain || replayed.ID != first.ID {
				t.Fatalf("replay: %#v %v %v", replayed, createdAgain, replayErr)
			}
			again, err := db.InstanceReports().
				ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, State: "reserved", Limit: 100})
			if err != nil || len(again) != tc.want {
				t.Fatalf("replayed reservation: %d, want %d: %v", len(again), tc.want, err)
			}

			if tc.exit == "live-steer" {
				_, _, _, err := db.StageAdmittedSessionSteer(
					ctx,
					req,
					store.SessionInputQueueInsert{
						ID:           "live-reports",
						Delivery:     store.SessionInputDeliveryInterruptThenPrompt,
						SessionID:    main,
						Text:         req.AuthoredText,
						Mode:         store.SessionInputQueueModeSteer,
						TargetTurnID: "turn-live",
						QueueCap:     10,
						Now:          now,
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				pending, err := db.InstanceReports().
					ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, State: "pending", Limit: 100})
				if err != nil || len(pending) != 23 {
					t.Fatalf("steer pending=%d err=%v", len(pending), err)
				}
				return
			}
			if tc.exit == "dispatch" || tc.exit == "indeterminate" || tc.exit == "start-failure" {
				if err := db.CommitSessionPromptDispatch(ctx, workspace, main, req.IdempotencyKey, now); err != nil {
					t.Fatal(err)
				}
				wantState, wantCount := "delivered", 20
				if tc.exit != "start-failure" {
					delivered, err := db.DispatchSessionReports(ctx, workspace, main, []string{req.MessageID}, now)
					if err != nil || len(delivered) != 20 {
						t.Fatalf("dispatch: %d %v", len(delivered), err)
					}
					duplicate, err := db.DispatchSessionReports(ctx, workspace, main, []string{req.MessageID}, now)
					if err != nil || len(duplicate) != 0 {
						t.Fatalf("duplicate dispatch: %d %v", len(duplicate), err)
					}
				}
				if tc.exit != "dispatch" {
					if err := db.MarkSessionPromptAdmissionIndeterminate(
						ctx,
						workspace,
						main,
						req.IdempotencyKey,
						"driver failed",
						now,
					); err != nil {
						t.Fatal(err)
					}
					wantState = "indeterminate"
					if tc.exit == "start-failure" {
						wantState, wantCount = "pending", 23
					}
				}
				rows, err := db.InstanceReports().
					ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, State: wantState, Limit: 100})
				if err != nil || len(rows) != wantCount {
					t.Fatalf("state %s: %d, want %d: %v", wantState, len(rows), wantCount, err)
				}
				return
			}
			if tc.exit == "restart" || tc.exit == "restart-dispatched" {
				state, count := "pending", 23
				if tc.exit == "restart-dispatched" {
					if err := db.CommitSessionPromptDispatch(
						ctx,
						workspace,
						main,
						req.IdempotencyKey,
						now,
					); err != nil {
						t.Fatal(err)
					}
					if _, err := db.DispatchSessionReports(
						ctx,
						workspace,
						main,
						[]string{req.MessageID},
						now,
					); err != nil {
						t.Fatal(err)
					}
					state, count = "indeterminate", 20
				}
				if _, err := db.FailStaleDispatchingSessionInputs(ctx, now); err != nil {
					t.Fatal(err)
				}
				rows, err := db.InstanceReports().
					ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, State: state, Limit: 100})
				if err != nil || len(rows) != count {
					t.Fatalf("restart: %d %v", len(rows), err)
				}
				return
			}
			if tc.exit != "" {
				_, entry, _, _, err := db.EnqueueAdmittedSessionInput(ctx, req, store.SessionInputQueueInsert{
					ID:        "queued-reports",
					SessionID: main,
					Text:      req.AuthoredText,
					Mode:      store.SessionInputQueueModeQueue,
					QueueCap:  10,
					Now:       now,
				})
				if err != nil {
					t.Fatal(err)
				}
				replacement := store.SessionInputQueueInsert{
					ID:           "replacement",
					Text:         req.AuthoredText,
					TargetTurnID: "turn-live",
					QueueCap:     10,
					Now:          now,
				}
				switch tc.exit {
				case "cancel":
					_, err = db.CancelSessionInput(ctx, main, entry.ID, now)
				case "clear":
					_, err = db.ClearSessionInputs(
						ctx,
						store.SessionInputClearRequest{
							SessionID: main,
							ActorKind: "human",
							ActorID:   "operator",
							Now:       now,
						},
					)
				case "replace":
					_, _, err = db.ReplaceSessionInput(ctx, main, entry.ID, replacement)
				case "steer":
					_, _, err = db.PromoteSessionInputToSteer(ctx, main, entry.ID, replacement)
				case "task-cancel":
					var gen int64
					gen, err = db.AdvanceSessionInputGeneration(ctx, main, now)
					if err == nil {
						_, err = db.CancelPendingSessionInputs(ctx, main, gen, now)
					}
				case "stop":
					_, err = db.CancelPendingSessionInputs(ctx, main, entry.SessionGeneration+1, now)
				}
				if err != nil {
					t.Fatal(err)
				}
				pending, err := db.InstanceReports().
					ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, State: "pending", Limit: 100})
				if err != nil || len(pending) != 23 {
					t.Fatalf("released reports: %d, want 23: %v", len(pending), err)
				}
				for _, report := range pending {
					if report.PromptAdmissionID != "" {
						t.Fatalf("retained admission: %s", report.PromptAdmissionID)
					}
				}
			}
		})
	}
}

func TestInstanceReportReservationUnderSteerDefault(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		direct bool
		want   int
	}{
		{"Should reserve for a prompt starting a turn on an idle session", true, 1},
		{"Should leave reports for a prompt that steers a running turn", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db := openTestGlobalDB(t)
			ctx := t.Context()
			workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "steer-default", "sess-steer-default")
			instance, _, err := db.Instances().AdmitCreate(ctx, agentinstance.Instance{
				ProfileID: store.DefaultProfileID, WorkspaceID: workspace, AgentName: "coder",
				PermissionCeiling: "{}", CreatedByKind: "human",
			}, 10)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.DB().
				ExecContext(ctx, "UPDATE agent_instances SET state='active', main_session_id=? WHERE id=?", main, instance.ID); err != nil {
				t.Fatal(err)
			}
			report, err := db.InstanceReports().AppendReport(ctx, instance.ID, agentinstance.ReportInput{
				SourceKey: "occ:steer-default", Kind: "failure", Payload: []byte(`{"reason":"failed","detail":"test"}`),
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := db.InstanceReports().MarkReportPublished(ctx, report.ID, main, 1); err != nil {
				t.Fatal(err)
			}
			req := promptAdmissionRequest(workspace, main, "steer-default", time.Now().UTC())
			req.HumanIngress, req.Operation = true, store.SessionPromptOperationPrompt
			req.Mode, req.DirectDispatch = store.SessionInputQueueModeSteer, tc.direct
			if _, created, err := db.ClaimSessionPromptAdmission(ctx, req); err != nil || !created {
				t.Fatalf("admission: %v %v", created, err)
			}
			reserved, err := db.InstanceReports().
				ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, State: "reserved", Limit: 10})
			if err != nil || len(reserved) != tc.want {
				t.Fatalf("reserved: %d, want %d: %v", len(reserved), tc.want, err)
			}
			if tc.direct {
				_, _, created, err := db.StageAdmittedSessionSteer(ctx, req, store.SessionInputQueueInsert{
					ID: "fallback-steer", SessionID: main, Text: req.AuthoredText,
					TargetTurnID: "turn-live", Mode: store.SessionInputQueueModeSteer,
					Delivery: store.SessionInputDeliveryInterruptThenPrompt,
					QueueCap: 10, Now: req.Now,
				})
				if err != nil || !created {
					t.Fatalf("stage fallback steer: created=%v error=%v", created, err)
				}
				pending, err := db.InstanceReports().ListReports(ctx, agentinstance.ReportQuery{
					InstanceID: instance.ID, State: "pending", Limit: 10,
				})
				if err != nil || len(pending) != 1 || pending[0].PromptAdmissionID != "" {
					t.Fatalf("released fallback reports: %#v, %v", pending, err)
				}
			}
		})
	}
}

// instanceScopedEvidence accepts every evidence session as owned by the default profile.
type instanceScopedEvidence struct{}

func (instanceScopedEvidence) SessionScope(context.Context, string) (string, string, error) {
	return store.DefaultProfileID, "", nil
}

func testSkillProposalInput(name, description, body string) agentinstance.SkillProposalInput {
	return agentinstance.SkillProposalInput{
		Name: name, Description: description, Body: body,
		Lesson: agentinstance.SkillLesson{
			Cue: "Reviewing a change", Lesson: "Read the diff first.", Evidence: "sess-evidence showed it.",
		},
		EvidenceSessionIDs: []string{"sess-evidence"},
	}
}

// failingProjectionStore records nothing when a committed install is projected, standing in for a
// ledger failure after the commit point.
type failingProjectionStore struct {
	agentinstance.SkillReviewStore
	err error
}

func (s failingProjectionStore) ProjectApproval(
	context.Context, agentinstance.SkillInstallMarker, string, []byte, time.Time,
) error {
	return s.err
}

func TestCheckInActivityReports(t *testing.T) {
	for _, mode := range []string{"quiet", "canceled", "deduped", "done", "read"} {
		canceled := mode == "canceled"
		t.Run(
			fmt.Sprintf("Should retain audited activity after %s [IT-003]", mode),
			func(t *testing.T) {
				t.Parallel()
				db := openTestGlobalDB(t)
				workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "activity", "sess-activity")
				repo := db.Instances()
				instance, err := repo.Adopt(
					t.Context(),
					agentinstance.Instance{
						ProfileID:         store.DefaultProfileID,
						AgentName:         "coder",
						WorkspaceID:       workspace,
						PermissionCeiling: "{}",
						CreatedByKind:     "human",
					},
					main,
					10,
				)
				if err != nil {
					t.Fatal(err)
				}
				now := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
				refs := []source.Ref{{ID: "activity-source", Script: "poll"}}
				states, err := repo.SourceStates(t.Context(), instance.ID, refs, false, now)
				if err != nil {
					t.Fatal(err)
				}
				batch := source.Result{
					Items: []source.Item{{Key: "one", Title: "First"}, {Key: "two", Title: "Second"}},
					State: []byte(`{"cursor":2}`),
				}
				polled := []heartbeat.PolledSource{
					{Ref: refs[0], RefDigest: states[0].RefDigest, Generation: states[0].Generation, Result: batch},
				}
				admitted, err := repo.Admit(
					t.Context(),
					heartbeat.AdmitRequest{
						Sources:       polled,
						InstanceID:    instance.ID,
						OccurrenceID:  "activity-occ",
						Now:           now,
						NextWakeAt:    now.Add(time.Hour),
						MaxConcurrent: 2,
					},
				)
				if err != nil || !admitted {
					t.Fatalf("admit=%v err=%v", admitted, err)
				}
				policy := toolspkg.CheckInPolicy{
					InstanceID:    instance.ID,
					OccurrenceID:  "activity-occ",
					MaxToolCalls:  5,
					MaxWriteCalls: 5,
				}
				access := toolspkg.AccessWrite
				if mode == "read" {
					access = toolspkg.AccessRead
				}
				decision, err := repo.Begin(
					t.Context(),
					toolspkg.CheckInAttempt{
						ToolID:  "mcp__fixture__write",
						Backend: toolspkg.BackendMCP,
						Access:  access,
					},
					policy,
				)
				if err != nil || !decision.Allowed {
					t.Fatalf("begin=%+v err=%v", decision, err)
				}
				reportInput := (*agentinstance.ReportInput)(nil)
				finishResult := "quiet"
				if mode == "done" || mode == "deduped" {
					if err := repo.FinishToolCall(
						t.Context(),
						"activity-occ",
						decision.Seq,
						"ok",
						"",
						time.Millisecond,
					); err != nil {
						t.Fatal(err)
					}
				}
				if mode == "deduped" {
					reportInput = &agentinstance.ReportInput{
						SourceKey: "occ:previous",
						Kind:      "proposal",
						Payload: []byte(
							`{"proposals":[{"title":"Repeat","body":"Repeat this work","item_keys":["one"]}]}`,
						),
					}
					if _, err := db.InstanceReports().AppendReport(t.Context(), instance.ID, *reportInput); err != nil {
						t.Fatal(err)
					}
					finishResult = "reported"
				}
				if canceled {
					if _, err := db.DB().
						ExecContext(t.Context(), "UPDATE agent_instance_wake_state SET occurrence_cancelled=1 WHERE instance_id=?", instance.ID); err != nil { //nolint:misspell // Persisted SQL column.
						t.Fatal(err)
					}
				}
				result, err := repo.Finish(
					t.Context(),
					&heartbeat.FinishRequest{
						InstanceID:   instance.ID,
						OccurrenceID: "activity-occ",
						Source:       "instance_check",
						Digest:       "completed-digest",
						Result:       finishResult,
						Report:       reportInput,
						Reason:       "quiet",
						Now:          now,
						ExpiresAt:    now.Add(time.Hour),
					},
				)
				if err != nil || !result.Changed {
					t.Fatalf("finish=%+v err=%v", result, err)
				}
				calls, err := repo.CheckInToolCalls(t.Context(), instance.ID, "activity-occ")
				wantCall, wantEffect := "unknown", "maybe"
				if mode == "done" || mode == "deduped" {
					wantCall, wantEffect = "ok", "done"
				}
				if mode == "read" {
					wantEffect = "none"
				}
				if err != nil || len(calls) != 1 || calls[0].Outcome != wantCall || calls[0].Effect != wantEffect {
					t.Fatalf("calls=%+v err=%v", calls, err)
				}
				reports, err := db.InstanceReports().
					ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 10})
				activities := 0
				for _, report := range reports {
					if report.SourceKey == "occ:activity-occ" && report.Kind == "activity" {
						activities++
					}
				}
				wantActivities := 1
				if mode == "read" {
					wantActivities = 0
				}
				if err != nil || activities != wantActivities {
					t.Fatalf("reports=%+v err=%v", reports, err)
				}
				var outcome string
				if err := db.DB().
					QueryRowContext(t.Context(), "SELECT result FROM agent_heartbeat_wake_events WHERE occurrence_id='activity-occ'").
					Scan(&outcome); err != nil {
					t.Fatal(err)
				}
				want := "quiet"
				if canceled {
					want = string(heartbeat.WakeResultCancelled)
				}
				states, err = repo.SourceStates(t.Context(), instance.ID, refs, false, now)
				if err != nil {
					t.Fatal(err)
				}
				wake, err := repo.WakeState(t.Context(), instance.ID)
				if err != nil {
					t.Fatal(err)
				}
				if canceled && (len(states[0].State) != 0 || wake.LastDigest != "") {
					t.Fatalf("canceled source committed: %+v %+v", states, wake)
				}
				if !canceled &&
					(!bytes.Equal(states[0].State, batch.State) || wake.LastDigest != "completed-digest" || wake.QuietStreak != int64(1-wantActivities)) {
					t.Fatalf("completed state=%+v wake=%+v", states, wake)
				}
				repeat, err := repo.Finish(
					t.Context(),
					&heartbeat.FinishRequest{
						InstanceID:   instance.ID,
						OccurrenceID: "activity-occ",
						Source:       "instance_check",
						Result:       "quiet",
						Now:          now,
						ExpiresAt:    now.Add(time.Hour),
					},
				)
				if err != nil || repeat.Changed {
					t.Fatalf("repeat=%+v err=%v", repeat, err)
				}
				if _, err := repo.CheckInOccurrence(
					t.Context(),
					instance.ID,
					"missing",
				); !errors.Is(
					err,
					agentinstance.ErrNotFound,
				) {
					t.Fatalf("missing occurrence: %v", err)
				}
				if outcome != want {
					t.Fatalf("outcome=%s want=%s", outcome, want)
				}
			},
		)
	}
}

func TestInstanceProposalPicks(t *testing.T) {
	t.Run("Should count an operator action before its visibility event once", func(t *testing.T) {
		ctx := t.Context()
		db := openTestGlobalDB(t)
		instance := adoptCheckedInstance(t, db, "early-action")
		repo := db.Instances()
		report, err := db.InstanceReports().AppendReport(ctx, instance.ID, agentinstance.ReportInput{
			Kind: "proposal", SourceKey: "occ:early-action",
			Payload: []byte(`{"proposals":[
				{"title":"First","body":"Inspect","kind":"inspect","item_keys":["one"]},
				{"title":"Second","body":"Inspect","kind":"inspect","item_keys":["two"]},
				{"title":"Third","body":"Inspect","kind":"inspect","item_keys":["three"]},
				{"title":"Hidden","body":"Inspect","kind":"inspect","item_keys":["four"]}
			]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		var refs []agentinstance.ProposalRef
		for index := range 2 {
			refs = append(refs, agentinstance.ProposalRef{ReportID: report.ID, ProposalIndex: index})
			if _, err := repo.SetProposalDisposition(ctx, agentinstance.ProposalDispositionRequest{
				InstanceID: instance.ID, ReportID: report.ID, ProposalIndex: index, Actor: "operator",
				State: agentinstance.ProposalDispositionDismissed,
			}); err != nil {
				t.Fatal(err)
			}
		}
		kinds, err := repo.ProposalKinds(ctx, instance.ID)
		if err != nil || len(kinds) != 1 || kinds[0].Seen != 2 || kinds[0].HeldUntil == nil {
			t.Fatalf("early dismissals: %+v, %v", kinds, err)
		}
		if _, err := repo.PickProposal(ctx, agentinstance.PickRequest{
			InstanceID: instance.ID, ReportID: report.ID, ProposalIndex: 2, Actor: "operator", QueueCap: 10,
		}); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, agentinstance.ProposalRef{ReportID: report.ID, ProposalIndex: 2})
		if err := repo.SeeProposals(ctx, instance.ID, refs); err != nil {
			t.Fatal(err)
		}
		kinds, err = repo.ProposalKinds(ctx, instance.ID)
		if err != nil || len(kinds) != 1 || kinds[0].Seen != 3 || kinds[0].Picked != 1 || kinds[0].HeldUntil != nil {
			t.Fatalf("early pick: %+v, %v", kinds, err)
		}
	})
	// This subtest owns the global telemetry provider and must run serially.
	t.Run("Should export each committed proposal outcome once", func(t *testing.T) {
		db := openTestGlobalDB(t)
		ctx := t.Context()
		workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "metrics", "sess-proposals")
		repo := db.Instances()
		instance, err := repo.Adopt(ctx, agentinstance.Instance{
			ProfileID: store.DefaultProfileID, AgentName: "coder", WorkspaceID: workspace,
			PermissionCeiling: "{}", CreatedByKind: "human",
		}, main, 10)
		if err != nil {
			t.Fatal(err)
		}
		report, err := db.InstanceReports().AppendReport(ctx, instance.ID, agentinstance.ReportInput{
			Kind: "proposal", SourceKey: "occ:metrics",
			Payload: []byte(`{"proposals":[
 {"title":"First","body":"Inspect","kind":"inspect","item_keys":["one"]},
 {"title":"Second","body":"Review","item_keys":["source:inbox:two"]}
 ]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		collector := otlptest.NewCollector(t)
		collector.ExportWithMetrics(t, 1, telemetry.Registries{})
		first := agentinstance.ProposalRef{ReportID: report.ID}
		second := agentinstance.ProposalRef{ReportID: report.ID, ProposalIndex: 1}
		invalid := agentinstance.ProposalRef{ReportID: report.ID, ProposalIndex: 2}
		err = repo.SeeProposals(ctx, instance.ID, []agentinstance.ProposalRef{first, invalid})
		if !errors.Is(err, agentinstance.ErrProposalRange) {
			t.Fatalf("failed batch = %v, want proposal range error", err)
		}
		for range 2 {
			if err := repo.SeeProposals(ctx, instance.ID, []agentinstance.ProposalRef{first, second}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := repo.SetProposalDisposition(ctx, agentinstance.ProposalDispositionRequest{
			InstanceID: instance.ID, ReportID: report.ID, Actor: "operator",
			State: agentinstance.ProposalDispositionSnoozed, SnoozedUntil: new(time.Now().Add(time.Hour)),
		}); err != nil {
			t.Fatal(err)
		}
		dismiss := agentinstance.ProposalDispositionRequest{
			InstanceID: instance.ID, ReportID: report.ID, ProposalIndex: 1, Actor: "operator",
			State: agentinstance.ProposalDispositionDismissed,
		}
		for range 2 {
			if _, err := repo.SetProposalDisposition(ctx, dismiss); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := repo.PickProposal(ctx, agentinstance.PickRequest{
			InstanceID: instance.ID, ReportID: report.ID, Actor: "operator", QueueCap: 10,
		}); err != nil {
			t.Fatal(err)
		}
		metric := collector.FlushMetrics(t)[telemetry.MetricProposals]
		want := map[string]bool{
			"inspect:seen": true, "inspect:snoozed": true, "inspect:picked": true,
			"source/inbox:seen": true, "source/inbox:dismissed": true,
		}
		if !metric.Monotonic || metric.Unit != "{proposal}" {
			t.Fatalf("proposal metric = %+v", metric)
		}
		for _, point := range metric.Points {
			label := fmt.Sprintf("%s:%s", point.Attributes["kind"], point.Attributes["result"])
			if !want[label] || len(point.Attributes) != 2 || point.Value != 1 {
				t.Fatalf("unexpected proposal point: %+v", point)
			}
			delete(want, label)
		}
		if len(want) > 0 {
			t.Fatalf("missing proposal points: %v", want)
		}
	})

	for _, mode := range []string{
		"auto", "check", "check_manual", "linked", "linked_agent", "linked_limit", "linked_other", "linked_revoked",
		"linked_changed", "linked_missing", "linked_quiet", "report_always", "unknown_source", "operator",
		"unapproved", "limit", "queue_full", "no_main", "unattended", "canceled",
	} {
		t.Run("Should enforce pick transaction and lifecycle for "+mode+" [IT-003 IT-004]", func(t *testing.T) {
			db := openTestGlobalDB(t)
			workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "picks", "sess-picks")
			repo := db.Instances()
			instance, err := repo.Adopt(
				t.Context(),
				agentinstance.Instance{
					ProfileID:         store.DefaultProfileID,
					AgentName:         "coder",
					WorkspaceID:       workspace,
					PermissionCeiling: "{}",
					CreatedByKind:     "human",
				},
				main,
				10,
			)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			actions := []heartbeat.ActionDecl{
				{ID: "report", Title: "Report", Instructions: "Write a report.", AutoAccept: true},
			}
			linked := strings.HasPrefix(mode, "linked")
			if mode == "operator" || mode == "check_manual" || linked {
				actions[0].AutoAccept = false
			}
			digest, err := heartbeat.AuthorityDigest(heartbeat.CheckInsPolicy{}, heartbeat.AuthorityActions(actions))
			if err != nil {
				t.Fatal(err)
			}
			if mode != "unapproved" {
				if err := repo.ApproveAuthority(t.Context(), instance.ProfileID, dir, digest, "cli", now); err != nil {
					t.Fatal(err)
				}
			}
			admission := heartbeat.AdmitRequest{
				InstanceID: instance.ID, OccurrenceID: "pick-occ", Now: now,
				NextWakeAt: now.Add(time.Hour), MaxConcurrent: 2,
			}
			if linked || mode == "check_manual" || mode == "check" || mode == "report_always" {
				job := automationJobForTest(
					automation.AutomationScopeWorkspace,
					"picks",
					workspace,
					automation.JobSourceDynamic,
				)
				job.TargetKind, job.AgentName, job.DeliveryMode = automation.TargetKindAgentInstance, instance.AgentName, mode
				if linked || mode == "check_manual" {
					job.DeliveryMode = "check"
				}
				if linked {
					job.ActionID, job.ActionLinkedBy = "report", "operator"
					if mode == "linked_agent" {
						job.ActionLinkedBy = "agent"
					}
				}
				job, err = db.CreateJob(t.Context(), job)
				if err != nil {
					t.Fatal(err)
				}
				seedPickEvent(t, db, instance.ID, &job, actions[0], now)
				if mode == "linked_changed" {
					job.Prompt = "New instruction."
					if _, err := db.UpdateJob(t.Context(), job); err != nil {
						t.Fatal(err)
					}
				}
				admission.Scheduled = true
				admission.EventIDs = []string{"pick-event"}
			}
			admitted, err := repo.Admit(t.Context(), admission)
			if err != nil || !admitted {
				t.Fatalf("admit=%v err=%v", admitted, err)
			}
			limit, queueCap, unattended := 20, 10, int64(300)
			if mode == "operator" {
				limit = 0
			}
			if mode == "limit" {
				for i := range 20 {
					report, err := db.InstanceReports().
						AppendReport(t.Context(), instance.ID, agentinstance.ReportInput{SourceKey: fmt.Sprintf("occ:seed-%d", i), Kind: "failure", Payload: []byte(`{"reason":"seed","detail":"Historical pick"}`)})
					if err != nil {
						t.Fatal(err)
					}
					_, err = db.DB().
						ExecContext(t.Context(), `INSERT INTO agent_instance_proposal_picks(report_id,proposal_index,instance_id,actor,target_session_id,picked_at) VALUES(?,0,?,'auto_accept',?,?)`, report.ID, instance.ID, main, store.FormatTimestamp(now.Add(-time.Hour)))
					if err != nil {
						t.Fatal(err)
					}
				}
			}
			if mode == "queue_full" {
				queueCap = 1
				_, _, err := db.EnqueueSessionInput(
					t.Context(),
					store.SessionInputQueueInsert{
						ID:        "full",
						SessionID: main,
						Text:      "Existing",
						Mode:      "queue",
						Delivery:  "after_turn",
						QueueCap:  1,
						Now:       now,
						OwnerKind: "synthetic",
						TurnID:    "full-turn",
						SyntheticPrompt: &store.SessionInputSyntheticPrompt{
							RunID:    "full-run",
							Metadata: []byte(`{"kind":"fixture"}`),
						},
					},
				)
				if err != nil {
					t.Fatal(err)
				}
			}
			if mode == "unattended" {
				unattended = 1
			}
			if mode == "canceled" {
				if _, err := repo.Pause(t.Context(), instance.ID, "manual"); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "no_main" {
				if _, err := db.DB().
					ExecContext(t.Context(), "UPDATE agent_instances SET main_session_id=NULL WHERE id=?", instance.ID); err != nil {
					t.Fatal(err)
				}
			}
			outcome := heartbeat.TriageReplyOutcome(
				`{"proposals":[{"title":"Report this","body":"Evidence","item_keys":["task:1"],"action":"report"}]}`,
				heartbeat.CheckDigest{Items: []heartbeat.DigestItem{{Key: "task:1"}}},
				2,
				actions...)
			req := heartbeat.FinishRequest{
				DigestItemKeys:      map[string]bool{"task:1": true},
				InstanceID:          instance.ID,
				OccurrenceID:        "pick-occ",
				Source:              "timer",
				Result:              outcome.Result,
				Reason:              outcome.Reason,
				Report:              outcome.Report,
				Now:                 now,
				ExpiresAt:           now.Add(time.Hour),
				Actions:             actions,
				AuthorityDigest:     digest,
				DefinitionDir:       dir,
				AutoAcceptPerDay:    limit,
				QueueCap:            queueCap,
				UnattendedTurnLimit: unattended,
			}
			if linked {
				prepareLinkedFinish(t, db, &req, mode, instance.ProfileID)
			}
			if mode == "unknown_source" {
				req.DigestItemKeys = map[string]bool{"task:other": true}
			}
			result, err := repo.Finish(t.Context(), &req)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if mode == "auto" || mode == "check" || mode == "linked" {
				want = 1
			}
			if len(result.Picks) != want {
				t.Fatalf("picks=%+v", result.Picks)
			}
			retry, err := repo.Finish(t.Context(), &req)
			if err != nil || len(retry.Picks) != 0 {
				t.Fatalf("retry=%+v err=%v", retry, err)
			}
			if linked {
				if mode == "linked" {
					replayPickEvent(t, db.Path(), &req)
				}
				assertLinkedDecision(t, db, mode)
				return
			}
			if mode == "auto" {
				admitted, err := repo.Admit(
					t.Context(),
					heartbeat.AdmitRequest{
						InstanceID:    instance.ID,
						OccurrenceID:  "pick-next",
						Now:           now.Add(time.Minute),
						NextWakeAt:    now.Add(time.Hour),
						MaxConcurrent: 2,
						ManualCheck:   true,
					},
				)
				if err != nil || !admitted {
					t.Fatalf("next admit=%v err=%v", admitted, err)
				}
				next := req
				next.OccurrenceID = "pick-next"
				next.Now = now.Add(time.Minute)
				second, err := repo.Finish(t.Context(), &next)
				if err != nil || len(second.Picks) != 0 {
					t.Fatalf("deduped finish=%+v err=%v", second, err)
				}
			}
			if mode == "canceled" {
				return
			}
			reports, err := db.InstanceReports().
				ListReports(t.Context(), agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 100})
			wantReports := 1
			if mode == "limit" {
				wantReports = 21
			}
			if mode == "unattended" {
				wantReports = 2
			}
			if err != nil || len(reports) != wantReports {
				t.Fatalf("reports=%+v err=%v", reports, err)
			}
			var proposalReport agentinstance.Report
			for _, report := range reports {
				if report.Kind == "proposal" {
					proposalReport = report
					break
				}
			}
			if err := db.InstanceReports().
				ProjectPicks(t.Context(), &proposalReport, actionSnapshots(actions)...); err != nil {
				t.Fatal(err)
			}
			var projection struct {
				Proposals []agentinstance.ProposalPayload `json:"proposals"`
			}
			if err := json.Unmarshal(proposalReport.Payload, &projection); err != nil {
				t.Fatal(err)
			}
			expectedStatus := map[string]string{"auto": "picked", "limit": "limit", "queue_full": "queue_full", "unapproved": "unapproved", "no_main": "no_main", "unattended": "inactive", "operator": "none"}[mode]
			if expectedStatus != "" && projection.Proposals[0].AutoAcceptStatus != expectedStatus {
				t.Fatalf("projection=%+v", projection)
			}
			if mode == "queue_full" || mode == "limit" {
				if _, err := db.DB().
					ExecContext(t.Context(), "UPDATE session_input_queue SET status='canceled' WHERE session_id=?", main); err != nil {
					t.Fatal(err)
				}
				reader := db.InstanceReports()
				reader.now = func() time.Time { return now.Add(25 * time.Hour) }
				reread, err := reader.ListReports(
					t.Context(),
					agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 100},
				)
				if err != nil {
					t.Fatal(err)
				}
				for _, report := range reread {
					if report.ID == proposalReport.ID {
						var again struct {
							Proposals []agentinstance.ProposalPayload `json:"proposals"`
						}
						if err := json.Unmarshal(report.Payload, &again); err != nil {
							t.Fatal(err)
						}
						if again.Proposals[0].AutoAcceptStatus != expectedStatus {
							t.Fatalf("skip lost: %+v", again)
						}
					}
				}
			}
			if mode == "operator" {
				if _, err := repo.SetProposalDisposition(t.Context(), agentinstance.ProposalDispositionRequest{
					InstanceID: instance.ID, ReportID: proposalReport.ID, Actor: "operator",
					State: agentinstance.ProposalDispositionSnoozed, SnoozedUntil: new(now.Add(time.Hour)),
				}); err != nil {
					t.Fatal(err)
				}
				detail, err := repo.CheckInOccurrence(t.Context(), instance.ID, req.OccurrenceID)
				if err != nil || detail.Proposals.Waiting != 0 || len(detail.Proposals.Dispositions) != 1 ||
					detail.Proposals.Dispositions[0].ReportID != proposalReport.ID {
					t.Fatalf("snoozed check-in=%+v err=%v", detail.Proposals, err)
				}
				pickReq := agentinstance.PickRequest{
					InstanceID:    instance.ID,
					ReportID:      reports[0].ID,
					Actor:         "operator",
					ProposalIndex: 0,
					QueueCap:      10,
				}
				pick, err := repo.PickProposal(t.Context(), pickReq)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := repo.PickProposal(t.Context(), pickReq); !errors.Is(err, agentinstance.ErrAlreadyPicked) {
					t.Fatalf("repeat=%v", err)
				}
				if err := db.InstanceReports().ProjectPicks(t.Context(), &proposalReport); err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(proposalReport.Payload, []byte(`"auto_accept_status":"picked"`)) {
					t.Fatal("operator pick mislabeled auto")
				}
				entry, err := db.GetSessionInputQueueEntry(t.Context(), main, pick.QueueEntryID)
				if err != nil || entry.OriginClass != "human" {
					t.Fatalf("entry=%+v err=%v", entry, err)
				}
			}
			if mode == "auto" {
				metrics, err := repo.Metrics(t.Context(), instance.ProfileID, instance.WorkspaceID)
				if err != nil || metrics.Picks["auto_accept"] != 1 {
					t.Fatalf("pick metrics=%+v %v", metrics, err)
				}
				checks, err := repo.ListCheckIns(t.Context(), instance.ID, "", 100)
				if err != nil {
					t.Fatal(err)
				}
				var autoCount int64
				for _, check := range checks {
					autoCount += check.Proposals.AutoAccepted
					if check.OccurrenceID == "" {
						continue
					}
					one, err := repo.CheckInOccurrence(t.Context(), instance.ID, check.OccurrenceID)
					if err != nil || !reflect.DeepEqual(one.Proposals, check.Proposals) {
						t.Fatalf("occurrence read=%+v list=%+v err=%v", one.Proposals, check.Proposals, err)
					}
				}
				if autoCount != 1 {
					t.Fatalf("check-in proposals=%+v", checks)
				}
				pick := result.Picks[0]
				entry, err := db.GetSessionInputQueueEntry(t.Context(), main, pick.QueueEntryID)
				if err != nil || entry.OwnerKind != "synthetic" || entry.OriginClass != "synthetic" ||
					entry.MessageID != "pick:"+reports[0].ID+":0" {
					t.Fatalf("entry=%+v err=%v", entry, err)
				}
				if _, err := repo.Pause(t.Context(), instance.ID, "manual"); err != nil {
					t.Fatal(err)
				}
				entry, err = db.GetSessionInputQueueEntry(t.Context(), main, pick.QueueEntryID)
				if err != nil || entry.Status != "canceled" {
					t.Fatalf("entry=%+v err=%v", entry, err)
				}
				if err := db.InstanceReports().ProjectPicks(t.Context(), &proposalReport); err != nil {
					t.Fatal(err)
				}
				if !bytes.Contains(
					proposalReport.Payload,
					[]byte(`"state":"cancelled"`), //nolint:misspell // projected wire enum
				) {
					t.Fatalf("paused pick=%s", proposalReport.Payload)
				}
			}
		})
	}
}

// The report transaction owns exclusivity, retention and the input queue fence.
func TestInstanceProposalDispositions(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve a snooze on failed admission and clear it on exactly one pick", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "disposition", "sess-disposition")
		repo := db.Instances()
		instance, err := repo.Adopt(
			ctx,
			agentinstance.Instance{
				AgentName:         "coder",
				ProfileID:         store.DefaultProfileID,
				WorkspaceID:       workspace,
				PermissionCeiling: "{}",
				CreatedByKind:     "human",
			},
			main,
			10,
		)
		if err != nil {
			t.Fatal(err)
		}
		report := appendDispositionReport(t, db, instance.ID, "occ:disposition")
		request := agentinstance.ProposalDispositionRequest{
			InstanceID:   instance.ID,
			ReportID:     report.ID,
			Actor:        "agent",
			State:        agentinstance.ProposalDispositionSnoozed,
			SnoozedUntil: new(time.Now().Add(time.Hour)),
		}
		if _, err := repo.SetProposalDisposition(
			ctx,
			request,
		); !errors.Is(
			err,
			agentinstance.ErrDispositionOperatorOnly,
		) {
			t.Fatalf("agent snooze: %v", err)
		}
		pick := agentinstance.PickRequest{InstanceID: instance.ID, ReportID: report.ID, Actor: "agent", QueueCap: 10}
		if _, err := repo.PickProposal(ctx, pick); !errors.Is(err, agentinstance.ErrProposalPickOperatorOnly) {
			t.Fatalf("agent pick: %v", err)
		}
		pick.Actor = "operator"
		request.Actor = "operator"
		set := func(req agentinstance.ProposalDispositionRequest) {
			t.Helper()
			d, err := repo.SetProposalDisposition(ctx, req)
			if err != nil || d.State != req.State || d.Actor != "operator" || d.ProposalIndex != req.ProposalIndex ||
				d.ReportID != report.ID {
				t.Fatalf("disposition=%+v, error=%v", d, err)
			}
		}
		set(request)
		for _, want := range []bool{true, false} {
			if cleared, err := repo.ClearProposalSnooze(ctx, instance.ID, report.ID, 0); err != nil || cleared != want {
				t.Fatalf("cleared=%v want=%v err=%v", cleared, want, err)
			}
		}
		set(request)
		request.SnoozedUntil = new(request.SnoozedUntil.Add(time.Hour))
		set(request)
		dismissed := request
		dismissed.ProposalIndex = 1
		set(dismissed)
		dismissed.State, dismissed.SnoozedUntil = agentinstance.ProposalDispositionDismissed, nil
		set(dismissed)
		if cleared, err := repo.ClearProposalSnooze(ctx, instance.ID, report.ID, 1); err != nil || cleared {
			t.Fatalf("cleared dismissal=%v err=%v", cleared, err)
		}
		request.ProposalIndex = 1
		if _, err := repo.SetProposalDisposition(ctx, request); !errors.Is(err, agentinstance.ErrAlreadyDismissed) {
			t.Fatalf("snooze dismissed: %v", err)
		}
		pick.ProposalIndex = 1
		if _, err := repo.PickProposal(ctx, pick); !errors.Is(err, agentinstance.ErrAlreadyDismissed) {
			t.Fatalf("pick dismissed: %v", err)
		}
		assertAutoPicks := func() {
			t.Helper()
			count, err := sqlcgen.New(db.DB()).CountAutoPicks(ctx, sqlcgen.CountAutoPicksParams{
				InstanceID: instance.ID, PickedAt: store.FormatTimestamp(time.Now().Add(-24 * time.Hour)),
			})
			if err != nil || count != 0 {
				t.Fatalf("daily auto-accepts=%d err=%v", count, err)
			}
		}
		assertAutoPicks()
		metrics, err := repo.Metrics(ctx, instance.ProfileID, workspace)
		if err != nil || len(metrics.Picks) != 0 || metrics.Dispositions["snoozed"] != 1 ||
			metrics.Dispositions["dismissed"] != 1 {
			t.Fatalf("metrics=%+v err=%v", metrics, err)
		}
		pick.ProposalIndex = 0
		if _, err := repo.Pause(ctx, instance.ID, "manual"); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.PickProposal(ctx, pick); !errors.Is(err, agentinstance.ErrInstanceNotActive) {
			t.Fatalf("paused pick: %v", err)
		}
		rows, err := repo.ListProposalDispositions(ctx, report.ID)
		if err != nil || len(rows) != 2 || rows[0].SnoozedUntil == nil ||
			!rows[0].SnoozedUntil.Equal(*request.SnoozedUntil) || rows[1].SnoozedUntil != nil {
			t.Fatalf("rollback=%+v err=%v", rows, err)
		}
		if _, err := repo.Resume(ctx, instance.ID, 10, true); err != nil {
			t.Fatal(err)
		}
		result, err := repo.PickProposal(ctx, pick)
		if err != nil || result.QueueEntryID == "" {
			t.Fatalf("pick=%+v err=%v", result, err)
		}
		if _, err := repo.PickProposal(ctx, pick); !errors.Is(err, agentinstance.ErrAlreadyPicked) {
			t.Fatalf("duplicate pick: %v", err)
		}
		for _, req := range []agentinstance.ProposalDispositionRequest{request, dismissed} {
			req.ProposalIndex = 0
			if _, err := repo.SetProposalDisposition(ctx, req); !errors.Is(err, agentinstance.ErrAlreadyPicked) {
				t.Fatalf("%s after pick: %v", req.State, err)
			}
		}
		rows, err = repo.ListProposalDispositions(ctx, report.ID)
		if err != nil || len(rows) != 1 || rows[0].ProposalIndex != 1 {
			t.Fatalf("after pick=%+v err=%v", rows, err)
		}
		assertAutoPicks()
		metrics, err = repo.Metrics(ctx, instance.ProfileID, workspace)
		if err != nil || metrics.Picks["operator"] != 1 || metrics.Picks["auto_accept"] != 0 {
			t.Fatalf("pick metrics=%+v err=%v", metrics, err)
		}
	})
	t.Run(
		"Should limit triage to the last twenty dismissals and all active snoozes for its instance",
		func(t *testing.T) {
			t.Parallel()
			db := openTestGlobalDB(t)
			ctx := t.Context()
			repo := db.Instances()
			create := func(agent string) string {
				t.Helper()
				instance, _, err := repo.AdmitCreate(ctx, agentinstance.Instance{
					AgentName: agent, ProfileID: store.DefaultProfileID,
					CreatedByKind: "human", PermissionCeiling: "{}",
				}, 10)
				if err != nil {
					t.Fatal(err)
				}
				return instance.ID
			}
			id, other := create("coder"), create("other")
			until := time.Now().Add(time.Hour).UTC()
			for i := range 22 {
				owner := id
				if i == 21 {
					owner = other
				}
				report := appendDispositionReport(t, db, owner, fmt.Sprintf("occ:triage-%d", i))
				req := agentinstance.ProposalDispositionRequest{
					InstanceID: owner, ReportID: report.ID, Actor: "operator",
					State: agentinstance.ProposalDispositionDismissed,
				}
				if _, err := repo.SetProposalDisposition(ctx, req); err != nil {
					t.Fatal(err)
				}
				req.State, req.SnoozedUntil, req.ProposalIndex = agentinstance.ProposalDispositionSnoozed, &until, 1
				if _, err := repo.SetProposalDisposition(ctx, req); err != nil {
					t.Fatal(err)
				}
			}
			rows, err := repo.TriageDispositions(ctx, id)
			if err != nil || len(rows.Dismissed) != 20 || len(rows.Snoozed) != 21 {
				t.Fatalf("dismissed=%d snoozed=%d err=%v", len(rows.Dismissed), len(rows.Snoozed), err)
			}
			for i, row := range rows.Dismissed {
				if row.ReportID != rows.Snoozed[i].ReportID || row.ProposalIndex != 0 || row.Title != "First" ||
					!slices.Equal(row.ItemKeys, []string{"one"}) || row.SnoozedUntil != nil {
					t.Fatalf("dismissed[%d]=%+v snoozed=%+v", i, row, rows.Snoozed[i])
				}
			}
		},
	)
	t.Run("Should reject unrelated reports and untracked proposal indices", func(t *testing.T) {
		t.Parallel()
		db := openTestGlobalDB(t)
		ctx := t.Context()
		repo := db.Instances()
		instance, _, err := repo.AdmitCreate(
			ctx,
			agentinstance.Instance{
				AgentName:         "coder",
				ProfileID:         store.DefaultProfileID,
				CreatedByKind:     "human",
				PermissionCeiling: "{}",
			},
			10,
		)
		if err != nil {
			t.Fatal(err)
		}
		legacy := appendDispositionReport(t, db, instance.ID, "occ:legacy")
		if _, err := db.DB().
			ExecContext(ctx, "UPDATE agent_instance_reports SET picks_tracked=0 WHERE id=?", legacy.ID); err != nil {
			t.Fatal(err)
		}
		skill := appendDispositionReport(t, db, instance.ID, "skill_review:skill")
		action := appendDispositionReport(t, db, instance.ID, "occ:action")
		failure, err := db.InstanceReports().
			AppendReport(ctx, instance.ID, agentinstance.ReportInput{Kind: "failure", SourceKey: "occ:failure", Payload: []byte(`{"reason":"failed","detail":"error"}`)})
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			id, report string
			index      int
			want       error
		}{
			{instance.ID, skill.ID, 0, agentinstance.ErrNotActionProposal},
			{instance.ID, legacy.ID, 0, agentinstance.ErrNotDispositionTracked},
			{instance.ID, failure.ID, 0, agentinstance.ErrReportNotProposal},
			{"foreign", action.ID, 0, agentinstance.ErrReportNotFound},
			{instance.ID, action.ID, -1, agentinstance.ErrProposalRange},
			{instance.ID, action.ID, 2, agentinstance.ErrProposalRange},
		} {
			req := agentinstance.ProposalDispositionRequest{
				InstanceID:    tc.id,
				ReportID:      tc.report,
				ProposalIndex: tc.index,
				Actor:         "operator",
				State:         agentinstance.ProposalDispositionDismissed,
			}
			_, dismissErr := repo.SetProposalDisposition(ctx, req)
			_, clearErr := repo.ClearProposalSnooze(ctx, tc.id, tc.report, tc.index)
			_, pickErr := repo.PickProposal(
				ctx,
				agentinstance.PickRequest{
					InstanceID:    tc.id,
					ReportID:      tc.report,
					ProposalIndex: tc.index,
					Actor:         "operator",
				},
			)
			if !errors.Is(dismissErr, tc.want) || !errors.Is(clearErr, tc.want) || !errors.Is(pickErr, tc.want) {
				t.Fatalf("want %v, got dismiss=%v clear=%v pick=%v", tc.want, dismissErr, clearErr, pickErr)
			}
		}
	})
}

func appendDispositionReport(t *testing.T, db *GlobalDB, instanceID, key string) agentinstance.Report {
	t.Helper()
	report, err := db.InstanceReports().AppendReport(t.Context(), instanceID, agentinstance.ReportInput{
		Kind:      "proposal",
		SourceKey: key,
		Payload: []byte(
			`{"proposals":[{"title":"First","body":"Inspect","item_keys":["one"]},{"title":"Second","body":"Inspect","item_keys":["two"]}]}`,
		),
	})
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestInstanceDispositionRetention(t *testing.T) {
	t.Parallel()
	t.Run("Should retain delivered proposals through restart and wake each snooze once at expiry", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), GlobalDatabaseName)
		start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
		now := start
		var clock atomic.Int64
		clock.Store(start.UnixNano())
		open := func() *GlobalDB {
			t.Helper()
			db, err := OpenGlobalDB(ctx, path, WithClock(func() time.Time { return time.Unix(0, clock.Load()).UTC() }))
			if err != nil {
				t.Fatal(err)
			}
			return db
		}
		db := open()
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
		workspace, main := registerHeartbeatWorkspaceAndSession(t, db, "retention", "sess-retention")
		instance, err := db.Instances().
			Adopt(ctx, agentinstance.Instance{AgentName: "coder", ProfileID: store.DefaultProfileID, WorkspaceID: workspace, PermissionCeiling: "{}", CreatedByKind: "human"}, main, 10)
		if err != nil {
			t.Fatal(err)
		}
		unresolved := appendDispositionReport(t, db, instance.ID, "occ:unresolved")
		snoozed := appendDispositionReport(t, db, instance.ID, "occ:snoozed")
		dismissed := appendDispositionReport(t, db, instance.ID, "occ:dismissed")
		for i, report := range []agentinstance.Report{unresolved, snoozed, dismissed} {
			if err := db.InstanceReports().MarkReportPublished(ctx, report.ID, main, int64(i+1)); err != nil {
				t.Fatal(err)
			}
		}
		until := start.Add(90 * 24 * time.Hour)
		req := agentinstance.ProposalDispositionRequest{
			InstanceID: instance.ID,
			ReportID:   snoozed.ID,
			Actor:      "operator",
			State:      agentinstance.ProposalDispositionSnoozed,
		}
		for _, bad := range []*time.Time{nil, new(start.Add(-time.Second)), &start, new(until.Add(time.Nanosecond))} {
			req.SnoozedUntil = bad
			if _, err := db.Instances().
				SetProposalDisposition(ctx, req); !errors.Is(
				err,
				agentinstance.ErrInvalidSnoozeTime,
			) {
				t.Fatalf("until=%v err=%v", bad, err)
			}
		}
		req.SnoozedUntil = &until
		if _, err := db.Instances().SetProposalDisposition(ctx, req); err != nil {
			t.Fatal(err)
		}
		req.State, req.SnoozedUntil = agentinstance.ProposalDispositionDismissed, nil
		for _, row := range []struct {
			id    string
			index int
		}{{snoozed.ID, 1}, {dismissed.ID, 0}, {dismissed.ID, 1}, {unresolved.ID, 0}} {
			req.ReportID, req.ProposalIndex = row.id, row.index
			if _, err := db.Instances().SetProposalDisposition(ctx, req); err != nil {
				t.Fatal(err)
			}
		}
		admission := promptAdmissionRequest(workspace, main, "retention", now)
		admission.HumanIngress = true
		if _, created, err := db.ClaimSessionPromptAdmission(ctx, admission); err != nil || !created {
			t.Fatalf("created=%v err=%v", created, err)
		}
		if err := db.CommitSessionPromptDispatch(ctx, workspace, main, admission.IdempotencyKey, now); err != nil {
			t.Fatal(err)
		}
		if reports, err := db.DispatchSessionReports(
			ctx,
			workspace,
			main,
			[]string{admission.MessageID},
			now,
		); err != nil ||
			len(reports) != 3 {
			t.Fatalf("delivered=%d err=%v", len(reports), err)
		}
		sweep := func(want int64) {
			t.Helper()
			clock.Store(now.UnixNano())
			if count, err := db.InstanceReports().
				SweepTerminalReports(ctx, now, 48*time.Hour, 100); err != nil ||
				count != want {
				t.Fatalf("at %s removed=%d want=%d err=%v", now, count, want, err)
			}
		}
		now = start.Add(7*24*time.Hour - time.Nanosecond)
		sweep(0)
		if err := db.Close(ctx); err != nil {
			t.Fatal(err)
		}
		db = open()
		contextRows, err := db.Instances().TriageDispositions(ctx, instance.ID)
		if err != nil || len(contextRows.Dismissed) != 4 || len(contextRows.Snoozed) != 1 ||
			!slices.Equal(contextRows.Snoozed[0].ItemKeys, []string{"one"}) {
			t.Fatalf("restart=%+v err=%v", contextRows, err)
		}
		req.ReportID, req.ProposalIndex = dismissed.ID, 0
		repeated, err := db.Instances().SetProposalDisposition(ctx, req)
		if err != nil || !repeated.UpdatedAt.Equal(start) {
			t.Fatalf("repeat extended the dismissal window: %+v err=%v", repeated, err)
		}
		now = start.Add(7 * 24 * time.Hour)
		sweep(1)
		contextRows, err = db.Instances().TriageDispositions(ctx, instance.ID)
		if err != nil || len(contextRows.Dismissed) != 0 || len(contextRows.Snoozed) != 1 {
			t.Fatalf("cutoff=%+v err=%v", contextRows, err)
		}
		if ids, err := db.Instances().
			WakeExpiredProposalSnoozes(ctx, until.Add(-time.Nanosecond), 1); err != nil ||
			len(ids) != 0 {
			t.Fatalf("early wake=%v err=%v", ids, err)
		}
		now = until
		sweep(0)
		for _, want := range [][]string{{instance.ID}, nil} {
			ids, err := db.Instances().WakeExpiredProposalSnoozes(ctx, now, 1)
			if err != nil || !slices.Equal(ids, want) {
				t.Fatalf("wake=%v want=%v err=%v", ids, want, err)
			}
		}
		sweep(0)
		reports, err := db.InstanceReports().
			ListReports(ctx, agentinstance.ReportQuery{InstanceID: instance.ID, Limit: 100})
		if err != nil || len(reports) != 2 {
			t.Fatalf("retained=%+v err=%v", reports, err)
		}
		for _, r := range reports {
			if r.ID == dismissed.ID || bytes.Contains(r.Payload, []byte("snoozed_until")) {
				t.Fatalf("unexpected retained state: %+v", r)
			}
		}
	})
}

func TestMemoryRemovalRetention(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, owner := catalogMainFixture(t)
	ledger := db.Instances()
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	ledger.now = func() time.Time { return now }
	memory := agentmemory.NewStore(t.TempDir())
	memory.BindLedger(ledger)
	key := agentmemory.Key{ProfileID: owner.ProfileID, Origin: "user", Agent: "coder"}
	doc, err := memory.Add(key, now, "Global", "Use the release branch", "")
	if err != nil || len(doc.Entries) != 1 {
		t.Fatalf("new note = %+v, %v", doc, err)
	}
	history, err := memory.History(key)
	if err != nil || len(history) == 0 {
		t.Fatalf("history = %v, %v", history, err)
	}
	id := doc.Entries[0].EntryDigest
	if _, err := memory.ForgetEntry(key, id); err != nil {
		t.Fatal(err)
	}
	other := map[string]agentmemory.Source{
		"expired": {SessionID: "deleted", TurnID: "turn"},
		"live":    {SessionID: owner.MainSessionID, TurnID: "turn"},
	}
	if err := ledger.BeginMemoryRemoval(key, other, ""); err != nil {
		t.Fatal(err)
	}
	for digest := range other {
		if err := ledger.CommitMemoryOrigin(key, digest, "", agentmemory.Source{}); err != nil {
			t.Fatal(err)
		}
	}
	for _, days := range []int{180, 181} {
		if err := ledger.PruneMemoryRemovals(ctx, now.AddDate(0, 0, days), memory); err != nil {
			t.Fatal(err)
		}
		removed, err := ledger.RemovedMemoryDigests(key)
		if err != nil || !slices.Contains(removed, id) || !slices.Contains(removed, "live") ||
			slices.Contains(removed, "expired") != (days == 180) {
			t.Fatalf("day %d: removed digests = %v, %v", days, removed, err)
		}
	}
	revision := history[len(history)-1].ID
	if got, err := memory.AsAgent().Rollback(key, revision); err != nil || len(got.Entries) != 0 {
		t.Fatalf("agent rollback = %+v, %v", got, err)
	}
	if got, err := memory.Rollback(key, revision); err != nil || got.Content != doc.Content {
		t.Fatalf("operator rollback = %+v, %v", got, err)
	}
}

func TestAutonomyHistoryRetention(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, owner := catalogMainFixture(t)
	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -91)
	threshold := now.AddDate(0, 0, -30)
	exec := func(stmt string, args ...any) {
		t.Helper()
		if _, err := db.DB().ExecContext(ctx, stmt, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO agent_follow_ups(id,instance_id,origin,kind,owner,title,state,closed_at)
 VALUES ('old',?1,'manual','commitment','agent','old','done',?2),
 ('current',?1,'manual','commitment','agent','current','dismissed',?3),
 ('open',?1,'manual','commitment','agent','open','open',NULL)`, owner.ID, old.UnixMilli(), now.AddDate(0, 0, -90).UnixMilli())
	exec(`INSERT INTO agent_proposal_outcomes(report_id,proposal_index,instance_id,kind,outcome,at)
 VALUES ('old',0,?1,'work','seen',?2),('current',0,?1,'work','seen',?3)`, owner.ID, old.UnixMicro(), threshold.UnixMicro())
	exec(`INSERT INTO turn_checks(origin_session_id,request_id,state,checked_turn_id,updated_at,published_at)
 VALUES (?1,'published','done','t',?2,?2),(?1,'unpublished','done','t',?2,0),
 (?1,'superseded','superseded','t',?2,0),(?1,'due','due','t',?2,0),(?1,'current','done','t',?3,?3)`,
		owner.MainSessionID, old.UnixMilli(), threshold.UnixMilli())
	for _, state := range []string{"confirmed", "failed", "prepared", "sent", "uncertain", "resolved"} {
		exec(
			`INSERT INTO external_operations(id,session_id,instance_id,tool_id,effect_digest,request_key,state,created_at)
 VALUES (?1,?2,?3,'send',?1,?1,?1,?4)`,
			state,
			owner.MainSessionID,
			owner.ID,
			old.UnixMicro(),
		)
	}
	approvalCtx := toolspkg.WithApprovalProfile(ctx, owner.ProfileID)
	for _, id := range []string{"apr_pending", "apr_dispatch"} {
		req := pendingApprovalTestRequest(owner.WorkspaceID, "inv-"+id, now.Add(time.Hour))
		req.InstanceID, req.SessionID = owner.ID, owner.MainSessionID
		req.Args = json.RawMessage(fmt.Sprintf(`{"value":%q}`, id))
		req.Origin, req.ExecutorKey = toolspkg.ApprovalOriginHostedTool, string(req.Target.ToolID)
		if _, err := db.CreateApproval(approvalCtx, id, req, now); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ResolveApproval(approvalCtx, "apr_dispatch", toolspkg.ApprovalApproved, now); err != nil {
		t.Fatal(err)
	}
	exec(
		`INSERT INTO external_operations(id,session_id,instance_id,tool_id,effect_digest,request_key,state,created_at,approval_id)
 VALUES ('fresh',?1,?2,'send','fresh','fresh','prepared',?3,NULL),
 ('pending',?1,?2,'compozy__test','pending','pending','prepared',?4,'apr_pending'),
 ('dispatch',?1,?2,'compozy__test','dispatch','dispatch','prepared',?4,'apr_dispatch')`,
		owner.MainSessionID,
		owner.ID,
		threshold.UnixMicro(),
		threshold.Add(-time.Microsecond).UnixMicro(),
	)
	exec(`UPDATE external_operations SET receipt_json='{"resolution":{"wake_state":"queued"}}' WHERE id='resolved'`)
	exec(
		`INSERT INTO agent_extraction_turns(instance_id,extractor,session_id,turn_id,turn_at,profile_id,origin,agent_name,state)
 VALUES (?1,'memory',?2,'turn',?3,?4,'local','coder','complete'),(?1,'follow_up',?2,'turn',?3,?4,'local','coder','failed')`,
		owner.ID,
		owner.MainSessionID,
		old.UnixMilli(),
		owner.ProfileID,
	)
	if _, err := db.InstanceReports().SweepTerminalReports(ctx, now, 0, 10); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ query, want string }{
		{`SELECT group_concat(id) FROM (SELECT id FROM agent_follow_ups ORDER BY id)`, "current,open"},
		{`SELECT report_id FROM agent_proposal_outcomes ORDER BY at LIMIT 1`, "current"},
		{`SELECT group_concat(request_id) FROM (SELECT request_id FROM turn_checks ORDER BY request_id)`, "current,due,unpublished"},
		{`SELECT group_concat(id) FROM (SELECT id FROM external_operations ORDER BY id)`, "dispatch,fresh,pending,resolved,sent,uncertain"},
		{`SELECT group_concat(extractor) FROM (SELECT extractor FROM agent_extraction_turns ORDER BY extractor)`, "follow_up,memory"},
	} {
		var got string
		if err := db.DB().QueryRowContext(ctx, tc.query).Scan(&got); err != nil || got != tc.want {
			t.Errorf("%s = %q want %q err=%v", tc.query, got, tc.want, err)
		}
	}
}

// IT-002 exercises admission, the call ledger, settlement and report projection in the same database.
func TestObservedReadSettlement(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, interveningJob                          string
		scheduled, proposal, possibleWrite, doneWrite bool
	}{
		{name: "keep an ambient event and its digest open"},
		{name: "skip a successful job between equal heartbeat failures", interveningJob: "ok"},
		{name: "separate equal job and heartbeat failures", interveningJob: "failed"},
		{name: "settle a briefing on the third failure", scheduled: true},
		{name: "keep a new proposal on an equal retry", scheduled: true, proposal: true},
		{name: "stop after a possible write", scheduled: true, possibleWrite: true},
		{name: "consume a trigger after a possible write", possibleWrite: true},
		{name: "consume a trigger after a completed write", doneWrite: true},
	} {
		t.Run("Should "+tc.name+" [IT-002]", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db, target, id := instanceEventTestTarget(t)
			repo := db.Instances()
			now := time.Date(2030, 5, 1, 8, 0, 0, 0, time.UTC)
			jobsByEvent := make(map[string]automation.Job)
			createEvent := func(event string, scheduled bool) {
				t.Helper()
				var job automation.Job
				kind := "trigger"
				if scheduled {
					kind = "job"
					job = automationJobForTest(
						automation.AutomationScopeWorkspace,
						event,
						target.WorkspaceID,
						automation.JobSourceDynamic,
					)
					job.TargetKind, job.AgentName = automation.TargetKindAgentInstance, target.AgentName
					job.DeliveryMode = "report_always"
					var err error
					job, err = db.CreateJob(ctx, job)
					if err != nil {
						t.Fatal(err)
					}
				}
				_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instance_events
    (id,instance_id,trigger_id,run_id,summary,received_at,source_kind,job_id,delivery_mode)
    VALUES (?,?,'',?,'Read',?,?,?,'report_always')`, event, id, event, store.FormatTimestamp(now), kind, job.ID)
				if err != nil {
					t.Fatal(err)
				}
				jobsByEvent[event] = job
			}
			createEvent("first", tc.scheduled)
			run := func(event, digest string, attempt, wantReports int, proposal, settled bool) {
				t.Helper()
				job := jobsByEvent[event]
				scheduled := job.ID != ""
				now = now.Add(time.Hour)
				occ := fmt.Sprintf("read-%s-%d", event, attempt)
				admitted, err := repo.Admit(ctx, heartbeat.AdmitRequest{
					InstanceID: id, OccurrenceID: occ, Now: now, NextWakeAt: now.Add(time.Minute), MaxConcurrent: 1,
					Scheduled: scheduled, EventIDs: []string{event},
				})
				if err != nil || !admitted {
					t.Fatalf("admit %s: %v %v", occ, admitted, err)
				}
				policy := toolspkg.CheckInPolicy{InstanceID: id, OccurrenceID: occ, MaxToolCalls: 5, MaxWriteCalls: 1}
				const tool = "mcp__fixture__read"
				decision, err := repo.Begin(ctx, toolspkg.CheckInAttempt{
					ToolID: tool, Access: toolspkg.AccessRead, Backend: toolspkg.BackendMCP, InputDigest: digest,
				}, policy)
				if err != nil || !decision.Allowed {
					t.Fatalf("begin: %+v %v", decision, err)
				}
				if err := repo.FinishToolCall(
					ctx,
					occ,
					decision.Seq,
					string(heartbeat.WakeResultCancelled),
					"tool_timed_out",
					time.Second,
				); err != nil {
					t.Fatal(err)
				}
				if tc.possibleWrite || tc.doneWrite {
					write, err := repo.Begin(
						ctx,
						toolspkg.CheckInAttempt{ToolID: "mcp__fixture__write", Access: toolspkg.AccessWrite},
						policy,
					)
					if err != nil || !write.Allowed {
						t.Fatalf("write: %+v %v", write, err)
					}
					if tc.doneWrite {
						if err := repo.FinishToolCall(ctx, occ, write.Seq, "ok", "", time.Second); err != nil {
							t.Fatal(err)
						}
					}
				}
				missing := []automation.UnsatisfiedRead{
					{ReadID: tool, Reason: "call_incomplete", Observed: true, CallSeq: int64(decision.Seq)},
				}
				detail, report, err := heartbeat.ObservedFailureReport(missing)
				if err != nil {
					t.Fatal(err)
				}
				req := &heartbeat.FinishRequest{
					InstanceID:          id,
					OccurrenceID:        occ,
					Now:                 now,
					ExpiresAt:           now.Add(24 * time.Hour),
					Source:              "timer",
					Scheduled:           scheduled,
					Interval:            time.Minute,
					MaxInterval:         time.Hour,
					FatigueLimit:        1,
					UnattendedTurnLimit: 1,
					Digest:              "new",
					AutomationCursor:    "new",
					Result:              "failed",
					Reason:              heartbeat.ReasonIncompleteRead,
					ReadStatus:          heartbeat.ReasonIncompleteRead,
					UnsatisfiedReads:    missing,
					ObservedReadFailure: true,
					Detail:              detail,
					Report:              report,
				}
				if proposal {
					req.Result, req.Reason, req.Detail = "reported", string(heartbeat.WakeReasonScheduledBriefing), ""
					req.Report = &agentinstance.ReportInput{
						Kind:    "proposal",
						Payload: []byte(`{"proposals":[{"title":"Review","body":"Read this","item_keys":["one"]}]}`),
					}
				}
				result, err := repo.Finish(ctx, req)
				if err != nil || !result.Changed || result.Paused != nil {
					t.Fatalf("finish: %+v %v", result, err)
				}
				if again, err := repo.Finish(ctx, req); err != nil || again.Changed {
					t.Fatalf("repeat: %+v %v", again, err)
				}
				state, err := repo.WakeState(ctx, id)
				if err != nil || state.LastDigest != "" || state.AutomationCursor != "" || state.FailureStreak != 0 ||
					state.UnattendedTurns != 0 {
					t.Fatalf("wake: %+v %v", state, err)
				}
				next := heartbeat.NextCheckTime(now, 2*time.Minute, id)
				// A different pending event retains its earlier deadline.
				if event == "between" || tc.interveningJob == "failed" && attempt == 2 {
					next = now.Add(time.Minute)
				}
				if !proposal && state.NextWakeAt != store.FormatTimestamp(next) {
					t.Fatalf("next wake: got %s, want %s", state.NextWakeAt, next)
				}
				var consumed bool
				var attempts int
				err = db.DB().
					QueryRowContext(ctx, `SELECT consumed_at IS NOT NULL,attempt_count FROM agent_instance_events WHERE id=?`, event).
					Scan(&consumed, &attempts)
				if err != nil || consumed != settled || scheduled && attempts != attempt {
					t.Fatalf("event: %v %d %v", consumed, attempts, err)
				}
				if scheduled {
					jobs := []automation.Job{job}
					if err := db.HydrateJobReadStatuses(ctx, jobs); err != nil {
						t.Fatal(err)
					}
					status := jobs[0].LastReadStatus
					if status == nil || status.ReadStatus != heartbeat.ReasonIncompleteRead ||
						status.VerifiedAt != nil ||
						status.OccurrenceID != occ {
						t.Fatalf("job: %+v", status)
					}
				}
				row, err := repo.Occurrence(ctx, id, occ)
				if err != nil || row.Result != req.Result || row.ReadStatus != heartbeat.ReasonIncompleteRead ||
					!slices.Equal(
						row.UnsatisfiedReads,
						missing,
					) || len(row.ToolCalls) == 0 || row.ToolCalls[0].InputDigest != digest {
					t.Fatalf("occurrence: %+v %v", row, err)
				}
				reports, err := db.InstanceReports().
					ListReports(ctx, agentinstance.ReportQuery{InstanceID: id, Limit: 10})
				if err != nil || len(reports) != wantReports {
					t.Fatalf("reports: %+v %v", reports, err)
				}
				last := reports[len(reports)-1]
				if last.Kind != req.Report.Kind || !bytes.Contains(last.Payload, []byte(tool)) ||
					!bytes.Contains(
						last.Payload,
						[]byte(`"errors":1`),
					) || bytes.Contains(last.Payload, []byte("input_digest")) {
					t.Fatalf("report: %s %s", last.Kind, last.Payload)
				}
				if proposal {
					publications, err := db.InstanceReports().UnpublishedReports(ctx, "", 10)
					if err != nil {
						t.Fatal(err)
					}
					found := false
					for _, publication := range publications {
						if publication.Report.ID == last.ID {
							payload := publication.Report.Payload
							found = bytes.Contains(payload, []byte("Review")) &&
								bytes.Contains(payload, []byte(`"observed":true`)) &&
								bytes.Contains(payload, []byte(`"read_status":"incomplete_read"`))
						}
					}
					if !found {
						t.Fatal("missing proposal or audit in the conversation")
					}
				}
			}
			run("first", "a", 1, 1, false, tc.possibleWrite || tc.doneWrite)
			if tc.interveningJob != "" {
				createEvent("between", true)
				want := 1
				if tc.interveningJob == "failed" {
					run("between", "a", 1, 2, false, false)
					want = 2
				} else {
					now = now.Add(time.Hour)
					admitted, err := repo.Admit(ctx, heartbeat.AdmitRequest{
						InstanceID: id, OccurrenceID: "successful-job", Now: now, NextWakeAt: now.Add(time.Minute),
						MaxConcurrent: 1, Scheduled: true, EventIDs: []string{"between"},
					})
					if err != nil || !admitted {
						t.Fatalf("admit job: %v %v", admitted, err)
					}
					result, err := repo.Finish(ctx, &heartbeat.FinishRequest{
						InstanceID:   id,
						OccurrenceID: "successful-job",
						Now:          now,
						ExpiresAt:    now.Add(time.Hour),
						Source:       "timer",
						Scheduled:    true,
						Result:       "quiet",
						Reason:       "quiet",
						ReadStatus:   "ok",
					})
					if err != nil || !result.Changed {
						t.Fatalf("finish job: %+v %v", result, err)
					}
				}
				run("first", "a", 2, want, false, false)
				return
			}
			if tc.possibleWrite || tc.doneWrite {
				if err := db.Close(ctx); err != nil {
					t.Fatal(err)
				}
				reopened := openGlobalDBForTest(t, db.Path())
				_, facts, err := reopened.Instances().CollectorFacts(ctx, id, heartbeat.CollectorScope{})
				if err != nil || len(facts.AutomationEvents) != 0 {
					t.Fatalf("pending triggers after restart: %+v %v", facts.AutomationEvents, err)
				}
				return
			}
			if tc.proposal {
				run("first", "a", 2, 2, true, true)
				return
			}
			run("first", "a", 2, 1, false, false)
			if !tc.scheduled {
				run("first", "b", 3, 2, false, false)
				return
			}
			run("first", "a", 3, 1, false, true)
			createEvent("second", true)
			run("second", "a", 1, 2, false, false)
			run("second", "b", 2, 3, false, false)
		})
	}
}

// IT-004. Bind the event to a closed automation run.
func seedPickEvent(
	t *testing.T,
	db *GlobalDB,
	instance string,
	job *automation.Job,
	action heartbeat.ActionDecl,
	now time.Time,
) {
	t.Helper()
	revision := ""
	if job.ActionID != "" {
		revision = automation.ScheduleRevision(job, new(automation.ScheduleAction(action)))
		run := automationRunForJob(job.ID, automation.RunCompleted, 1, now)
		run.ID = "pick-run"
		run.Metadata = map[string]any{"action_id": job.ActionID, "action_revision": revision}
		if _, err := db.CreateRun(t.Context(), run); err != nil {
			t.Fatal(err)
		}
	}
	_, err := db.DB().ExecContext(t.Context(), `INSERT INTO agent_instance_events
 (id,instance_id,trigger_id,run_id,summary,received_at,source_kind,job_id,delivery_mode,
 action_id,action_linked_by,action_revision,attempt_count)
 VALUES ('pick-event',?,'','pick-run','Report',?,'job',?,?,?,?,?,0)`,
		instance, store.FormatTimestamp(now), job.ID, job.DeliveryMode, job.ActionID, job.ActionLinkedBy, revision)
	if err != nil {
		t.Fatal(err)
	}
}

func prepareLinkedFinish(t *testing.T, db *GlobalDB, req *heartbeat.FinishRequest, mode, profile string) {
	t.Helper()
	switch mode {
	case "linked_limit":
		req.AutoAcceptPerDay = 0
	case "linked_revoked":
		if err := db.Instances().RevokeAuthority(t.Context(), profile, req.DefinitionDir); err != nil {
			t.Fatal(err)
		}
	case "linked_quiet":
		req.Result, req.Report = "quiet", nil
	case "linked_missing":
		req.Actions = nil
	case "linked_other":
		req.Actions = append(
			req.Actions,
			heartbeat.ActionDecl{ID: "other", Title: "Other", Instructions: "Review.", AutoAccept: true},
		)
		req.Report.Payload = []byte(
			`{"proposals":[{"title":"Other","body":"Evidence","item_keys":["task:1"],"action":"other"}]}`,
		)
	case "linked":
		req.DigestItemKeys["task:2"] = true
		req.Report.Payload = []byte(`{"proposals":[
 {"title":"First","body":"First item","item_keys":["task:1"],"action":"report"},
 {"title":"Second","body":"Second item","item_keys":["task:2"],"action":"report"}]}`)
	}
}

func assertLinkedDecision(t *testing.T, db *GlobalDB, mode string) {
	t.Helper()
	run, err := db.GetRun(t.Context(), "pick-run")
	if err != nil || run.Status != automation.RunCompleted || run.EndedAt == nil {
		t.Fatalf("run=%+v err=%v", run, err)
	}
	state := "refused"
	if mode == "linked" {
		state = "queued"
	}
	if mode == "linked_quiet" {
		state = "skipped"
	}
	reasons := map[string]string{
		"linked_agent":   "unapproved",
		"linked_revoked": "unapproved",
		"linked_limit":   "limit",
		"linked_changed": "job_changed",
		"linked_other":   "not_proposed",
		"linked_missing": "action_missing",
		"linked_quiet":   "not_proposed",
	}
	reason, hasReason := run.Metadata["action_reason"].(string)
	if hasReason != (state != "queued") {
		t.Fatalf("unexpected reason: %+v", run.Metadata)
	}
	if run.Metadata["action_state"] != state || reason != reasons[mode] {
		t.Fatalf("decision=%+v", run.Metadata)
	}
	if mode == "linked" {
		var count int
		err = db.DB().
			QueryRowContext(t.Context(), "SELECT count(*) FROM agent_instance_proposal_picks WHERE event_id='pick-event'").
			Scan(&count)
		if err != nil || count != 1 {
			t.Fatalf("count=%d err=%v", count, err)
		}
		_, err = db.DB().ExecContext(t.Context(), `INSERT INTO agent_instance_proposal_picks
 (report_id,proposal_index,instance_id,actor,target_session_id,picked_at,event_id)
 SELECT report_id,proposal_index+1,instance_id,actor,target_session_id,picked_at,event_id
 FROM agent_instance_proposal_picks WHERE event_id='pick-event'`)
		if err == nil || !strings.Contains(err.Error(), "event_id") {
			t.Fatalf("duplicate event: %v", err)
		}
	}
}

func replayPickEvent(t *testing.T, path string, input *heartbeat.FinishRequest) {
	t.Helper()
	ctx := t.Context()
	db, err := OpenGlobalDB(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	// Expose the same event to a new attempt despite its committed first pick.
	if _, err := db.DB().ExecContext(ctx,
		"UPDATE agent_instance_events SET consumed_at=NULL WHERE id='pick-event'"); err != nil {
		t.Fatal(err)
	}
	req := *input
	req.OccurrenceID = "pick-replay"
	req.Now = req.Now.Add(time.Minute)
	accepted, err := db.Instances().Admit(ctx, heartbeat.AdmitRequest{
		InstanceID: req.InstanceID, OccurrenceID: req.OccurrenceID, Now: req.Now,
		ManualCheck: true, Scheduled: true, EventIDs: []string{"pick-event"}, MaxConcurrent: 1,
	})
	if err != nil || !accepted {
		t.Fatalf("admission after restart: %v %v", accepted, err)
	}
	result, err := db.Instances().Finish(ctx, &req)
	if err != nil || !result.Changed || len(result.Picks) > 0 {
		t.Fatalf("replay after restart: %+v %v", result, err)
	}
}

func testBriefingDay(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db, target, id := instanceEventTestTarget(t)
	jobs := make([]string, 2)
	for i := range jobs {
		job := automationJobForTest(
			automation.AutomationScopeWorkspace,
			fmt.Sprintf("job-%d", i),
			target.WorkspaceID,
			automation.JobSourceDynamic,
		)
		job.TargetKind, job.AgentName, job.DeliveryMode = automation.TargetKindAgentInstance, target.AgentName, "report_always"
		saved, err := db.CreateJob(ctx, job)
		if err != nil {
			t.Fatal(err)
		}
		jobs[i] = saved.ID
	}
	started := time.Date(2030, 5, 2, 2, 59, 0, 0, time.UTC)
	const day = "2030-05-01"
	var occurrence int
	read := func(job int, start, count int, localDay, zone string) agentinstance.DayCard {
		t.Helper()
		occurrence++
		event := fmt.Sprintf("brief-%03d", occurrence)
		_, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instance_events
    (id,instance_id,trigger_id,run_id,summary,received_at,source_kind,job_id,delivery_mode)
    VALUES (?,?,'',?,'Read',?,'job',?,'report_always')`, event, id, event, store.FormatTimestamp(started), jobs[job])
		if err != nil {
			t.Fatal(err)
		}
		admitted, err := db.Instances().Admit(ctx, heartbeat.AdmitRequest{
			InstanceID:    id,
			OccurrenceID:  event,
			Now:           started,
			ManualCheck:   true,
			Scheduled:     true,
			EventIDs:      []string{event},
			MaxConcurrent: 1,
			Day:           localDay,
			TimeZone:      zone,
		})
		if err != nil || !admitted {
			t.Fatalf("admit %s: %v %v", event, admitted, err)
		}
		items := make([]heartbeat.BriefingItem, count)
		for i := range items {
			items[i] = heartbeat.BriefingItem{Title: fmt.Sprintf("Review %d", start+i), State: "pending"}
		}
		raw, err := json.Marshal(
			heartbeat.Briefing{Summary: &agentinstance.CheckSummary{Title: "Review", Body: "Changes"}, Items: items},
		)
		if err != nil {
			t.Fatal(err)
		}
		out := heartbeat.TriageReplyOutcome(
			string(raw),
			heartbeat.CheckDigest{DeliveryMode: heartbeat.CheckModeReportAlways},
			1,
		)
		now := started.Add(2 * time.Minute)
		result, err := db.Instances().
			Finish(ctx, &heartbeat.FinishRequest{InstanceID: id, OccurrenceID: event, Source: "timer",
				Result: out.Result, Reason: out.Reason, Report: out.Report, Now: now, ExpiresAt: now.Add(time.Hour),
				Preferences: heartbeat.Preferences{Timezone: "Asia/Tokyo"}})
		if err != nil || !result.Changed {
			t.Fatalf("finish %s: %+v %v", event, result, err)
		}
		cards, err := db.Instances().ListDayCards(ctx, id, 14)
		if err != nil || len(cards) == 0 || cards[0].Day != localDay || cards[0].TimeZone != zone {
			t.Fatalf("cards = %+v, %v", cards, err)
		}
		return cards[0]
	}
	const zone = "America/Sao_Paulo"
	first := read(0, 0, 20, day, zone)
	if first.Sections[0].Items[0].NewAt.IsZero() {
		t.Fatal("missing new item")
	}
	// A report toast refers to the revision in that report, even after the day card changes.
	receipt := func(reportID string, wantPending int) {
		t.Helper()
		if err := db.MarkNoticeSeen(ctx, "event-delivery-main", "report:"+reportID); err != nil {
			t.Fatal(err)
		}
		rows, err := db.NoticeCandidates(ctx)
		if err != nil || len(rows) != wantPending {
			t.Fatalf("report %s: pending %+v, want %d: %v", reportID, rows, wantPending, err)
		}
	}
	receipt(first.AnchorReportID, 0)
	if _, err := db.Instances().MarkSeen(ctx, id, agentinstance.LocalOperator, first.CheckedAt); err != nil {
		t.Fatal(err)
	}
	equal := read(0, 0, 20, day, zone)
	if equal.Sections[0].Items[0].NewAt.IsZero() {
		t.Fatal("a report receipt or chat visit cleared an unseen card")
	}
	if first.Revision != 1 || equal.Revision != 1 || equal.AnchorReportID != first.AnchorReportID {
		t.Fatal(equal)
	}
	read(0, 20, 20, day, zone)
	receipt(first.AnchorReportID, 1)
	var revisionReport string
	if err := db.DB().QueryRowContext(ctx,
		"SELECT id FROM agent_instance_reports WHERE instance_id=? AND source_key=?", id, "occ:brief-003",
	).Scan(&revisionReport); err != nil {
		t.Fatal(err)
	}
	receipt(revisionReport, 0)
	for i := 2; i < 11; i++ {
		read(0, i*20, 20, day, zone)
	}
	// A card from an older daemon has timestamps but no per-item revisions.
	if _, err := db.DB().ExecContext(ctx,
		`UPDATE agent_instance_day_cards SET sections_json = json_remove(sections_json, '$[0].items[0].new_revision')
		 WHERE instance_id = ? AND day = ?`, id, day); err != nil {
		t.Fatal(err)
	}
	second := read(1, 0, 1, day, zone)
	if second.Revision != 12 || len(second.Sections) != 2 || second.Sections[0].JobID != jobs[0] {
		t.Fatal(second)
	}
	// The reports have the same timestamp. Only the revision separates the two sections.
	checkReceipt := func(sessionID string, revision int64, firstNew, secondNew bool) {
		t.Helper()
		notice := fmt.Sprintf("card:%s:%d", first.AnchorReportID, revision)
		if err := db.MarkNoticeSeen(ctx, sessionID, notice); err != nil {
			t.Fatal(err)
		}
		cards, err := db.Instances().ListDayCards(ctx, id, 1)
		if err != nil || len(cards) != 1 || len(cards[0].Sections) != 2 {
			t.Fatal(cards, err)
		}
		for i, want := range []bool{firstNew, secondNew} {
			if got := !cards[0].Sections[i].Items[0].NewAt.IsZero(); got != want {
				t.Fatalf("receipt %s from %s: section %d new = %v, want %v", notice, sessionID, i, got, want)
			}
		}
	}
	checkReceipt("foreign", 12, true, true)
	checkReceipt("event-delivery-main", 13, true, true)
	checkReceipt("event-delivery-main", 11, false, true)
	checkReceipt("event-delivery-main", 11, false, true)
	items, err := db.Instances().DayCardItems(ctx, id, day, jobs[1])
	if err != nil || len(items) != 1 || items[0].Key == first.Sections[0].Items[0].Key {
		t.Fatal(items, err)
	}
	var notices, held, keys int
	err = db.DB().
		QueryRowContext(ctx, `SELECT sum(counted),sum(decision='held_daily'),
 (SELECT count(*) FROM agent_instance_day_card_keys WHERE instance_id=?)
 FROM agent_notices WHERE instance_id=? AND day='2030-05-01'`, id, id).
		Scan(&notices, &held, &keys)
	if err != nil || notices != 6 || held != 6 || keys != 221 {
		t.Fatalf("notices=%d held=%d keys=%d %v", notices, held, keys, err)
	}
	if err := db.RegisterSession(
		ctx,
		new(store.SessionInfo{
			ID:            "new-main",
			ProfileID:     target.ProfileID,
			WorkspaceID:   target.WorkspaceID,
			AgentName:     target.AgentName,
			Provider:      "claude",
			State:         "active",
			RuntimeStatus: store.SessionRuntimeUnbound,
			CreatedAt:     started,
			UpdatedAt:     started,
		}),
	); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().
		ExecContext(ctx, "UPDATE agent_instances SET main_session_id='new-main' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DB().
		ExecContext(ctx, "DELETE FROM agent_instance_reports WHERE id=?", first.AnchorReportID); err != nil {
		t.Fatal(err)
	}
	path := db.Path()
	if err := db.Close(ctx); err != nil {
		t.Fatal(err)
	}
	db, err = OpenGlobalDB(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	checkReceipt("event-delivery-main", 12, false, true)
	checkReceipt("new-main", 12, false, false)
	for _, index := range []int{0, 219} {
		returned := read(0, index, 1, day, zone)
		if returned.Revision != 12 || returned.AnchorReportID != first.AnchorReportID {
			t.Fatal(returned)
		}
	}
	// IT-009. A held proposal precedes the first briefing of the next day.
	db.SetNoticePolicy(func() int { return 1 }, func(context.Context, string) (*time.Location, error) {
		return time.UTC, nil
	})
	reports := db.InstanceReports()
	reports.now = func() time.Time { return started }
	for _, key := range []string{"first", "held"} {
		report, err := reports.AppendReport(ctx, id, agentinstance.ReportInput{
			SourceKey: "occ:" + key, Kind: "proposal",
			Payload: []byte(fmt.Sprintf(`{"proposals":[{"title":"%s","body":"Review","item_keys":["%s"]}]}`, key, key)),
		})
		if err != nil {
			t.Fatal(err)
		}
		if key == "held" {
			notice, err := db.Instances().Notice(ctx, id, "report:"+report.ID)
			if err != nil || notice.Decision != agentinstance.NoticeHeldDaily {
				t.Fatal(notice, err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(report.Payload, &fields); err != nil || fields["day_card"] != nil ||
				fields["day_card_ref"] != nil {
				t.Fatal(fields, err)
			}
		}
	}
	quiet, err := db.Instances().ListDayCards(ctx, id, 1)
	if err != nil || len(quiet) != 1 || quiet[0].AnchorReportID != "" || quiet[0].Revision != 0 {
		t.Fatal(quiet, err)
	}
	next := read(0, 0, 1, "2030-05-02", "UTC")
	var anchor, snapshot string
	err = db.DB().QueryRowContext(ctx, `SELECT id, json_extract(payload, '$.day_card.anchor_report_id')
 FROM agent_instance_reports WHERE instance_id=? AND source_key=?`, id, fmt.Sprintf("occ:brief-%03d", occurrence)).
		Scan(&anchor, &snapshot)
	if err != nil || anchor != next.AnchorReportID || snapshot != anchor {
		t.Fatal(anchor, snapshot, err)
	}
	if next.Revision != 1 || next.AnchorReportID == first.AnchorReportID {
		t.Fatal(next)
	}
	if _, err := db.InstanceReports().
		SweepTerminalReports(ctx, time.Date(2030, 7, 30, 12, 0, 0, 0, time.Local), 48*time.Hour, 100); err != nil {
		t.Fatal(err)
	}
	cards, err := db.Instances().ListDayCards(ctx, id, 90)
	if err != nil || len(cards) != 1 || cards[0].Day != next.Day {
		t.Fatal(cards, err)
	}
	if err := db.DB().
		QueryRowContext(ctx, "SELECT count(*) FROM agent_instance_day_card_keys WHERE instance_id=?", id).
		Scan(&keys); err != nil ||
		keys != 1 {
		t.Fatal(keys, err)
	}
}

func testDirectNoticeReplay(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	owner := adoptCheckedInstance(t, db, "replay-owner")
	other := adoptCheckedInstance(t, db, "replay-other")
	at := time.Date(2030, 5, 2, 12, 0, 0, 0, time.UTC)
	limit := 1
	db.SetNoticePolicy(func() int { return limit }, nil)
	reserve := func(id, want string) {
		t.Helper()
		notice := notifications.OperatorNotice{NotificationID: id, SessionID: owner.MainSessionID, At: at, Title: id}
		instance, got, err := db.ReserveDirectNotice(ctx, notice)
		if err != nil || instance != owner.ID || got != want {
			t.Fatalf("notice %s: owner=%s decision=%s err=%v", id, instance, got, err)
		}
		notice.SessionID = other.MainSessionID
		if _, _, err := db.ReserveDirectNotice(ctx, notice); !errors.Is(err, agentinstance.ErrScopeMismatch) {
			t.Fatalf("another owner reserved %s: %v", id, err)
		}
	}
	reserve("sent", agentinstance.NoticeSent)
	reserve("sent", agentinstance.NoticeSent)
	reserve("held", agentinstance.NoticeHeldDaily)
	limit = 0
	reserve("held", agentinstance.NoticeHeldDaily)
	cards, err := db.Instances().ListDayCards(ctx, owner.ID, 1)
	if err != nil || len(cards) != 1 || len(cards[0].Sections) != 1 || len(cards[0].Sections[0].Items) != 1 {
		t.Fatal(cards, err)
	}
	pushes, err := db.NoticeCandidates(ctx)
	if err != nil || len(pushes) != 1 || pushes[0].ID != "sent" {
		t.Fatal(pushes, err)
	}
	var total, counted int
	if err := db.DB().QueryRowContext(ctx, "SELECT count(*), sum(counted) FROM agent_notices").
		Scan(&total, &counted); err != nil || total != 2 || counted != 1 {
		t.Fatal(total, counted, err)
	}
}

func testNoticePushProfiles(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	const other = "00000000000000000000000001"
	insertAttentionTestProfile(t, db, other, "second")
	at := time.Date(2030, 5, 2, 12, 0, 0, 0, time.UTC)
	reports := db.InstanceReports()
	reports.now = func() time.Time { return at }
	for _, profile := range []string{store.DefaultProfileID, other} {
		id := "agent-" + profile
		if _, err := db.DB().ExecContext(ctx, `INSERT INTO agent_instances
 (id,profile_id,agent_name,workspace_id,state,created_by_kind,created_by_id,created_at,updated_at)
 VALUES (?,?,'writer','','active','human','operator',?,?)`, id, profile,
			store.FormatTimestamp(at), store.FormatTimestamp(at)); err != nil {
			t.Fatal(err)
		}
		report, err := reports.AppendReport(ctx, id, agentinstance.ReportInput{
			SourceKey: "occ:" + id, Kind: "proposal",
			Payload: []byte(`{"proposals":[{"title":"Review","body":"Review A","item_keys":["one"]}]}`),
		})
		if err != nil {
			t.Fatal(err)
		}
		notice, err := db.Instances().Notice(ctx, id, "report:"+report.ID)
		if err != nil || !notice.Counted || notice.Decision != agentinstance.NoticeSent {
			t.Fatal(notice, err)
		}
	}
	assertPushes := func() {
		t.Helper()
		var total, eligible int
		err := db.DB().QueryRowContext(ctx, "SELECT count(*), sum(profile_id=?) FROM notice_pushes",
			store.DefaultProfileID).Scan(&total, &eligible)
		if err != nil || total != 1 || eligible != 1 {
			t.Fatal(total, eligible, err)
		}
	}
	assertPushes()
	for _, state := range []string{"waiting", "sending", "sent", "canceled"} {
		_, err := db.DB().ExecContext(ctx, `INSERT INTO notice_pushes
 (notice_id,collapse_id,instance_id,profile_id,workspace_id,session_id,kind,title,body,urgent,state,created_at,updated_at)
 VALUES (?,'',?,?,'','','report','','',0,?,?,?)`, state, "agent-"+other, other, state, at.UnixMicro(), at.UnixMicro())
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := reports.SweepTerminalReports(ctx, at.Add(time.Hour), 48*time.Hour, 100); err != nil {
		t.Fatal(err)
	}
	assertPushes()
}

func testNoticeRace(t *testing.T) {
	t.Parallel()
	for _, producer := range []string{"report", "main", "child"} {
		t.Run("Should share the last slot with a "+producer+" without a phone", func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			db := openTestGlobalDB(t)
			owner := adoptCheckedInstance(t, db, "notices")
			id := owner.ID
			repo := db.Instances()
			at := time.Date(2030, 1, 4, 0, 30, 0, 0, time.UTC)
			zone := time.FixedZone("West", -3*3600)
			day := at.In(zone).Format(time.DateOnly)
			repo.now = func() time.Time { return at }
			limit := 1
			db.SetNoticePolicy(
				func() int { return limit },
				func(context.Context, string) (*time.Location, error) { return zone, nil },
			)
			if today, err := repo.CurrentDay(ctx, id); err != nil || today != day || today == at.Format(time.DateOnly) {
				t.Fatalf("agent day = %q, want %q: %v", today, day, err)
			}
			sessionID := owner.MainSessionID
			if producer == "child" {
				sessionID = "child"
				registerSubagentSession(
					t,
					db,
					owner.WorkspaceID,
					sessionID,
					owner.MainSessionID,
					store.SubagentSpawnRole,
					at,
				)
			}
			reports := db.InstanceReports()
			reports.now = func() time.Time { return at.In(zone) }
			input := agentinstance.ReportInput{SourceKey: "occ:second", Kind: "proposal",
				Payload: []byte(`{"proposals":[{"title":"Second","body":"Review B","item_keys":["two"]}]}`)}
			accepted, err := repo.Admit(
				ctx,
				heartbeat.AdmitRequest{InstanceID: id, OccurrenceID: "first", Now: at, ManualCheck: true,
					MaxConcurrent: 1, Day: day, TimeZone: zone.String()},
			)
			if err != nil || !accepted {
				t.Fatal(accepted, err)
			}
			req := heartbeat.FinishRequest{
				InstanceID:   id,
				OccurrenceID: "first",
				Source:       "timer",
				Result:       "reported",
				Reason:       "reported",
				Now:          at,
				ExpiresAt:    at.Add(time.Hour),
				Preferences:  heartbeat.Preferences{Timezone: "Asia/Tokyo"},
				Report: &agentinstance.ReportInput{Kind: "proposal", Payload: []byte(
					`{"proposals":[{"title":"First","body":"Review A","item_keys":["one"]}]}`)},
			}
			var wg sync.WaitGroup
			var firstErr, secondErr error
			gate := make(chan struct{})
			wg.Go(func() { <-gate; _, firstErr = repo.Finish(ctx, &req) })
			wg.Go(func() {
				<-gate
				if producer == "report" {
					_, secondErr = reports.AppendReport(ctx, id, input)
					return
				}
				_, _, secondErr = db.ReserveDirectNotice(ctx, notifications.OperatorNotice{NotificationID: "second",
					SessionID: sessionID, Title: "Second", Body: "Review B", At: at})
			})
			close(gate)
			wg.Wait()
			if firstErr != nil || secondErr != nil {
				t.Fatal(firstErr, secondErr)
			}
			if replay, err := repo.Finish(ctx, &req); err != nil || replay.Changed {
				t.Fatal(replay, err)
			}
			if producer == "report" {
				if _, err := reports.AppendReport(ctx, id, input); err != nil {
					t.Fatal(err)
				}
			}
			var total, sent, held int
			err = db.DB().QueryRowContext(ctx, `SELECT count(*),sum(counted),sum(decision='held_daily')
    FROM agent_notices WHERE instance_id=? AND day=?`, id, day).Scan(&total, &sent, &held)
			if err != nil || total != 2 || sent != 1 || held != 1 {
				t.Fatalf("total=%d sent=%d held=%d %v", total, sent, held, err)
			}
			cards, err := repo.ListDayCards(ctx, id, 1)
			if err != nil || len(cards) != 1 || cards[0].Day != day || cards[0].Revision != 0 ||
				len(cards[0].Sections) != 1 || len(cards[0].Sections[0].Items) != 1 {
				t.Fatal(cards, err)
			}
			notice := notifications.OperatorNotice{
				NotificationID: "extra",
				SessionID:      sessionID,
				At:             at,
				Title:          "Quiet",
			}
			got, decision, err := db.ReserveDirectNotice(ctx, notice)
			if err != nil || got != id || decision != agentinstance.NoticeHeldDaily {
				t.Fatal(got, decision, err)
			}
			cards, err = repo.ListDayCards(ctx, id, 1)
			if err != nil || len(cards) != 1 || len(cards[0].Sections) != 1 || cards[0].Sections[0].Title != "Quiet" {
				t.Fatal(cards, err)
			}
			report, err := reports.AppendReport(
				ctx,
				id,
				agentinstance.ReportInput{SourceKey: "turn:failure", Kind: "failure",
					Payload: []byte(`{"reason":"unattended","detail":"Paused"}`)},
			)
			if err != nil {
				t.Fatal(err)
			}
			failure, err := repo.Notice(ctx, id, "report:"+report.ID)
			if err != nil || failure.Counted || failure.Decision != agentinstance.NoticeSent {
				t.Fatal(failure, err)
			}
			if count, maxDaily, err := repo.NoticeUsage(ctx, id); err != nil || count != 1 || maxDaily != 1 {
				t.Fatal(count, maxDaily, err)
			}
			zone = time.UTC
			if count, _, err := repo.NoticeUsage(ctx, id); err != nil || count != 0 {
				t.Fatal(count, err)
			}
			limit = 0
			for _, key := range []string{"unlimited1", "unlimited2"} {
				notice.NotificationID = key
				if _, result, err := db.ReserveDirectNotice(
					ctx,
					notice,
				); err != nil ||
					result != agentinstance.NoticeSent {
					t.Fatal(result, err)
				}
			}
			if count, maxDaily, err := repo.NoticeUsage(ctx, id); err != nil || count != 2 || maxDaily != 0 {
				t.Fatal(count, maxDaily, err)
			}
			if _, err := reports.SweepTerminalReports(ctx, at.AddDate(0, 0, 91), 48*time.Hour, 100); err != nil {
				t.Fatal(err)
			}
			if err := db.DB().QueryRowContext(ctx, "SELECT count(*) FROM agent_notices WHERE instance_id=?", id).
				Scan(&total); err != nil || total != 0 {
				t.Fatal(total, err)
			}
		})
	}
}

func testIgnoredWait(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	db := openTestGlobalDB(t)
	owner := adoptCheckedInstance(t, db, "pace")
	repo := db.Instances()
	after, err := repo.IgnoreAfter(ctx, owner.ID)
	if err != nil || after.UnixMicro() != owner.CreatedAt.UnixMicro() {
		t.Fatal(after, owner.CreatedAt, err)
	}
	now := owner.CreatedAt.Add(time.Second)
	repo.now = func() time.Time { return now }
	reports := db.InstanceReports()
	reports.now = repo.now
	appendProposal := func(key string) agentinstance.Report {
		t.Helper()
		row, err := reports.AppendReport(
			ctx,
			owner.ID,
			agentinstance.ReportInput{
				SourceKey: "occ:" + key,
				Kind:      "proposal",
				Payload: []byte(
					`{"proposals":[{"title":"Mail","kind":"mail","body":"Check mail","item_keys":["mail"]}]}`,
				),
			},
		)
		if err != nil {
			t.Fatal(err)
		}
		return row
	}
	read := func() agentinstance.ProposalKind {
		t.Helper()
		list, err := repo.ProposalKinds(ctx, owner.ID)
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		return list[0]
	}
	first := appendProposal("first")
	appendProposal("unseen")
	now = now.Add(25 * time.Hour)
	if list, err := repo.ProposalKinds(ctx, owner.ID); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	see := func(id string) {
		t.Helper()
		if err := repo.SeeProposals(ctx, owner.ID, []agentinstance.ProposalRef{{ReportID: id}}); err != nil {
			t.Fatal(err)
		}
	}
	see(first.ID)
	now = now.Truncate(time.Microsecond).Add(24*time.Hour - time.Microsecond)
	if k := read(); k.Ignored != 0 || k.HeldUntil != nil {
		t.Fatal(k)
	}
	now = now.Add(time.Microsecond)
	k := read()
	if k.Ignored != 1 || k.HoldReason != "ignored" || k.HeldUntil == nil ||
		!k.HeldUntil.Equal(now.Add(12*time.Hour)) || k.Holds(first.CreatedAt) {
		t.Fatal(k)
	}
	next := appendProposal("next")
	n, err := repo.Notice(ctx, owner.ID, "report:"+next.ID)
	if err != nil || n.Counted || n.Decision != agentinstance.NoticeHeldKind {
		t.Fatal(n, err)
	}
	if err := repo.ReleaseProposalKind(ctx, owner.ID, "mail"); err != nil {
		t.Fatal(err)
	}
	if k := read(); k.HeldUntil != nil || k.Ignored != 0 {
		t.Fatal(k)
	}
	now = now.Add(time.Minute)
	see(next.ID)
	now = now.Add(24 * time.Hour)
	if k := read(); k.Ignored != 1 || k.HeldUntil == nil {
		t.Fatal(k)
	}
	if _, err := repo.PickProposal(ctx, agentinstance.PickRequest{InstanceID: owner.ID, ReportID: next.ID,
		Actor: "operator", QueueCap: 10}); err != nil {
		t.Fatal(err)
	}
	if k := read(); k.Ignored != 0 || k.HeldUntil != nil {
		t.Fatal(k)
	}
	var count int
	if err := db.DB().
		QueryRowContext(ctx, `SELECT count(*) FROM agent_proposal_outcomes WHERE instance_id=?`, owner.ID).
		Scan(&count); err != nil ||
		count != 3 {
		t.Fatal(count, err)
	}
}
