package verdict

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/session"
)

type fakeManager struct {
	events     chan acp.AgentEvent
	calls      []string
	cause      session.StopCause
	createErr  error
	promptErr  error
	stopErr    error
	archiveErr error
}

func (m *fakeManager) Create(_ context.Context, opts *session.CreateOpts) (*session.Session, error) {
	m.calls = append(m.calls, "create")
	return &session.Session{ID: "verdict-1", WorkspaceID: opts.Workspace}, m.createErr
}

func (m *fakeManager) PromptWithOpts(
	_ context.Context,
	_ string,
	opts session.PromptOpts,
) (<-chan acp.AgentEvent, error) {
	m.calls = append(m.calls, "prompt")
	if opts.TurnSource != session.TurnSourceUser {
		return nil, errors.New("unexpected turn source")
	}
	return m.events, m.promptErr
}
func (m *fakeManager) CancelPrompt(context.Context, string) (session.PromptCancelResult, error) {
	m.calls = append(m.calls, "cancel")
	return session.PromptCancelResult{}, nil
}
func (m *fakeManager) StopWithCause(ctx context.Context, _ string, cause session.StopCause, _ string) error {
	m.calls = append(m.calls, "stop")
	m.cause = cause
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return m.stopErr
}
func (m *fakeManager) Archive(ctx context.Context, workspace, id string) (*session.Info, error) {
	m.calls = append(m.calls, "archive")
	if ctx.Err() != nil || workspace != "ws" || id != "verdict-1" {
		return nil, errors.New("invalid cleanup")
	}
	return &session.Info{}, m.archiveErr
}
func events(values ...acp.AgentEvent) chan acp.AgentEvent {
	ch := make(chan acp.AgentEvent, len(values))
	for _, v := range values {
		ch <- v
	}
	close(ch)
	return ch
}
func TestRunnerLifecycle(t *testing.T) {
	t.Parallel()
	t.Run("success collects text and last usage then archives", func(t *testing.T) {
		t.Parallel()
		m := &fakeManager{
			events: events(
				acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "a"},
				acp.AgentEvent{
					Type:  acp.EventTypeAgentMessage,
					Text:  "b",
					Usage: &acp.TokenUsage{TotalTokens: new(int64(4))},
				},
			),
		}
		got, err := (Runner{Sessions: m}).Run(
			t.Context(),
			&Request{Create: session.CreateOpts{Workspace: "ws"}, ArchiveOnTeardown: true},
		)
		if err != nil || got.Text != "ab" || got.TokensUsed != 4 || !got.TokensReported {
			t.Fatalf("result = %+v, error = %v", got, err)
		}
		if !reflect.DeepEqual(m.calls, []string{"create", "prompt", "stop", "archive"}) ||
			m.cause != session.CauseCompleted {
			t.Fatalf("calls = %v, cause = %v", m.calls, m.cause)
		}
	})
	t.Run("a caller that keeps its stopped record is not archived", func(t *testing.T) {
		t.Parallel()
		m := &fakeManager{
			events: events(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "a"}),
		}
		got, err := (Runner{Sessions: m}).Run(t.Context(), &Request{Create: session.CreateOpts{Workspace: "ws"}})
		if err != nil || got.Text != "a" {
			t.Fatalf("result = %+v, error = %v", got, err)
		}
		if !reflect.DeepEqual(m.calls, []string{"create", "prompt", "stop"}) {
			t.Fatalf("calls = %v, want no archive", m.calls)
		}
	})
	t.Run("budget cancels and preserves marked partial text", func(t *testing.T) {
		t.Parallel()
		m := &fakeManager{
			events: events(
				acp.AgentEvent{
					Type:  acp.EventTypeAgentMessage,
					Text:  "partial",
					Usage: &acp.TokenUsage{TotalTokens: new(int64(5))},
				},
			),
		}
		got, err := (Runner{Sessions: m}).Run(
			t.Context(),
			&Request{Create: session.CreateOpts{Workspace: "ws"}, TokenLimit: 4, ArchiveOnTeardown: true},
		)
		if err != nil || got.Status != "budget_exceeded" || got.StopReason != "budget" ||
			got.Text != "partial" {
			t.Fatalf("result = %+v, error = %v", got, err)
		}
		if m.cause != session.CauseFailed ||
			!reflect.DeepEqual(m.calls, []string{"create", "prompt", "cancel", "stop", "archive"}) {
			t.Fatalf("calls = %v", m.calls)
		}
	})
	t.Run("budget applies at the exact ceiling", func(t *testing.T) {
		t.Parallel()
		m := &fakeManager{events: events(acp.AgentEvent{
			Usage: &acp.TokenUsage{TotalTokens: new(int64(4))},
		})}
		got, err := (Runner{Sessions: m}).Run(
			t.Context(),
			&Request{Create: session.CreateOpts{Workspace: "ws"}, TokenLimit: 4, ArchiveOnTeardown: true},
		)
		if err != nil || got.Status != StatusBudgetExceeded {
			t.Fatalf("result = %+v, error = %v", got, err)
		}
	})
	for _, tc := range []struct {
		name     string
		terminal error
		cause    session.StopCause
	}{
		{"cancellation", context.Canceled, session.CauseUserRequested}, {"timeout", context.DeadlineExceeded, session.CauseTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := &fakeManager{events: make(chan acp.AgentEvent)}
			ctx := t.Context()
			if errors.Is(tc.terminal, context.DeadlineExceeded) {
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
			} else {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			got, err := (Runner{Sessions: m}).Run(
				ctx,
				&Request{Create: session.CreateOpts{Workspace: "ws"}, ArchiveOnTeardown: true},
			)
			if !errors.Is(err, tc.terminal) || got.CleanupErr != nil || m.cause != tc.cause {
				t.Fatalf("result = %+v, error = %v, cause = %v", got, err, m.cause)
			}
			if !reflect.DeepEqual(m.calls, []string{"create", "prompt", "stop", "archive"}) {
				t.Fatalf("calls = %v", m.calls)
			}
		})
	}
	t.Run("already stopped still archives", func(t *testing.T) {
		t.Parallel()
		m := &fakeManager{events: events(), stopErr: session.ErrSessionNotActive}
		_, err := (Runner{Sessions: m}).Run(
			t.Context(),
			&Request{Create: session.CreateOpts{Workspace: "ws"}, ArchiveOnTeardown: true},
		)
		if err != nil || !reflect.DeepEqual(m.calls, []string{"create", "prompt", "stop", "archive"}) {
			t.Fatalf("error = %v, calls = %v", err, m.calls)
		}
	})
	t.Run("cleanup errors degrade the result without losing text", func(t *testing.T) {
		t.Parallel()
		stopErr, archiveErr := errors.New("stop"), errors.New("archive")
		m := &fakeManager{
			events:     events(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "verdict"}),
			stopErr:    stopErr,
			archiveErr: archiveErr,
		}
		got, err := (Runner{Sessions: m}).Run(
			t.Context(),
			&Request{Create: session.CreateOpts{Workspace: "ws"}, ArchiveOnTeardown: true},
		)
		if err != nil {
			t.Fatalf("error = %v, want nil with degraded status", err)
		}
		if got.Text != "verdict" || got.Status != StatusCompletedDegraded ||
			!errors.Is(got.StopErr, stopErr) || !errors.Is(got.ArchiveErr, archiveErr) {
			t.Fatalf("result = %+v", got)
		}
	})
}

func TestRunnerFailures(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		event   acp.AgentEvent
		wantErr string
	}{
		{"error event", acp.AgentEvent{Type: acp.EventTypeError, Error: "provider failed"}, "provider failed"},
		{
			"unsuccessful done",
			acp.AgentEvent{Type: acp.EventTypeDone, PromptStopReason: acp.PromptStopReasonMaxTokens},
			"max_tokens",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := &fakeManager{
				events: events(acp.AgentEvent{Type: acp.EventTypeAgentMessage, Text: "partial"}, tc.event),
			}
			got, err := (Runner{Sessions: m}).Run(
				t.Context(),
				&Request{Create: session.CreateOpts{Workspace: "ws"}, ArchiveOnTeardown: true},
			)
			if err == nil || got.Status == "completed" || got.Text != "" ||
				m.cause != session.CauseFailed || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("result = %+v, error = %v, cause = %v", got, err, m.cause)
			}
		})
	}
	for _, operation := range []string{"create", "bind", "prompt", "stop", "archive"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			sentinel := errors.New("sentinel")
			m := &fakeManager{events: events()}
			req := Request{Create: session.CreateOpts{Workspace: "ws"}, ArchiveOnTeardown: true}
			switch operation {
			case "create":
				m.createErr = sentinel
			case "bind":
				req.OnCreated = func(string) error { return sentinel }
			case "prompt":
				m.promptErr = sentinel
			case "stop":
				m.stopErr = sentinel
			case "archive":
				m.archiveErr = sentinel
			}
			got, err := (Runner{Sessions: m}).Run(t.Context(), &req)
			switch operation {
			case "stop":
				if err != nil || !errors.Is(got.StopErr, sentinel) ||
					got.Status != StatusCompletedDegraded {
					t.Fatalf("result = %+v, error = %v", got, err)
				}
			case "archive":
				if err != nil || !errors.Is(got.ArchiveErr, sentinel) ||
					got.Status != StatusCompletedDegraded {
					t.Fatalf("result = %+v, error = %v", got, err)
				}
			default:
				if !errors.Is(err, sentinel) || !strings.Contains(err.Error(), operation) {
					t.Fatalf("error = %v", err)
				}
			}
		})
	}
}
