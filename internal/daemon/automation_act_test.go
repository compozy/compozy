package daemon

import (
	"context"
	"errors"
	"testing"

	"github.com/compozy/compozy/internal/automation"
	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestActChildLimits(t *testing.T) {
	t.Parallel()
	const unlimited = workspaceaccess.Unrestricted
	t.Run("Should follow the current level only for the exact author instance", func(t *testing.T) {
		t.Parallel()
		job := automation.Job{AuthoredBy: "agent", AuthorLevel: "approve-edits"}
		job.SetAuthorEvidence("author", "")
		main := &session.Info{InstanceID: "author", EffectivePermissions: "auto", EffectiveWorkspaceAccess: unlimited}
		if limits, err := actChildLimits(job, main); err != nil || limits != nil {
			t.Fatalf("own schedule limits=%+v err=%v", limits, err)
		}
		main.InstanceID = "other"
		if limits, err := actChildLimits(
			job,
			main,
		); err != nil || limits == nil || limits.Level != job.AuthorLevel ||
			limits.WorkspaceAccess != "" {
			t.Fatalf("other schedule limits=%+v err=%v", limits, err)
		}
	})
	for _, tc := range []struct{ name, author, level, grant, wantLevel, wantGrant string }{
		{"Should keep an operator schedule in the main session", "operator", "", "", "", ""},
		{"Should restrict a package to its workspace", "package", "", "", "auto", ""},
		{"Should restrict a local config without a grant", "config", "", "", "auto", ""},
		{"Should keep equal authority in the main session", "agent", "auto", unlimited, "", ""},
		{"Should lower the level for equal reach", "agent", "approve-edits", unlimited, "approve-edits", unlimited},
		{"Should restrict reach for equal levels", "agent", "auto", "", "auto", ""},
		{"Should keep the lower main level with less author reach", "agent", "approve-all", "", "auto", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			main := &session.Info{EffectivePermissions: "auto", EffectiveWorkspaceAccess: unlimited}
			limits, err := actChildLimits(
				automation.Job{AuthoredBy: tc.author, AuthorLevel: tc.level, GrantCeiling: tc.grant},
				main,
			)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantLevel == "" {
				if limits != nil {
					t.Fatalf("unexpected child limits: %+v", limits)
				}
			} else if limits == nil || limits.Level != tc.wantLevel || limits.WorkspaceAccess != tc.wantGrant {
				t.Fatalf("child limits: %+v", limits)
			}
			if main.EffectivePermissions != "auto" || main.EffectiveWorkspaceAccess != unlimited {
				t.Fatal("main authority changed")
			}
		})
	}
}

type actBootRecovery struct {
	automationRuntime
	attempts int
}

func (r *actBootRecovery) RecoverActRuns(context.Context) error {
	r.attempts++
	if r.attempts == 1 {
		return errors.New("temporary receipt read failure")
	}
	return nil
}

func TestActBootRecovery(t *testing.T) {
	t.Parallel()
	t.Run("Should allow maintenance retries only after session recovery succeeds", func(t *testing.T) {
		t.Parallel()
		ctx := t.Context()
		recovery := &actBootRecovery{}
		state := &bootState{automation: recovery, logger: discardLogger()}
		if err := resumeBootSessionsAndEnableWakes(ctx, state, nil, nil); err != nil {
			t.Fatal(err)
		}
		if err := state.recoverActRuns(ctx); err != nil || recovery.attempts != 0 {
			t.Fatalf("maintenance ran before session recovery: attempts=%d error=%v", recovery.attempts, err)
		}
		if err := resumeBootSessionsAndEnableWakes(ctx, state, session.NewCheckpointResumeFilter(), nil); err != nil {
			t.Fatalf("one unreadable receipt stopped boot: %v", err)
		}
		if recovery.attempts != 1 {
			t.Fatalf("boot attempts=%d", recovery.attempts)
		}
		if err := state.recoverActRuns(ctx); err != nil || recovery.attempts != 2 {
			t.Fatalf("maintenance attempts=%d error=%v", recovery.attempts, err)
		}
	})
}
