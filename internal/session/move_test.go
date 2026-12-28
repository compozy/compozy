package session

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	"github.com/compozy/compozy/internal/attachments"
	"github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/fileutil"
	"github.com/compozy/compozy/internal/remoteproto"
	"github.com/compozy/compozy/internal/session/inputqueue"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/transcript"
	"github.com/compozy/compozy/internal/worktree"
)

const moveTestID = "mv_00000000000000000000000001"

type moveTestWorktrees struct {
	estimateErr error
	historyErr  error
	rebundle    func(worktree.MoveCapture, []string) (worktree.MoveCapture, error)
	MoveWorktrees
	capture func(context.Context, worktree.CaptureOptions) (worktree.MoveCapture, error)
}

func (w moveTestWorktrees) CheckMoveHistory(context.Context, worktree.Worktree, []string) error {
	return w.historyErr
}

func (w moveTestWorktrees) EstimateMove(
	context.Context,
	worktree.Worktree,
	int64,
	[]string,
) (worktree.MoveEstimate, error) {
	return worktree.MoveEstimate{Branch: "topic"}, w.estimateErr
}
func (w moveTestWorktrees) MoveOrigin(context.Context, string) (string, error) {
	return "https://github.com/acme/project.git", nil
}

func (w moveTestWorktrees) CountMoveIgnored(
	context.Context,
	worktree.Worktree,
	[]string,
) (*worktree.IgnoredMoveInventory, error) {
	return nil, nil
}

func (w moveTestWorktrees) CaptureForMove(
	ctx context.Context,
	_ worktree.Worktree,
	opts worktree.CaptureOptions,
) (worktree.MoveCapture, error) {
	return w.capture(ctx, opts)
}

func (w moveTestWorktrees) RebundleForMove(
	_ context.Context,
	_ worktree.Worktree,
	capture worktree.MoveCapture,
	known []string,
) (worktree.MoveCapture, error) {
	return w.rebundle(capture, known)
}

func (w moveTestWorktrees) DropMoveSnapshot(context.Context, worktree.Worktree, worktree.MoveCapture) error {
	return nil
}
func moveTestCrypto(t *testing.T, m *Manager) (ed25519.PrivateKey, remoteproto.JWK, string) {
	t.Helper()
	key := ed25519.NewKeyFromSeed(bytes.Repeat([]byte{42}, ed25519.SeedSize))
	public, err := remoteproto.NewPublicJWK(key.Public())
	requireMoveOK(t, err)
	kid, err := public.Thumbprint()
	requireMoveOK(t, err)
	m.SetMoveDecisionCrypto(func(_ context.Context, decision remoteproto.SignedDecision) (string, error) {
		return remoteproto.SignMoveDecision(key, decision)
	}, remoteproto.VerifyMoveDecision)
	return key, public, kid
}

func newMoveTestSource(t *testing.T, options ...Option) (*harness, *Session, *MoveService, MoveAdmitInput) {
	t.Helper()
	db := openManagerInputQueueStore(t)
	h := newHarness(t, append([]Option{WithSessionCatalog(db), WithSessionInputQueueStore(db)}, options...)...)
	registerManagerInputQueueWorkspace(t, db, h)
	source := createSession(t, h)
	_, _, kid := moveTestCrypto(t, h.manager)
	service := NewMoveService(h.manager, db, moveTestWorktrees{}, config.DefaultSessionMoveConfig(), MoveEnvironment{
		SourceKeyID:        func(context.Context, MoveIdentity, string) (string, error) { return kid, nil },
		SourceWorkspace:    func(context.Context, *Info) (string, error) { return h.workspace, nil },
		HasActiveExecution: func(context.Context, string) (bool, error) { return false, nil },
		HasActiveGoal:      func(context.Context, *Info) (bool, error) { return false, nil },
		ListWriters:        func(context.Context, *Info) ([]MoveWriter, error) { return nil, nil },
		ListMonitors:       func(context.Context, string) ([]MoveMonitor, error) { return nil, nil },
		CancelMonitors:     func(string) {},
	})
	t.Cleanup(func() {
		if err := h.manager.WaitForPromptDrains(context.WithoutCancel(t.Context())); err != nil {
			t.Errorf("wait for move work: %v", err)
		}
	})
	inspection, err := service.Inspect(t.Context(), source.ID, "")
	requireMoveOK(t, err)
	policyDigest, err := MovePolicyDigest(inspection.Session)
	requireMoveOK(t, err)
	return h, source, service, MoveAdmitInput{
		MoveID: moveTestID, AccountID: "account", Grant: MoveGrant{Local: true},
		Source: MoveIdentity{MoveComputer: MoveComputer{ComputerID: "source", Name: "MacBook"}, SessionID: source.ID},
		Admission: MoveAdmission{
			Protocol: remoteproto.SessionMoveProtocol, Target: MoveTarget{
				MoveComputer: MoveComputer{ComputerID: "target", Name: "devbox"},
				ProfileID:    store.DefaultProfileID, WorkspaceID: h.workspaceID, WorkspacePath: h.workspace,
			}, TargetBranch: "topic", PolicyDigest: policyDigest, ContinuationPrompt: "Continue.",
			Runtime: inspection.Session.Runtime, SetupAllowanceMS: (30 * time.Minute).Milliseconds(),
		},
	}
}

func completedMoveSource(t *testing.T, service *MoveService, phase string) store.SessionMove {
	t.Helper()
	// The freeze task can persist an abort before it resumes the provider.
	// Wait for the owner to finish instead of polling the intermediate state.
	budget := service.options.WriterStopTimeout + testutil.Scaled(t, defaultLifecycleTimeout)
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	defer cancel()
	requireMoveOK(t, service.manager.WaitForPromptDrains(ctx))
	row, err := service.Journal(t.Context(), moveTestID)
	requireMoveOK(t, err)
	if row.Phase != phase || row.RuntimeResume == store.MovePending {
		t.Fatalf("expected settled move in %s: phase=%q pending=%q resume=%q code=%q message=%q",
			phase, row.Phase, row.PendingReason, row.RuntimeResume, row.ErrorCode, row.ErrorMessage)
	}
	return row
}

func TestSessionMoveSource(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should immediately admit an idle source and fence launches before stopping and capturing",
		func(t *testing.T) {
			t.Parallel()
			h, source, service, input := newMoveTestSource(t)
			writers := []MoveWriter{{Kind: "terminal", ID: "term-1", Name: "dev server"}}
			input.Admission.ConfirmedWriters = writers
			var calls []string
			service.env.ListWriters = func(ctx context.Context, _ *Info) ([]MoveWriter, error) {
				move, found, err := service.journal.SessionMove(ctx, moveTestID)
				if err != nil {
					return nil, err
				}
				if found {
					if move.Phase != store.MoveFreezing {
						return nil, fmt.Errorf("writer comparison happened in %s", move.Phase)
					}
					if _, unlock, err := h.manager.GuardSessionMoveWriter(ctx, source.ID); err == nil {
						unlock()
						return nil, errors.New("writer launch remained open")
					} else if !errors.Is(err, ErrSessionMoveInProgress) {
						return nil, err
					}
					calls = append(calls, "fence", "compare")
				}
				return writers, nil
			}
			service.env.StopWriter = func(ctx context.Context, _ *Info, writer MoveWriter) error {
				info, err := h.manager.Status(ctx, source.ID)
				if err != nil {
					return err
				}
				if info.State != StateStopped || info.StopReason != store.StopSessionMove || writer.ID != "term-1" {
					return fmt.Errorf(
						"unexpected provider stop or writer: %s %s %s",
						info.State,
						info.StopReason,
						writer.ID,
					)
				}
				calls = append(calls, "provider", "writer")
				return nil
			}
			captured := make(chan struct{})
			service.worktrees = moveTestWorktrees{
				capture: func(_ context.Context, opts worktree.CaptureOptions) (worktree.MoveCapture, error) {
					calls = append(calls, "capture")
					close(captured)
					data := []byte("bundle")
					err := fileutil.AtomicWriteFile(opts.BundlePath, data, 0o600)
					part := describeMovePart("bundle", data)
					return worktree.MoveCapture{
						MoveID:       opts.MoveID,
						Branch:       "topic",
						BundlePath:   opts.BundlePath,
						BundleSHA256: part.SHA256,
						BundleBytes:  part.Bytes,
					}, err
				},
			}
			row, err := service.Admit(t.Context(), input)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MoveFreezing, row.Phase)
			requireMoveEqual(t, remoteproto.SessionMoveProtocol, row.Protocol)
			requireMoveEqual(t, `"local"`, row.GrantJSON)
			if row.RequestFingerprint == "" {
				t.Fatal("admission fingerprint is empty")
			}
			requireMoveContains(t, row.AdmittedJSON, "dev server")
			testutil.Receive(t, "provider stops and capture starts", 5*time.Second, captured)
			completedMoveSource(t, service, store.MoveExporting)
			requireMoveEqual(t, []string{"fence", "compare", "provider", "writer", "capture"}, calls)
			replay, err := service.Admit(t.Context(), input)
			requireMoveOK(t, err)
			requireMoveEqual(t, row.RequestFingerprint, replay.RequestFingerprint)
			input.Admission.ContinuationPrompt = "Different."
			_, err = service.Admit(t.Context(), input)
			requireMoveError(t, err, ErrMoveConflict)
		},
	)

	t.Run("Should abort before capture if a child terminal leaves another process running", func(t *testing.T) {
		t.Parallel()
		_, _, service, input := newMoveTestSource(t)
		terminal := MoveWriter{Kind: "terminal", ID: "term-1", OwnerSessionID: "child", PID: 17}
		input.Admission.ConfirmedWriters = []MoveWriter{terminal}
		var stopped atomic.Bool
		service.env.ListWriters = func(context.Context, *Info) ([]MoveWriter, error) {
			if stopped.Load() {
				return []MoveWriter{{Kind: "process", ID: "19", OwnerSessionID: "child", PID: 19}}, nil
			}
			return []MoveWriter{terminal}, nil
		}
		service.env.StopWriter = func(_ context.Context, _ *Info, writer MoveWriter) error {
			if writer != terminal || stopped.Swap(true) {
				return errors.New("unexpected writer stop")
			}
			return nil
		}
		_, err := service.Admit(t.Context(), input)
		requireMoveOK(t, err)
		row := completedMoveSource(t, service, store.MoveAborted)
		requireMoveEqual(t, moveWritersChangedCode, row.ErrorCode)
		requireMoveEqual(t, "resumed", row.RuntimeResume)
	})

	t.Run("Should name the time limit when the copy uses all of it", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
		var elapsed atomic.Int64
		_, _, service, input := newMoveTestSource(
			t,
			WithNow(func() time.Time { return start.Add(time.Duration(elapsed.Load())) }),
		)
		service.worktrees = moveTestWorktrees{
			capture: func(context.Context, worktree.CaptureOptions) (worktree.MoveCapture, error) {
				elapsed.Store(int64(service.options.PhaseTimeout))
				return worktree.MoveCapture{}, &worktree.ErrMoveGitTimeout{
					Command: "bundle",
					Cause:   context.DeadlineExceeded,
				}
			},
		}
		_, err := service.Admit(t.Context(), input)
		requireMoveOK(t, err)
		row := completedMoveSource(t, service, store.MoveAborted)
		requireMoveEqual(t, "move_timeout", row.ErrorCode)
		requireMoveContains(t, row.ErrorMessage, "session.move.phase_timeout")
		requireMoveContains(t, row.ErrorMessage, "git bundle")
	})

	t.Run("Should record stopped writers and resume after an oversized bundle", func(t *testing.T) {
		t.Parallel()
		_, _, service, input := newMoveTestSource(t)
		writer := MoveWriter{Kind: "process", ID: "own-process", Name: "dev server"}
		input.Admission.ConfirmedWriters = []MoveWriter{writer}
		service.env.ListWriters = func(context.Context, *Info) ([]MoveWriter, error) { return []MoveWriter{writer}, nil }
		service.env.StopWriter = func(context.Context, *Info, MoveWriter) error { return nil }
		service.worktrees = moveTestWorktrees{
			capture: func(_ context.Context, opts worktree.CaptureOptions) (worktree.MoveCapture, error) {
				return worktree.MoveCapture{}, &worktree.ErrMoveBundleTooLarge{
					Size:  opts.MaxBundleBytes + 1,
					Limit: opts.MaxBundleBytes,
				}
			},
		}
		_, err := service.Admit(t.Context(), input)
		requireMoveOK(t, err)
		row := completedMoveSource(t, service, store.MoveAborted)
		requireMoveEqual(t, "move_bundle_too_large", row.ErrorCode)
		requireMoveEqual(t, "resumed", row.RuntimeResume)
		var details moveWriters
		requireMoveOK(t, json.Unmarshal([]byte(row.WritersJSON), &details))
		requireMoveEqual(t, []MoveWriter{writer}, details.Stopped)
	})

	t.Run("Should abort at the writer stop deadline and report the writers that stopped", func(t *testing.T) {
		t.Parallel()
		_, _, service, input := newMoveTestSource(t)
		service.options.WriterStopTimeout = 7 * time.Second
		writers := []MoveWriter{
			{Kind: "process", ID: "stop", Name: "worker"},
			{Kind: "process", ID: "hang", Name: "dev server"},
			{Kind: "process", ID: "untouched", Name: "watcher"},
		}
		input.Admission.ConfirmedWriters = writers
		service.env.ListWriters = func(context.Context, *Info) ([]MoveWriter, error) { return writers, nil }
		observed := make(chan time.Duration, len(writers))
		var stopCalls atomic.Int64
		service.env.StopWriter = func(ctx context.Context, _ *Info, writer MoveWriter) error {
			stopCalls.Add(1)
			deadline, found := ctx.Deadline()
			if !found {
				return errors.New("writer stop has no deadline")
			}
			if writer.ID == "hang" {
				observed <- time.Until(deadline)
				return context.DeadlineExceeded
			}
			return nil
		}
		_, err := service.Admit(t.Context(), input)
		requireMoveOK(t, err)
		row := completedMoveSource(t, service, store.MoveAborted)
		requireMoveEqual(t, "move_writer_stop_failed", row.ErrorCode)
		requireMoveEqual(t, "resumed", row.RuntimeResume)
		requireMoveContains(t, row.ErrorMessage, "dev server")
		snapshot, _, err := decodeMoveSource(&row)
		requireMoveOK(t, err)
		requireMoveEqual(t, true, snapshot.AbortSettled)
		requireMoveEqual(t, int64(2), stopCalls.Load())
		select {
		case budget := <-observed:
			if budget <= 0 || budget > service.options.WriterStopTimeout {
				t.Fatalf(
					"writer stop budget = %v, want positive and at most %v",
					budget,
					service.options.WriterStopTimeout,
				)
			}
		default:
			t.Fatal("the hanging writer never received the stop deadline")
		}
		var result moveWriters
		requireMoveOK(t, json.Unmarshal([]byte(row.WritersJSON), &result))
		requireMoveEqual(t, writers[:1], result.Stopped)
	})

	t.Run("Should refuse a changed writer list before stopping anything", func(t *testing.T) {
		t.Parallel()
		h, source, service, input := newMoveTestSource(t)
		service.env.ListWriters = func(context.Context, *Info) ([]MoveWriter, error) {
			return []MoveWriter{{ID: "new"}}, nil
		}
		_, err := service.Admit(t.Context(), input)
		changed, ok := errors.AsType[*ErrMoveWritersChanged](err)
		if !ok {
			t.Fatalf("got %v, want changed writers", err)
		}
		requireMoveEqual(t, []MoveWriter{{ID: "new"}}, changed.Current)
		_, err = service.Journal(t.Context(), moveTestID)
		requireMoveError(t, err, ErrMoveNotFound)
		info, err := h.manager.Status(t.Context(), source.ID)
		requireMoveOK(t, err)
		requireMoveEqual(t, StateActive, info.State)
	})
}

func TestSessionMoveConversation(t *testing.T) {
	t.Parallel()
	for _, kind := range []store.LineageKind{store.LineageKindContinue, store.LineageKindFork} {
		t.Run("Should export the inherited range and its attachment from a "+string(kind), func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			fs := newMoveTestAttachmentStore(t)
			h := newDeriveHarness(t, func(*globaldb.GlobalDB) Option { return WithAttachmentOpener(fs) })
			source := h.newDeriveSource(t)
			content := []byte("The original notes")
			ref, err := fs.Put(ctx, attachments.PutRequest{
				WorkspaceID: h.workspaceID, SessionID: source.ID, Name: "notes.txt", Data: content,
			})
			requireMoveOK(t, err)
			sent, err := h.manager.SendPrompt(ctx, source.ID, SendPromptOpts{
				Message: "Read the notes", MessageID: "msg_move_files", IdempotencyKey: "idem_move_files",
				Attachments: []AttachmentMeta{promptAttachmentMeta(t, ref.ID, ref.Name, ref.MIMEType, content)},
			})
			requireMoveOK(t, err)
			collectEvents(t, sent.Events)
			output := strings.TrimSpace(strings.Repeat("long tool output ", 200))
			for _, event := range []acp.AgentEvent{
				{Type: acp.EventTypeUserMessage, Text: "Run the tool"},
				{Type: acp.EventTypeToolCall, ToolCallID: "call", Title: "Bash"},
				{
					Type: acp.EventTypeToolResult, ToolCallID: "call",
					Raw: []byte(`{"status":"completed","rawOutput":"` + output + `"}`),
				},
				{Type: acp.EventTypeDone},
			} {
				event.TurnID, event.Timestamp = "turn-tool", time.Now().UTC()
				requireMoveOK(t, h.manager.recordEvent(ctx, source, event))
			}
			var derived DeriveResult
			if kind == store.LineageKindContinue {
				derived, err = h.manager.ContinueSession(ctx, h.continueOpts(source, "derive-before-moving"))
			} else {
				derived, err = h.manager.ForkSession(ctx, h.forkOpts(source, "derive-before-moving"))
			}
			requireMoveOK(t, err)
			h.promptSource(t, source.ID, "Parent work after the cut")
			h.promptSource(t, derived.ChildSessionID, "Child work before moving")
			service := NewMoveService(
				h.manager,
				h.db,
				nil,
				config.DefaultSessionMoveConfig(),
				MoveEnvironment{Attachments: fs},
			)
			row := &store.SessionMove{
				MoveID:      moveTestID,
				SessionID:   derived.ChildSessionID,
				WorkspaceID: h.workspaceID,
				Generation:  1,
			}
			requireMoveOK(t, os.MkdirAll(service.moveDirectory(row), 0o700))
			parts, err := service.exportMoveTranscript(ctx, row)
			requireMoveOK(t, err)
			requireMoveEqual(t, 2, len(parts))
			requireMoveEqual(t, "attachment/"+ref.ID, parts[1].Name)
			requireMoveEqual(t, ref.SHA256, parts[1].SHA256)
			data, err := os.ReadFile(filepath.Join(service.moveDirectory(row), "transcript"))
			requireMoveOK(t, err)
			var copied movedTranscript
			requireMoveOK(t, json.Unmarshal(data, &copied))
			var messages []string
			for _, entry := range copied.Items {
				for _, part := range entry.Message.Parts {
					if entry.Message.Role == transcript.UIRoleUser && part.Type == "text" {
						messages = append(messages, part.Text)
					}
				}
			}
			requireMoveEqual(
				t,
				[]string{
					"Start the migration", "Now run the tests", "Read the notes", "Run the tool",
					"Child work before moving",
				},
				messages,
			)
			requireMoveContains(t, string(data), output)
		})
	}
	// Invariant: a re-move exports attachments installed under an arrived predecessor's local ID.
	t.Run("Should re-export an arrived attachment after replacing the agent", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		f := newMoveTargetFixture(t)
		setDeriveAgentB(t, f.h, deriveRoutes(f.h, deriveRouteOneCommand))
		f.s.env.Attachments = newMoveTestAttachmentStore(t)
		content := []byte("Notes from the first computer")
		attachmentID := fmt.Sprintf("att_%x", sha256.Sum256(content))
		entry := moveTestText("first-hop-message", transcript.UIRoleUser, "Read the notes")
		entry.Message.Parts = append(entry.Message.Parts, transcript.UIMessagePart{
			Type: transcript.UIMessagePartTypeFile, URL: attachments.AttachmentURIPrefix + attachmentID,
			Filename: "notes.txt", MediaType: "text/plain",
		})
		copied := movedTranscript{
			Items: []transcript.Entry{entry}, ChainRoot: f.manifest.ChainRoot, Generation: f.manifest.Generation,
		}
		_, err := fitMovedTranscript(&copied, f.s.options.MaxTranscriptBytes)
		requireMoveOK(t, err)
		copied.Attachments[0].Copied = true
		data, err := json.Marshal(copied)
		requireMoveOK(t, err)
		attachment := describeMovePart("attachment/"+attachmentID, content)
		attachment.FileName = "notes.txt"
		f.manifest.Parts[1] = describeMovePart("transcript", data)
		f.manifest.Parts = append(f.manifest.Parts, attachment)
		receipt, err := f.s.Prepare(
			ctx,
			&f.manifest,
			"controller",
			func(ctx context.Context, part MovePart) (io.ReadCloser, error) {
				switch part.Name {
				case "transcript":
					return io.NopCloser(bytes.NewReader(data)), nil
				case attachment.Name:
					return io.NopCloser(bytes.NewReader(content)), nil
				default:
					return f.open(ctx, part)
				}
			},
		)
		requireMoveOK(t, err)
		_, err = f.s.Activate(ctx, receipt.MoveID, f.commit(t, receipt), "controller")
		requireMoveOK(t, err)
		requireMoveOK(t, f.h.manager.WaitForPromptDrains(ctx))
		replacement, err := f.h.manager.ContinueSession(ctx, ContinueSessionOpts{
			SourceSessionID: receipt.SessionID, WorkspaceID: f.h.workspaceID, AgentName: "b",
			ReplaceSource: true, IdempotencyKey: "replace-arrived-agent",
		})
		requireMoveOK(t, err)
		row := &store.SessionMove{
			MoveID: "mv_00000000000000000000000002", SessionID: replacement.ChildSessionID,
			WorkspaceID: f.h.workspaceID, Generation: 1,
		}
		dir := f.s.moveDirectory(row)
		requireMoveOK(t, os.MkdirAll(dir, 0o700))
		parts, err := f.s.exportMoveTranscript(ctx, row)
		requireMoveOK(t, err)
		requireMoveEqual(t, 2, len(parts))
		requireMoveEqual(t, attachment, parts[1])
		got, err := os.ReadFile(filepath.Join(dir, "attachment", attachmentID))
		requireMoveOK(t, err)
		requireMoveEqual(t, content, got)
	})
	t.Run("Should retain the first user entry and the newest entries within the transcript cap", func(t *testing.T) {
		t.Parallel()
		copied := movedTranscript{Items: []transcript.Entry{
			moveTestText("first", "user", "First request"),
			moveTestText("old", "assistant", strings.Repeat("x", 1200)),
			moveTestText("last", "assistant", "Last answer"),
		}}
		data, err := fitMovedTranscript(&copied, 800)
		requireMoveOK(t, err)
		if len(data) > 800 {
			t.Fatalf("transcript is %d bytes", len(data))
		}
		requireMoveEqual(t, 1, copied.OmittedCount)
		requireMoveEqual(t, "first", copied.Items[0].Message.ID)
		requireMoveEqual(t, "last", copied.Items[1].Message.ID)
	})

	t.Run(
		"Should keep the largest recent suffix when the first user entry exceeds the copy budget",
		func(t *testing.T) {
			t.Parallel()
			const budget = 64 << 10
			followup := moveTestText("followup", "user", "Follow-up request")
			answer := moveTestText("answer", "assistant", "Recent answer")
			copied := movedTranscript{OmittedCount: 2, Items: []transcript.Entry{
				moveTestText("first", "user", strings.Repeat("x", budget)),
				moveTestText("older", "assistant", strings.Repeat("y", budget)),
				followup,
				answer,
			}}
			data, err := fitMovedTranscript(&copied, budget)
			requireMoveOK(t, err)
			if len(data) > budget {
				t.Fatalf("transcript is %d bytes, want at most %d", len(data), budget)
			}
			var payload movedTranscript
			requireMoveOK(t, json.Unmarshal(data, &payload))
			followup.Sequence, followup.StartSequence = 1, 1
			answer.Sequence, answer.StartSequence = 2, 2
			requireMoveEqual(t, []transcript.Entry{followup, answer}, payload.Items)
			requireMoveEqual(t, 4, payload.OmittedCount)
		},
	)

	t.Run("Should render bounded replay without referencing the foreign session ID", func(t *testing.T) {
		t.Parallel()
		manager := &Manager{now: time.Now}
		copied := movedTranscript{Items: []transcript.Entry{moveTestText("one", "user", strings.Repeat("x", 140000))}}
		ic, err := manager.importMoveReplay(copied, &MoveManifest{Source: MoveIdentity{
			MoveComputer: MoveComputer{Name: "MacBook"}, SessionID: "foreign-session",
		}}, replayBudget{MaxBytes: 131072, MaxMessageBytes: 32768, PinFirstUser: true})
		requireMoveOK(t, err)
		if ic.Bytes > 131072 {
			t.Fatalf("replay is %d bytes", ic.Bytes)
		}
		framed := renderResumeReplay("local", ic, ic.MessagesJSON, true, true)
		requireMoveContains(t, framed, "earlier conversation on MacBook")
		if strings.Contains(framed, "foreign-session") {
			t.Fatal("replay contains the foreign session ID")
		}
	})

	t.Run("Should read a frozen transcript from the local session directory", func(t *testing.T) {
		t.Parallel()
		h, source, _ := newMoveGateFixture(t, store.MoveRoleTarget, store.MoveActive, false)
		path := store.SessionMetaFile(source.SessionDir())
		meta, err := store.ReadSessionMeta(path)
		requireMoveOK(t, err)
		meta.Lineage = store.NormalizeSessionLineage(meta.ID, meta.Lineage)
		meta.Lineage.Kind = store.LineageKindMove
		requireMoveOK(t, store.WriteSessionMeta(path, &meta))
		copied := movedTranscript{Items: []transcript.Entry{moveTestText("old", "user", "Offline")}, Generation: 1}
		data, err := json.Marshal(copied)
		requireMoveOK(t, err)
		requireMoveOK(t, os.WriteFile(filepath.Join(source.SessionDir(), movedTranscriptFile), data, 0o600))
		page, _, err := h.manager.InheritedTranscript(t.Context(), source.Info(), transcript.PageQuery{Limit: 1})
		requireMoveOK(t, err)
		requireMoveEqual(t, "old", page.Entries[0].Message.ID)
	})

	t.Run("Should read an image of the copied conversation", func(t *testing.T) {
		t.Parallel()
		h, source, _ := newMoveGateFixture(t, store.MoveRoleTarget, store.MoveActive, false)
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte("screenshot-bytes")))
		read := func() (transcript.ToolImage, bool) {
			t.Helper()
			image, found, err := h.manager.TranscriptToolImage(t.Context(), source.ID, "call", digest)
			requireMoveOK(t, err)
			return image, found
		}
		if _, found := read(); found {
			t.Fatal("found an image before the session had a copied conversation")
		}
		path := store.SessionMetaFile(source.SessionDir())
		meta, err := store.ReadSessionMeta(path)
		requireMoveOK(t, err)
		meta.Lineage = store.NormalizeSessionLineage(meta.ID, meta.Lineage)
		meta.Lineage.Kind = store.LineageKindMove
		requireMoveOK(t, store.WriteSessionMeta(path, &meta))
		entry := moveTestText("old", "assistant", "Look")
		entry.Message.Parts = append(entry.Message.Parts, transcript.UIMessagePart{
			Type: "tool-Read", ToolCallID: "call",
			Output: []byte(`{"raw":{"data":"c2NyZWVuc2hvdC1ieXRlcw==","mimeType":"image/avif"}}`),
		})
		data, err := json.Marshal(movedTranscript{Items: []transcript.Entry{entry}, Generation: 1})
		requireMoveOK(t, err)
		requireMoveOK(t, os.WriteFile(filepath.Join(source.SessionDir(), movedTranscriptFile), data, 0o600))
		if image, found := read(); !found || string(image.Data) != "screenshot-bytes" {
			t.Fatalf("copied image = %+v, %t", image, found)
		}
	})
}

func newMoveTestAttachmentStore(t *testing.T) *attachments.FilesystemAttachmentStore {
	t.Helper()
	fs, err := attachments.OpenFilesystemAttachmentStore(t.Context(), attachments.FilesystemStoreConfig{
		Root:      t.TempDir(),
		Retention: attachments.AttachmentRetention{MaxCount: 10, MaxBytes: 1 << 20, MaxAge: time.Hour},
		Limits:    attachments.StoreLimits{MaxFileBytes: 1 << 20, AllowedMIME: []string{"text/plain"}},
	})
	requireMoveOK(t, err)
	return fs
}

func moveTestText(id, role, content string) transcript.Entry {
	return transcript.Entry{
		Message: transcript.UIMessage{
			ID:    id,
			Role:  role,
			Parts: []transcript.UIMessagePart{{Type: "text", Text: content}},
		},
	}
}

func TestSessionMoveTargetValidation(t *testing.T) {
	t.Parallel()
	t.Run("Should reject changed part bytes of the same length before import", func(t *testing.T) {
		t.Parallel()
		part := describeMovePart("bundle", []byte("original"))
		err := stageMovePart(t.Context(), func(context.Context, MovePart) (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader("tampered")), nil
		}, t.TempDir(), part)
		requireMoveError(t, err, ErrMoveConflict)
	})
	t.Run("Should distinguish directory outage from a replaced signing key", func(t *testing.T) {
		t.Parallel()
		_, jwk, kid := moveTestCrypto(t, &Manager{})
		service := &MoveService{env: MoveEnvironment{
			AccountComputer: func(_ context.Context, id remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
				return remoteproto.AccountComputer{ID: id, AccountID: "account", SigningJWK: &jwk, SigningKID: kid}, nil
			},
		}}
		key, err := service.readMoveKey(t.Context(), "source", "account", kid)
		requireMoveOK(t, err)
		requireMoveEqual(t, jwk, key)
		_, err = service.readMoveKey(t.Context(), "source", "account", "replaced")
		requireMoveError(t, err, ErrMoveSourceKeyInvalid)
		service.env.AccountComputer = func(context.Context, remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
			return remoteproto.AccountComputer{}, errors.New("offline")
		}
		_, err = service.readMoveKey(t.Context(), "source", "account", kid)
		requireMoveError(t, err, ErrMoveSourceKeyUnavailable)
	})
}

func TestSessionMoveNotice(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, dialog, card, prompt, origin string }{
		{"Should prefer the operator's message", "operator", "agent", "operator", "dialog"},
		{"Should use the proposal message", "", "agent", "agent", "card"},
		{"Should use the default message", "", "", "Continue where you left off on MacBook. Check the moved changes first.", "default"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			prompt, origin := ResolveMoveContinuation(tc.dialog, tc.card, "MacBook")
			requireMoveEqual(t, tc.prompt, prompt)
			requireMoveEqual(t, tc.origin, origin)
		})
	}
	t.Run("Should describe the new environment and monitor outcomes", func(t *testing.T) {
		t.Parallel()
		var recreated atomic.Int64
		// Every MoveService has a manager. Its logger records why a monitor was not recreated.
		service := &MoveService{manager: &Manager{logger: slog.New(slog.DiscardHandler)}, env: MoveEnvironment{
			RecreatePRMonitor: func(_ context.Context, session, move string, watch MoveMonitor) error {
				if session != "target-session" || move != moveTestID || watch.Repository != "acme/project" ||
					watch.Number != 123 {
					return errors.New("unexpected PR")
				}
				recreated.Add(1)
				return nil
			},
		}}
		manifest := MoveManifest{
			Source: MoveIdentity{MoveComputer: MoveComputer{Name: "MacBook"}},
			Target: MoveTarget{MoveComputer: MoveComputer{Name: "devbox"}},
			Git: MoveGit{
				Branch:          "topic",
				TargetBranch:    "topic-moved-1234",
				UnpushedCommits: 2,
				Staged:          1,
				Unstaged:        3,
			},
			Session: MoveSessionSummary{
				Runtime: MoveRuntime{Model: "new", RequestedModel: "old", Fallback: true},
			},
			Monitors: []MoveMonitor{
				{Kind: "pull_request", Repository: "acme/project", Number: 123},
				{Kind: "timer", Summary: "Lunch"},
			},
			ContinuationPrompt: "Continue.",
		}
		row := &store.SessionMove{MoveID: moveTestID, SessionID: "target-session"}
		resources := &moveTargetResources{CheckoutPath: "/project", SetupError: "failed"}
		monitors := service.recreateMoveMonitors(t.Context(), row, &manifest, resources)
		requireMoveEqual(t, int64(1), recreated.Load())
		requireMoveContains(t, monitors[0], "Watching PR #123")
		prompt := formatMoveArrival(&manifest, resources, monitors)
		for _, fragment := range []string{"MacBook to devbox", "/project", "topic-moved-1234", "2 unpushed commits", "1 staged", "3 unstaged",
			"Ignored files such as .env were not copied", "Setup failed on devbox", "Model old", "Lunch", "Continue."} {
			requireMoveContains(t, prompt, fragment)
		}
		if !strings.HasPrefix(prompt, "<compozy-environment-change>") {
			t.Fatal("environment notice is missing")
		}
		service.env.RecreatePRMonitor = func(context.Context, string, string, MoveMonitor) error { return errors.New("offline") }
		requireMoveEqual(
			t,
			"Couldn't watch PR #123 on devbox.",
			service.recreateMoveMonitors(t.Context(), row, &manifest, &moveTargetResources{})[0],
		)
	})
}

func requireMoveOK(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func requireMoveEqual(t *testing.T, want, got any) {
	t.Helper()
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func requireMoveError(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func requireMoveContains(t *testing.T, got, fragment string) {
	t.Helper()
	if !strings.Contains(got, fragment) {
		t.Fatalf("%q does not contain %q", got, fragment)
	}
}

func TestSessionMoveDeadline(t *testing.T) {
	t.Parallel()
	t.Run("Should extend only one current-attempt setup signal and abort expired sources", func(t *testing.T) {
		t.Parallel()
		start := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
		var elapsed atomic.Int64
		h, source, service, input := newMoveTestSource(
			t,
			WithNow(func() time.Time { return start.Add(time.Duration(elapsed.Load())) }),
		)
		snapshot, err := moveJSONText(moveSourceSnapshot{AccountID: input.AccountID})
		requireMoveOK(t, err)
		admitted, err := moveJSONText(input.Admission)
		requireMoveOK(t, err)
		row := store.SessionMove{
			MoveID: moveTestID, Role: store.MoveRoleSource, SessionID: source.ID,
			Phase: store.MoveExporting, Attempt: 2, Protocol: remoteproto.SessionMoveProtocol, Generation: 1,
			SourceComputerID: "source", SourceSessionID: source.ID, TargetComputerID: "target",
			CreatedAt: start, UpdatedAt: start, PhaseEnteredAt: start, DeadlineAt: start.Add(10 * time.Minute),
			SetupAllowanceMS: input.Admission.SetupAllowanceMS, SnapshotJSON: snapshot, AdmittedJSON: admitted,
		}
		requireMoveOK(t, service.journal.InsertSessionMove(t.Context(), &row))
		elapsed.Store(int64(5 * time.Minute))
		requireMoveOK(t, service.Progress(t.Context(), moveTestID, "controller", "heartbeat", 2))
		heartbeat, err := service.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, row.DeadlineAt, heartbeat.DeadlineAt)
		requireMoveOK(t, service.Progress(t.Context(), moveTestID, "controller", "setup_running", 2))
		elapsed.Store(int64(40 * time.Minute))
		requireMoveOK(t, service.Progress(t.Context(), moveTestID, "controller", "setup_running", 2))
		requireMoveOK(t, service.Progress(t.Context(), moveTestID, "controller", "setup_running", 1))
		extended, err := service.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, start.Add(45*time.Minute), extended.DeadlineAt)
		elapsed.Store(int64(45 * time.Minute))
		requireMoveOK(t, service.reconcile(t.Context(), false, false))
		after, err := service.Journal(t.Context(), moveTestID)
		requireMoveOK(t, err)
		requireMoveEqual(t, store.MoveAborted, after.Phase)
		requireMoveEqual(t, "move_timeout", after.ErrorCode)
		_, release, err := h.manager.GuardSessionMoveWrite(t.Context(), source.ID)
		requireMoveOK(t, err)
		release()
	})
}

func TestSessionMoveBootOwner(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, phase, resume string
		gated, stopped      bool
	}{
		{"Should defer freezing wakes", store.MoveFreezing, "", true, false},
		{"Should defer exporting wakes", store.MoveExporting, "", true, false},
		{"Should defer wakes during abort resume", store.MoveAborted, "pending", true, false},
		{"Should keep failed resume stopped", store.MoveAborted, "failed", false, true},
		{"Should keep committed sources stopped", store.MoveCommitted, "", false, true},
		{"Should keep moved sources stopped", store.MoveMoved, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, target, db := newMoveGateFixture(t, store.MoveRoleSource, tc.phase, false)
			row, found, err := db.SessionMove(t.Context(), "mv_fixture")
			requireMoveOK(t, err)
			requireMoveEqual(t, true, found)
			row.RuntimeResume = tc.resume
			prior := row.UpdatedAt
			row.UpdatedAt = prior.Add(time.Nanosecond)
			requireMoveOK(t, db.UpdateSessionMove(t.Context(), &row, prior, false))
			err = h.manager.resumeMonitorOwnerBinding(
				t.Context(),
				target.ID,
				store.SessionRestartCheckpoint{},
				resumeForMonitor,
			)
			if tc.gated {
				requireMoveError(t, err, ErrSessionMoveInProgress)
			}
			if tc.stopped {
				requireMoveError(t, err, ErrMonitorOwnerStopped)
			}
		})
	}
}

func TestSessionMoveKeyRetirement(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should sign aborts for undecided moves before retiring the key and preserve prior commits",
		func(t *testing.T) {
			t.Parallel()
			h, source, service, input := newMoveTestSource(t)
			key, jwk, kid := moveTestCrypto(t, h.manager)
			ctx := t.Context()
			target := newMoveTargetFixture(t)
			target.manifest.Source = input.Source
			target.manifest.ChainRoot = input.Source
			// Prepare validates the copied transcript's chain root. Only the source identity
			// changes in this fixture, so keep the manifest and transcript bound together.
			copied, err := json.Marshal(movedTranscript{Generation: 1, ChainRoot: input.Source})
			requireMoveOK(t, err)
			target.manifest.Parts[1] = describeMovePart("transcript", copied)
			open := target.open
			target.open = func(ctx context.Context, part MovePart) (io.ReadCloser, error) {
				if part.Name == "transcript" {
					return io.NopCloser(bytes.NewReader(copied)), nil
				}
				return open(ctx, part)
			}
			receipt, err := target.s.Prepare(ctx, &target.manifest, "controller", target.open)
			requireMoveOK(t, err)
			prepared, err := target.h.manager.Status(ctx, receipt.SessionID)
			requireMoveOK(t, err)
			const pendingID = "mv_00000000000000000000000002"
			const committedID = "mv_00000000000000000000000003"
			pending := createSession(t, h)
			committed := createSession(t, h)
			commitToken, err := remoteproto.SignMoveDecision(key, remoteproto.SignedDecision{
				Protocol:              remoteproto.SessionMoveProtocol,
				Decision:              "commit",
				MoveID:                committedID,
				AccountID:             input.AccountID,
				Generation:            1,
				Attempt:               1,
				ManifestDigest:        "committed-manifest",
				PreparedReceiptDigest: "committed-receipt",
				Kid:                   kid,
				Source:                remoteproto.MoveDecisionSource{ComputerID: "source", SessionID: committed.ID},
				Target:                remoteproto.MoveDecisionTarget{ComputerID: "target"},
				IssuedAt:              h.manager.now().Unix(),
			})
			requireMoveOK(t, err)
			admitted, err := moveJSONText(input.Admission)
			requireMoveOK(t, err)
			snapshot, err := moveJSONText(moveSourceSnapshot{AccountID: input.AccountID})
			requireMoveOK(t, err)
			for _, row := range []store.SessionMove{
				{MoveID: pendingID, SessionID: pending.ID, Phase: store.MovePending},
				{MoveID: moveTestID, SessionID: source.ID, Phase: store.MoveExporting, Attempt: 1, PayloadDigest: receipt.ManifestDigest},
				{MoveID: committedID, SessionID: committed.ID, Phase: store.MoveCommitted, DecisionToken: commitToken, Attempt: 1},
			} {
				row.Role, row.Protocol, row.Generation = store.MoveRoleSource, remoteproto.SessionMoveProtocol, 1
				row.SourceComputerID, row.SourceSessionID, row.TargetComputerID = "source", row.SessionID, "target"
				row.SnapshotJSON, row.AdmittedJSON = snapshot, admitted
				requireMoveOK(t, service.journal.InsertSessionMove(ctx, &row))
			}
			var abortToken string
			requireMoveOK(t, service.RetireSourceKey(ctx, "source", func() error {
				for _, id := range []string{pendingID, moveTestID} {
					row, err := service.Journal(ctx, id)
					if err != nil {
						return err
					}
					decision, err := remoteproto.VerifyMoveDecision(row.DecisionToken, jwk)
					if err != nil {
						return err
					}
					if row.ErrorCode != "move_source_unlinked" || row.Phase != store.MoveAborted ||
						decision.Decision != "abort" ||
						decision.MoveID != id {
						return fmt.Errorf("source key retired before %s had a durable abort", id)
					}
					if id == moveTestID {
						abortToken = row.DecisionToken
					}
				}
				return nil
			}))
			row, err := service.Journal(ctx, committedID)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MoveCommitted, row.Phase)
			requireMoveEqual(t, commitToken, row.DecisionToken)
			target.s.env.AccountComputer = func(context.Context, remoteproto.ComputerID) (remoteproto.AccountComputer, error) {
				t.Error("prepared target consulted Cloud for the retired source key")
				return remoteproto.AccountComputer{}, ErrMoveSourceKeyInvalid
			}
			requireMoveOK(
				t,
				target.s.Abort(
					ctx,
					moveTestID,
					abortToken,
					"controller",
					target.manifest.Target.ComputerID,
					input.AccountID,
				),
			)
			row, err = target.s.Journal(ctx, moveTestID)
			requireMoveOK(t, err)
			requireMoveEqual(t, store.MoveAborted, row.Phase)
			requireMoveEqual(t, "", row.SessionID)
			checkout, err := target.db.Worktrees.Get(ctx, prepared.WorkspaceID, prepared.WorktreeID)
			requireMoveOK(t, err)
			requireMoveEqual(t, worktree.StateDismissed, checkout.State)
			_, err = os.Stat(filepath.Join(target.h.homePaths.SessionsDir, receipt.SessionID))
			requireMoveError(t, err, os.ErrNotExist)
		},
	)
}

func TestSessionMoveSharedWorktree(t *testing.T) {
	t.Parallel()
	t.Run("Should admit child input during a preview and retry an undecided move", func(t *testing.T) {
		t.Parallel()
		h, source, service, _ := newMoveTestSource(t)
		ctx := t.Context()
		child := registerMoveChild(t, h, service, source.ID, store.LineageKindSpawn, SessionTypeSpawned, StateStopped)
		service.env.HasActiveGoal = func(context.Context, *Info) (bool, error) {
			_, release, err := h.manager.guardMove(ctx, child, moveQueuedTurn)
			if err != nil {
				return false, err
			}
			release()
			return false, nil
		}
		_, err := service.Inspect(ctx, source.ID, "")
		requireMoveOK(t, err)

		_, unlock, err := h.manager.lockMoveAdmission(ctx, source.ID, true)
		requireMoveOK(t, err)
		_, release, err := h.manager.guardMove(ctx, child, moveQueuedTurn)
		unlock()
		if err == nil {
			release()
			t.Fatal("child input overlapped exclusive source admission")
		}
		requireMoveError(t, err, ErrPromptInProgress)
		_, release, err = h.manager.guardMove(ctx, child, moveQueuedTurn)
		requireMoveOK(t, err)
		release()
	})
	t.Run("Should serialize child writes with freeze and release the child after abort", func(t *testing.T) {
		t.Parallel()
		h, source, service, input := newMoveTestSource(t)
		ctx := t.Context()
		// Prompt reads persisted metadata before move admission. Exercise a real
		// stopped child, including its metadata and the hierarchy catalog entry.
		spawned, err := h.manager.Spawn(ctx, &SpawnOpts{
			AgentName: "coder", ParentSessionID: source.ID, TTL: time.Minute, NotifyCreatorSet: true,
		})
		requireMoveOK(t, err)
		child := spawned.ID
		requireMoveOK(t, h.manager.Stop(ctx, child))
		_, release, err := h.manager.GuardSessionMoveWrite(ctx, child)
		requireMoveOK(t, err)
		_, unlock, err := h.manager.lockMoveAdmission(ctx, source.ID, true)
		release()
		if err == nil {
			unlock()
			t.Fatal("source could freeze during an admitted child write")
		}
		requireMoveError(t, err, ErrPromptInProgress)

		service.worktrees = moveTestWorktrees{capture: fixtureMoveCapture}
		_, err = service.Admit(ctx, input)
		requireMoveOK(t, err)
		completedMoveSource(t, service, store.MoveExporting)
		_, err = h.manager.Resume(ctx, child)
		requireMoveError(t, err, ErrSessionMoveInProgress)
		_, err = h.manager.Prompt(ctx, child, "resume work")
		requireMoveError(t, err, ErrSessionMoveInProgress)
		_, release, err = h.manager.GuardSessionMoveWriter(ctx, child)
		if err == nil {
			release()
			t.Fatal("child could launch a writer during export")
		}
		requireMoveError(t, err, ErrSessionMoveInProgress)

		_, err = service.Decide(ctx, input.MoveID, MoveDecisionInput{Decision: moveDecisionAbort})
		requireMoveOK(t, err)
		_, release, err = h.manager.GuardSessionMoveWrite(ctx, child)
		requireMoveOK(t, err)
		release()
	})
	t.Run("Should allow a stopped spawned child but still detect unrelated worktree users", func(t *testing.T) {
		t.Parallel()
		h, source, service, _ := newMoveTestSource(t)
		db := service.journal.(*globaldb.GlobalDB)
		now := h.manager.now()
		ctx := t.Context()
		requireMoveOK(t, db.Worktrees.Insert(ctx, worktree.Worktree{
			ID: "wt_family", WorkspaceID: h.workspaceID, ProfileID: store.DefaultProfileID, Name: "Family",
			Path: h.workspace, Branch: "topic", State: worktree.StateReady, Origin: worktree.OriginManual,
			SetupState: worktree.SetupNone, CreatedAt: now, UpdatedAt: now,
		}))
		info, err := h.manager.Status(ctx, source.ID)
		requireMoveOK(t, err)
		info.WorktreeID = "wt_family"
		child := store.SessionInfo{
			ID:            "sess-2222222222222222",
			ProfileID:     store.DefaultProfileID,
			WorkspaceID:   h.workspaceID,
			AgentName:     "coder",
			Provider:      "claude",
			WorktreeID:    info.WorktreeID,
			SessionType:   string(SessionTypeSpawned),
			State:         string(StateStopped),
			RuntimeStatus: store.SessionRuntimeUnbound,
			Lineage: &store.SessionLineage{
				ParentSessionID: source.ID,
				RootSessionID:   source.ID,
				SpawnDepth:      1,
				Kind:            store.LineageKindSpawn,
			},
		}
		requireMoveOK(t, db.RegisterSession(ctx, &child))
		requireMoveOK(t, service.checkSourceEligibility(ctx, info))
		keep, err := db.HasOtherMoveCheckoutBinding(ctx, h.workspaceID, info.WorktreeID, source.ID)
		requireMoveOK(t, err)
		requireMoveEqual(t, true, keep)
		child.ID, child.State = "sess-4444444444444444", string(StateOrphaned)
		requireMoveOK(t, db.RegisterSession(ctx, &child))
		requireMoveOK(t, service.checkSourceEligibility(ctx, info))
		child.ID, child.SessionType, child.Lineage = "sess-3333333333333333", string(SessionTypeUser), nil
		requireMoveOK(t, db.RegisterSession(ctx, &child))
		requireMoveEqual(t, "move_worktree_shared", MoveErrorCode(service.checkSourceEligibility(ctx, info)))
	})
	t.Run("Should refuse a managed checkout bound to another session", func(t *testing.T) {
		t.Parallel()
		h, source, service, _ := newMoveTestSource(t)
		db := service.journal.(*globaldb.GlobalDB)
		now := h.manager.now()
		requireMoveOK(t, db.Worktrees.Insert(t.Context(), worktree.Worktree{
			ID: "wt_shared", WorkspaceID: h.workspaceID, ProfileID: store.DefaultProfileID, Name: "Shared",
			Path: h.workspace, Branch: "topic", State: worktree.StateReady, Origin: worktree.OriginManual,
			SetupState: worktree.SetupNone, CreatedAt: now, UpdatedAt: now,
		}))
		requireMoveOK(t, db.RegisterSession(t.Context(), &store.SessionInfo{
			ID: "sess-2222222222222222", ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
			AgentName: "coder", Provider: "claude", WorktreeID: "wt_shared", SessionType: string(SessionTypeUser),
			State: string(StateStopped), RuntimeStatus: store.SessionRuntimeUnbound,
		}))
		info, err := h.manager.Status(t.Context(), source.ID)
		requireMoveOK(t, err)
		info.WorktreeID = "wt_shared"
		requireMoveEqual(t, "move_worktree_shared", MoveErrorCode(service.checkSourceEligibility(t.Context(), info)))
	})
}

func TestSessionMoveDurableHistory(t *testing.T) {
	t.Parallel()
	t.Run("Should append both move markers without a provider runtime", func(t *testing.T) {
		t.Parallel()
		h, source, _ := newMoveGateFixture(t, store.MoveRoleSource, store.MoveAborted, false)
		row := &store.SessionMove{MoveID: moveTestID}
		requireMoveOK(
			t,
			h.manager.recordMoveMarker(
				t.Context(),
				row,
				source.ID,
				transcript.MarkerSessionMoveFailed,
				"Move to devbox failed: timeout",
			),
		)
		requireMoveOK(
			t,
			h.manager.recordMoveMarker(
				t.Context(),
				row,
				source.ID,
				transcript.MarkerSessionMoved,
				"Session moved · MacBook → devbox",
			),
		)
		requireMoveOK(
			t,
			h.manager.recordMoveMarker(
				t.Context(),
				row,
				source.ID,
				transcript.MarkerSessionMoved,
				"Session moved · MacBook → devbox",
			),
		)
		failed := transcriptMarkersOfKind(t, h.manager, source.ID, transcript.MarkerSessionMoveFailed)
		moved := transcriptMarkersOfKind(t, h.manager, source.ID, transcript.MarkerSessionMoved)
		requireMoveEqual(t, 1, len(failed))
		requireMoveEqual(t, 1, len(moved))
		requireMoveEqual(t, "Move to devbox failed: timeout", failed[0].Summary)
	})

	t.Run("Should export inherited entries before this computer's events", func(t *testing.T) {
		t.Parallel()
		h, source, db := newMoveGateFixture(t, store.MoveRoleTarget, store.MoveActive, false)
		metaPath := store.SessionMetaFile(source.SessionDir())
		meta, err := store.ReadSessionMeta(metaPath)
		requireMoveOK(t, err)
		meta.Lineage = store.NormalizeSessionLineage(meta.ID, meta.Lineage)
		meta.Lineage.Kind = store.LineageKindMove
		requireMoveOK(t, store.WriteSessionMeta(metaPath, &meta))
		chain := MoveIdentity{ComputerID: "first", SessionID: "first-session"}
		frozen := movedTranscript{
			Items:      []transcript.Entry{moveTestText("old", "user", "First hop")},
			ChainRoot:  chain,
			Generation: 1,
		}
		data, err := json.Marshal(frozen)
		requireMoveOK(t, err)
		requireMoveOK(t, fileutil.AtomicWriteFile(filepath.Join(source.SessionDir(), movedTranscriptFile), data, 0o600))
		row := &store.SessionMove{
			MoveID: moveTestID, SessionID: source.ID, Generation: 2,
			ChainRootComputerID: chain.ComputerID, ChainRootSessionID: chain.SessionID,
		}
		requireMoveOK(
			t,
			h.manager.recordMoveMarker(
				t.Context(),
				row,
				source.ID,
				transcript.MarkerSessionMoved,
				"Session moved · here → devbox",
			),
		)
		service := NewMoveService(h.manager, db, nil, config.DefaultSessionMoveConfig(), MoveEnvironment{})
		copied, err := service.collectMoveTranscript(t.Context(), row)
		requireMoveOK(t, err)
		requireMoveEqual(t, chain, copied.ChainRoot)
		requireMoveEqual(t, int64(2), copied.Generation)
		requireMoveEqual(t, "old", copied.Items[0].Message.ID)
		if len(copied.Items) < 2 {
			t.Fatal("second hop lacks this computer's transcript")
		}
	})
}

func TestSessionMoveSourceRefusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, code string
		setup      func(*testing.T, *harness, *Session, *MoveService)
	}{
		{"Should refuse an open permission", "move_session_busy_interaction", func(t *testing.T, _ *harness, source *Session, s *MoveService) {
			createMovePendingInteraction(t, source, s, store.PendingInteractionKindPermission)
		}},
		{"Should refuse an open clarification", "move_session_busy_interaction", func(t *testing.T, _ *harness, source *Session, s *MoveService) {
			createMovePendingInteraction(t, source, s, store.PendingInteractionKindClarify)
		}},
		{"Should refuse queued input", "move_queued_input", func(t *testing.T, h *harness, source *Session, _ *MoveService) {
			generation, err := h.manager.inputQueue.CurrentGeneration(t.Context(), source.ID)
			requireMoveOK(t, err)
			_, _, err = h.manager.inputQueue.Enqueue(t.Context(), inputqueue.InputRequest{SessionID: source.ID, Text: "Queued input", Generation: generation})
			requireMoveOK(t, err)
		}},
		{"Should refuse live descendants", "move_live_descendants", func(t *testing.T, h *harness, source *Session, s *MoveService) {
			registerMoveChild(t, h, s, source.ID, store.LineageKindSpawn, SessionTypeSpawned, StateActive)
		}},
		{"Should refuse an open side chat with a stopped provider", "move_live_descendants", func(t *testing.T, h *harness, source *Session, s *MoveService) {
			registerMoveChild(t, h, s, source.ID, store.LineageKindSide, SessionTypeUser, StateStopped)
		}},
		{"Should refuse an active Loop execution", "move_task_claim", func(_ *testing.T, _ *harness, _ *Session, s *MoveService) {
			s.env.HasActiveExecution = func(context.Context, string) (bool, error) { return true, nil }
		}},
		{"Should refuse an active goal", "move_goal_active", func(_ *testing.T, _ *harness, _ *Session, s *MoveService) {
			s.env.HasActiveGoal = func(context.Context, *Info) (bool, error) { return true, nil }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, source, service, input := newMoveTestSource(t)
			tc.setup(t, h, source, service)
			assertMoveRefusal(t, h, source, service, input, tc.code)
		})
	}
	for _, tc := range []struct {
		name, code string
		err        error
	}{
		{"Should refuse a detached head", "move_detached_head", worktree.ErrMoveDetachedHead},
		{"Should refuse an open merge", "move_operation_in_progress", worktree.ErrMoveOperationInProgress},
		{"Should refuse unpushed LFS content", "move_lfs_unpushed", worktree.ErrMoveLFSUnpushed},
		{"Should refuse dirty nested repositories", "move_nested_repo_dirty", &worktree.ErrMoveNestedRepoDirty{Path: "nested"}},
		{"Should refuse an oversized estimate", "move_bundle_too_large", &worktree.ErrMoveBundleTooLarge{Size: 201 << 20, Limit: 200 << 20, Estimated: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, source, service, input := newMoveTestSource(t)
			service.worktrees = moveTestWorktrees{estimateErr: tc.err}
			assertMoveRefusal(t, h, source, service, input, tc.code)
		})
	}
	t.Run("Should allow a terminal orphaned descendant during inspection", func(t *testing.T) {
		t.Parallel()
		h, source, service, _ := newMoveTestSource(t)
		registerMoveChild(t, h, service, source.ID, store.LineageKindSpawn, SessionTypeSpawned, StateOrphaned)

		if _, err := service.Inspect(t.Context(), source.ID, ""); err != nil {
			t.Fatalf("Inspect() error = %v, want orphaned descendant treated as terminal", err)
		}
	})
	t.Run("Should allow inspection while a move card is pending", func(t *testing.T) {
		t.Parallel()
		_, source, service, _ := newMoveTestSource(t)
		db := service.journal.(*globaldb.GlobalDB)
		requireMoveOK(
			t,
			db.InsertSessionMoveRequest(
				t.Context(),
				store.SessionMoveRequest{RequestID: "request-move", SessionID: source.ID, Status: "pending"},
			),
		)
		_, err := service.Inspect(t.Context(), source.ID, "")
		requireMoveOK(t, err)
	})
}

func createMovePendingInteraction(t *testing.T, source *Session, s *MoveService, kind string) {
	t.Helper()
	_, err := s.manager.createPendingInteraction(t.Context(), store.PendingInteractionCreate{
		InteractionID:     "interaction-move",
		SessionID:         source.ID,
		Kind:              kind,
		ProviderRequestID: "req",
		TurnID:            "turn",
		CreatedAt:         s.manager.now(),
	})
	requireMoveOK(t, err)
}

func registerMoveChild(
	t *testing.T,
	h *harness,
	s *MoveService,
	parent string,
	lineageKind store.LineageKind,
	kind Type,
	state State,
) string {
	t.Helper()
	const childID = "sess-2222222222222222"
	db := s.journal.(*globaldb.GlobalDB)
	lineage := &store.SessionLineage{ParentSessionID: parent, RootSessionID: parent, SpawnDepth: 1, Kind: lineageKind}
	if lineageKind == store.LineageKindSide {
		lineage.OriginAgentName = "coder"
	}
	requireMoveOK(t, db.RegisterSession(t.Context(), &store.SessionInfo{
		ID: childID, ProfileID: store.DefaultProfileID, WorkspaceID: h.workspaceID,
		AgentName: "coder", Provider: "claude", SessionType: string(kind), Lineage: lineage,
		State: string(state), RuntimeStatus: store.SessionRuntimeUnbound,
	}))
	return childID
}

func assertMoveRefusal(
	t *testing.T,
	h *harness,
	source *Session,
	service *MoveService,
	input MoveAdmitInput,
	want string,
) {
	t.Helper()
	_, err := service.Admit(t.Context(), input)
	requireMoveEqual(t, want, MoveErrorCode(err))
	_, err = service.Journal(t.Context(), moveTestID)
	requireMoveError(t, err, ErrMoveNotFound)
	info, err := h.manager.Status(t.Context(), source.ID)
	requireMoveOK(t, err)
	requireMoveEqual(t, StateActive, info.State)
}

func TestSessionMoveAttachmentBudget(t *testing.T) {
	t.Parallel()
	t.Run("Should retain the transcript suffix and record an attachment that does not fit", func(t *testing.T) {
		t.Parallel()
		h, source, db := newMoveGateFixture(t, store.MoveRoleTarget, store.MoveActive, false)
		ctx := t.Context()
		fs, err := attachments.OpenFilesystemAttachmentStore(ctx, attachments.FilesystemStoreConfig{
			Root:      t.TempDir(),
			Retention: attachments.AttachmentRetention{MaxCount: 10, MaxBytes: 16 << 20, MaxAge: time.Hour},
			Limits:    attachments.StoreLimits{MaxFileBytes: 2 << 20, AllowedMIME: []string{"text/plain"}},
		})
		requireMoveOK(t, err)
		ref, err := fs.Put(ctx, attachments.PutRequest{
			WorkspaceID: h.workspaceID,
			SessionID:   source.ID,
			Name:        "trace.txt",
			Data:        []byte(strings.Repeat("a", 1<<20)),
		})
		requireMoveOK(t, err)
		metaPath := store.SessionMetaFile(source.SessionDir())
		meta, err := store.ReadSessionMeta(metaPath)
		requireMoveOK(t, err)
		meta.Lineage = store.NormalizeSessionLineage(meta.ID, meta.Lineage)
		meta.Lineage.Kind = store.LineageKindMove
		requireMoveOK(t, store.WriteSessionMeta(metaPath, &meta))
		latest := moveTestText("latest", "assistant", strings.Repeat("n", 15<<19))
		latest.Message.Parts = append(latest.Message.Parts, transcript.UIMessagePart{
			Type: "file", URL: ref.URI, Filename: ref.Name, MediaType: ref.MIMEType,
		})
		frozen := movedTranscript{Generation: 1, Items: []transcript.Entry{
			moveTestText(
				"first",
				"user",
				"First request",
			),
			moveTestText("middle", "assistant", strings.Repeat("m", 3<<19)),
			latest,
		}}
		data, err := json.Marshal(frozen)
		requireMoveOK(t, err)
		requireMoveOK(t, fileutil.AtomicWriteFile(filepath.Join(source.SessionDir(), movedTranscriptFile), data, 0o600))
		service := NewMoveService(
			h.manager,
			db,
			nil,
			config.DefaultSessionMoveConfig(),
			MoveEnvironment{Attachments: fs},
		)
		row := &store.SessionMove{MoveID: moveTestID, SessionID: source.ID, WorkspaceID: h.workspaceID, Generation: 2}
		requireMoveOK(t, os.MkdirAll(service.moveDirectory(row), 0o700))
		parts, err := service.exportMoveTranscript(ctx, row)
		requireMoveOK(t, err)
		if len(parts) != 1 || parts[0].Name != "transcript" || parts[0].Bytes > 8<<20 || parts[0].OmittedCount < 1 {
			t.Fatalf("exported parts = %+v, want one bounded transcript", parts)
		}
		data, err = os.ReadFile(filepath.Join(service.moveDirectory(row), "transcript"))
		requireMoveOK(t, err)
		var copied movedTranscript
		requireMoveOK(t, json.Unmarshal(data, &copied))
		if len(copied.Items) < 2 {
			t.Fatalf(
				"copied transcript has %d entries, want the first request and a nonempty suffix",
				len(copied.Items),
			)
		}
		requireMoveEqual(t, "first", copied.Items[0].Message.ID)
		foundLatest := false
		for _, item := range copied.Items {
			foundLatest = foundLatest || item.Message.ID == "latest"
		}
		requireMoveEqual(t, true, foundLatest)
		requireMoveEqual(t, []movedAttachment{{ID: ref.ID, Name: ref.Name, Copied: false}}, copied.Attachments)
	})
}

func TestSessionMoveExportDeadlineReset(t *testing.T) {
	t.Parallel()
	t.Run(
		"Should give the next export a fresh phase deadline without its predecessor's setup allowance",
		func(t *testing.T) {
			t.Parallel()
			start := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
			var elapsed atomic.Int64
			_, source, service, input := newMoveTestSource(
				t,
				WithNow(func() time.Time { return start.Add(time.Duration(elapsed.Load())) }),
			)
			manifest := MoveManifest{
				MoveID:  moveTestID,
				Attempt: 1,
				Parts:   []MovePart{{Name: "bundle", SHA256: "previous"}},
			}
			oldDigest, err := MoveContentDigest(manifest)
			requireMoveOK(t, err)
			snapshot, err := moveJSONText(
				moveSourceSnapshot{
					AccountID: input.AccountID,
					Attempts:  []moveExport{{Manifest: manifest, Digest: oldDigest}},
				},
			)
			requireMoveOK(t, err)
			admitted, err := moveJSONText(input.Admission)
			requireMoveOK(t, err)
			requireMoveOK(t, service.journal.InsertSessionMove(t.Context(), &store.SessionMove{
				MoveID:         moveTestID,
				Role:           store.MoveRoleSource,
				SessionID:      source.ID,
				Protocol:       remoteproto.SessionMoveProtocol,
				Phase:          store.MoveExporting,
				Attempt:        1,
				PayloadDigest:  oldDigest,
				CreatedAt:      start,
				UpdatedAt:      start,
				PhaseEnteredAt: start,
				DeadlineAt: start.Add(
					10 * time.Minute,
				),
				SetupAllowanceMS: input.Admission.SetupAllowanceMS,
				SnapshotJSON:     snapshot,
				AdmittedJSON:     admitted,
			}))
			service.worktrees = moveTestWorktrees{
				rebundle: func(capture worktree.MoveCapture, known []string) (worktree.MoveCapture, error) {
					if len(known) != 0 || !strings.HasSuffix(capture.BundlePath, ".2.bundle") {
						return worktree.MoveCapture{}, errors.New("unexpected retry bundle request")
					}
					capture.SelfContained, capture.BundleSHA256, capture.BundleBytes = true, "next", 4
					return capture, nil
				},
			}
			elapsed.Store(int64(5 * time.Minute))
			requireMoveOK(t, service.Progress(t.Context(), moveTestID, "controller", "setup_running", 1))
			elapsed.Store(int64(20 * time.Minute))
			next, err := service.Export(t.Context(), moveTestID, "controller", 2, true)
			requireMoveOK(t, err)
			requireMoveEqual(t, int64(2), next.Attempt)
			requireMoveOK(t, service.Progress(t.Context(), moveTestID, "controller", "setup_running", 1))
			row, err := service.Journal(t.Context(), moveTestID)
			requireMoveOK(t, err)
			requireMoveEqual(t, start.Add(30*time.Minute), row.DeadlineAt)
			requireMoveEqual(t, true, row.SetupStartedAt.IsZero())
			if row.PayloadDigest == oldDigest {
				t.Fatal("new export reused the previous manifest digest")
			}
			previous, _, err := service.Payload(t.Context(), moveTestID, 1)
			requireMoveOK(t, err)
			previousDigest, err := MoveContentDigest(previous)
			requireMoveOK(t, err)
			requireMoveEqual(t, oldDigest, previousDigest)
			_, err = service.Export(t.Context(), moveTestID, "controller", 4, true)
			requireMoveError(t, err, ErrMoveConflict)
		},
	)
}
