package cli

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/api/contract"
)

type moveCommandClient struct {
	DaemonClient
	capture      *contract.ComputerMoveCapture
	refusal      *contract.ComputerMoveRefusal
	terminal     *contract.ComputerMoveRefusal
	phase        string
	writers      *contract.ComputerMoveWritersPayload
	confirmation contract.ConfirmComputerMoveRequest
	dismissed    string
	request      contract.StartComputerMoveRequest
}

func (c *moveCommandClient) PreflightComputerMove(
	context.Context,
	contract.StartComputerMoveRequest,
) (contract.ComputerMovePreflightResponse, error) {
	return contract.ComputerMovePreflightResponse{
		Eligible:   c.refusal == nil,
		Refusal:    c.refusal,
		SourceName: "MacBook",
		Capture:    c.capture,
		Targets: []contract.ComputerMovePreflightTarget{
			{ComputerName: "Target", Profile: &contract.ComputerMoveProfile{ID: "profile_work"}},
		},
		Writers: []contract.ComputerMoveWriterPayload{{ID: "proc_1", Name: "dev server"}},
	}, nil
}

func (c *moveCommandClient) StartComputerMove(
	_ context.Context,
	input contract.StartComputerMoveRequest,
) (contract.StartComputerMoveResponse, error) {
	c.request = input
	return contract.StartComputerMoveResponse{MoveID: "mv_fixture", Phase: "freezing"}, nil
}
func (c *moveCommandClient) GetComputerMove(context.Context, string) (contract.ComputerMoveStatusResponse, error) {
	var reason string
	if c.writers != nil {
		reason = "writers_changed"
	}
	return contract.ComputerMoveStatusResponse{MoveID: "mv_fixture", Phase: c.phase, Attempt: 1, Error: c.terminal,
		PendingReason: reason, Writers: c.writers}, nil
}

// UT-090. The CLI maps admission, completion and cancellation to distinct exits.
func TestSessionMoveToComputerCommand(t *testing.T) {
	for _, tc := range []struct {
		name, phase         string
		noWait              bool
		preflight, terminal *contract.ComputerMoveRefusal
		exit                int
	}{
		{name: "Should return the moved result", phase: "moved"},
		{name: "Should return acceptance without polling", phase: "freezing", noWait: true},
		{name: "Should use exit two for a preflight refusal", preflight: &contract.ComputerMoveRefusal{Code: "move_target_unavailable"}, exit: 2},
		{name: "Should use exit one when a started move fails", phase: "aborted", terminal: &contract.ComputerMoveRefusal{Code: "move_timeout"}, exit: 1},
		{name: "Should use exit three when a started move is canceled", phase: "aborted", terminal: &contract.ComputerMoveRefusal{Code: "move_aborted"}, exit: 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &moveCommandClient{phase: tc.phase, refusal: tc.preflight, terminal: tc.terminal}
			args := []string{
				"session",
				"move-to-computer",
				"sess_source",
				"--computer",
				"source",
				"--to",
				"cmp_target",
				"--yes",
				"--json",
			}
			if tc.noWait {
				args = append(args, "--no-wait")
			}
			out, _, err := executeRootCommand(t, newTestDeps(t, client), args...)
			if tc.exit != 0 {
				if err == nil || cliExitCodeForError(err) != tc.exit ||
					(client.request.IdempotencyKey == "") != (tc.preflight != nil) {
					t.Fatalf("refused command: %v, request %+v", err, client.request)
				}
				return
			}
			var result contract.ComputerMoveStatusResponse
			if err != nil || json.Unmarshal([]byte(out), &result) != nil || result.MoveID != "mv_fixture" ||
				result.Phase != tc.phase {
				t.Fatalf("move result %s, %v", out, err)
			}
			if client.request.Source.Computer != "source" || client.request.Target.Computer != "cmp_target" ||
				client.request.Target.Profile != "profile_work" ||
				len(
					client.request.ConfirmedWriters,
				) != 1 || client.request.ConfirmedWriters[0] != "proc_1" || client.request.IdempotencyKey == "" {
				t.Fatalf("admitted request = %+v", client.request)
			}
		})
	}
}

func TestSessionMoveLanguage(t *testing.T) {
	t.Run("Should accept Portuguese confirmation and display the ignored file size", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		client := &moveCommandClient{capture: &contract.ComputerMoveCapture{
			IgnoredEntries: 1, IgnoredBytes: 1536, IgnoredBytesPartial: true,
		}}
		out, prompt, err := executeRootCommandWithInput(t, newTestDeps(t, client), "sim\n",
			"session", "move-to-computer", "sess_source", "--to", "Target", "--no-wait")
		if err != nil || !strings.Contains(prompt, "1 item ignorado (pelo menos 1,5 KB) em MacBook") ||
			!strings.Contains(prompt, "[s/N]") || !strings.Contains(out, "mv_fixture  suspendendo") {
			t.Fatalf("move = %q, %q, %v", out, prompt, err)
		}
		if client.request.Target.Computer != "Target" {
			t.Fatalf("move target = %q", client.request.Target.Computer)
		}
	})
	t.Run("Should preserve English JSON progress and raw phase values", func(t *testing.T) {
		t.Setenv("COMPOZY_LANG", cliPortuguese)
		client := &moveCommandClient{capture: &contract.ComputerMoveCapture{IgnoredEntries: 1, IgnoredBytes: 1536}}
		out, prompt, err := executeRootCommand(t, newTestDeps(t, client), "session", "move-to-computer",
			"sess_source", "--to", "Target", "--no-wait", "--yes", "--json")
		var result contract.StartComputerMoveResponse
		if err != nil || json.Unmarshal([]byte(out), &result) != nil || result.Phase != "freezing" ||
			!strings.Contains(prompt, "1 ignored items (1.5 KB)") {
			t.Fatalf("JSON move = %q, %q, %v", out, prompt, err)
		}
	})
}

func TestSessionMoveWarnsBeforeDeletingIgnoredItems(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		size    string
		partial bool
	}{
		{size: "312 MB"},
		{size: "at least 312 MB", partial: true},
	} {
		t.Run(tc.size, func(t *testing.T) {
			t.Parallel()
			client := &moveCommandClient{capture: &contract.ComputerMoveCapture{
				IgnoredEntries: 4, IgnoredBytes: 312 << 20, IgnoredBytesPartial: tc.partial,
			}}
			_, stderr, err := executeRootCommand(t, newTestDeps(t, client),
				"session", "move-to-computer", "sess_source", "--to", "Target", "--yes", "--no-wait")
			want := "4 ignored items (" + tc.size + ") in the worktree on MacBook are deleted when the worktree is removed."
			if err != nil || !strings.Contains(stderr, want) {
				t.Fatalf("confirmation = %q, %v, want %q", stderr, err, want)
			}
		})
	}
}

func (c *moveCommandClient) ListComputerMoves(ctx context.Context, _ bool) (contract.ComputerMoveListResponse, error) {
	move, err := c.GetComputerMove(ctx, "mv_fixture")
	return contract.ComputerMoveListResponse{Moves: []contract.ComputerMoveStatusResponse{move}}, err
}

func (*moveCommandClient) CancelComputerMove(context.Context, string) (contract.CancelComputerMoveResponse, error) {
	return contract.CancelComputerMoveResponse{Phase: "aborted"}, nil
}

func TestSessionMoveToComputerSubcommands(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"Should read a move", []string{"status", "mv_fixture"}, "move_id"},
		{"Should list open moves", []string{"list", "--open"}, "moves"},
		{"Should return the abort phase", []string{"cancel", "mv_fixture"}, "phase"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			client := &moveCommandClient{phase: "exporting"}
			args := append([]string{"session", "move-to-computer", "--json"}, tc.args...)
			out, _, err := executeRootCommand(t, newTestDeps(t, client), args...)
			var object map[string]any
			if err != nil || json.Unmarshal([]byte(out), &object) != nil || object[tc.want] == nil {
				t.Fatalf("command output %s, %v, want %s", out, err, tc.want)
			}
		})
	}
}

func (c *moveCommandClient) ConfirmComputerMove(
	_ context.Context,
	id string,
	request contract.ConfirmComputerMoveRequest,
) (contract.ComputerMoveStatusResponse, error) {
	c.confirmation = request
	return contract.ComputerMoveStatusResponse{MoveID: id, Phase: "freezing"}, nil
}

func (c *moveCommandClient) DismissComputerMove(
	_ context.Context,
	id string,
	_ contract.DismissComputerMoveRequest,
) (contract.DismissComputerMoveResponse, error) {
	c.dismissed = id
	return contract.DismissComputerMoveResponse{Status: "dismissed"}, nil
}

// UT-094. The two commands use the local controller and print their response records.
func TestPendingComputerMoveCommands(t *testing.T) {
	t.Run("Should submit the displayed writer revision and return the move", func(t *testing.T) {
		t.Parallel()
		client := &moveCommandClient{phase: "pending", writers: &contract.ComputerMoveWritersPayload{
			Revision: 2, Current: []contract.ComputerMoveWriterPayload{{ID: "proc_fixture", Name: "dev server"}},
		}}
		out, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"session",
			"move-to-computer",
			"confirm",
			"mv_fixture",
			"--yes",
			"--json",
		)
		var result contract.ComputerMoveStatusResponse
		if err != nil || json.Unmarshal([]byte(out), &result) != nil || result.Phase != "freezing" ||
			client.confirmation.WritersRevision != 2 || len(client.confirmation.ConfirmedWriters) != 1 ||
			client.confirmation.ConfirmedWriters[0] != "proc_fixture" {
			t.Fatalf("confirmation = %+v, output %s, error %v", client.confirmation, out, err)
		}
	})
	t.Run("Should dismiss by proposal id and return the dismissal", func(t *testing.T) {
		t.Parallel()
		client := &moveCommandClient{}
		out, _, err := executeRootCommand(
			t,
			newTestDeps(t, client),
			"session",
			"move-to-computer",
			"dismiss",
			"mvr_fixture",
			"--json",
		)
		var result contract.DismissComputerMoveResponse
		if err != nil || json.Unmarshal([]byte(out), &result) != nil || result.Status != "dismissed" ||
			client.dismissed != "mvr_fixture" {
			t.Fatalf("dismissed %q, output %s, error %v", client.dismissed, out, err)
		}
	})
}
