package sessionmove

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/worktree"
)

func TestMovePolicyUnsupportedMessageNamesBlockingPath(t *testing.T) {
	t.Parallel()

	err := &session.MoveError{
		Code:  "move_policy_unsupported",
		Cause: &session.MovePolicyPathError{Path: "/home/alice/secret-extra"},
	}
	got := moveMessage("move_policy_unsupported", err)
	if !strings.Contains(got, "/home/alice/secret-extra") {
		t.Fatalf("message %q must name the blocking directory", got)
	}
	if !strings.Contains(got, "Register the matching workspace directory") {
		t.Fatalf("message %q must keep the actionable guidance", got)
	}
}

func TestMovePolicyUnsupportedMessageFallsBackWithoutPath(t *testing.T) {
	t.Parallel()

	got := moveMessage("move_policy_unsupported", errors.New("move_policy_unsupported"))
	if strings.Contains(got, "Blocking directory") {
		t.Fatalf("generic refusal must not invent a path: %q", got)
	}
}

func TestMovePolicyRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cause error
		hint  string
	}{
		{session.ErrMovePolicyChanged, "permissions changed"},
		{session.ErrMoveAttachmentsUnavailable, "Attachment storage"},
	} {
		t.Run("Should identify the recovery action when "+tc.cause.Error(), func(t *testing.T) {
			t.Parallel()
			failure := Failure(&session.MoveError{Code: "move_policy_unsupported", Cause: tc.cause})
			if failure.Code != "move_policy_unsupported" || !strings.Contains(failure.Message, tc.hint) {
				t.Fatalf("unexpected refusal: %+v", failure)
			}
		})
	}
}

func TestMoveSourceRecovery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		err   error
		code  string
		hints []string
	}{
		{
			"Should name the Git command and the setting of a local time limit",
			fmt.Errorf("estimate: %w", &worktree.ErrMoveGitTimeout{Command: "rev-list", Cause: context.DeadlineExceeded}),
			"move_timeout", []string{"rev-list", "session.move.phase_timeout"},
		},
		{
			"Should tell how to continue after an open merge", worktree.ErrMoveOperationInProgress,
			"move_operation_in_progress", []string{"Finish or abort the merge"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			failure := Failure(tc.err)
			if failure.Code != tc.code {
				t.Fatalf("Failure() code = %q, want %q", failure.Code, tc.code)
			}
			for _, hint := range tc.hints {
				if !strings.Contains(failure.Message, hint) {
					t.Fatalf("Failure() message = %q, want %q in it", failure.Message, hint)
				}
			}
		})
	}
}
