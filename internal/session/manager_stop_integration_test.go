//go:build integration && !windows

package session

import (
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	shellquote "github.com/kballard/go-shellquote"

	acpsdk "github.com/coder/acp-go-sdk"
	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	eventspkg "github.com/compozy/compozy/internal/events"
	"github.com/compozy/compozy/internal/providers"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/transcript"
	workspacepkg "github.com/compozy/compozy/internal/workspace"
)

const (
	testSessionStopHelperEnvKey   = "COMPOZY_TEST_SESSION_STOP_HELPER"
	testSessionStopWrapperEnvKey  = "COMPOZY_TEST_SESSION_STOP_WRAPPER"
	testSessionStopWrapperPIDFile = "COMPOZY_TEST_SESSION_STOP_WRAPPER_PID_FILE"
)

func TestSessionStopACPHelperProcess(_ *testing.T) {
	if os.Getenv(testSessionStopHelperEnvKey) != "1" {
		return
	}

	if path := os.Getenv("COMPOZY_TEST_STALLED_SESSION_NEW"); path != "" {
		signal.Ignore(syscall.SIGTERM)
		conn := acpsdk.NewAgentSideConnection(stalledSessionACPAgent{path: path}, os.Stdout, os.Stdin)
		<-conn.Done()
		select {}
	}
	if path := os.Getenv("COMPOZY_TEST_STUBBORN_PROMPTS"); path != "" {
		signal.Ignore(syscall.SIGTERM)
		conn := acpsdk.NewAgentSideConnection(stubbornSessionACPAgent{path: path}, os.Stdout, os.Stdin)
		<-conn.Done()
		select {} // This fixture requires verified process killing even after stdin closes.
	}
	if os.Getenv("COMPOZY_TEST_PERMISSION_PROVIDER") != "" {
		forced := os.Getenv("COMPOZY_TEST_PERMISSION_FORCE") == "1"
		if forced {
			signal.Ignore(syscall.SIGTERM)
		}
		agent := &permissionLifetimeACPAgent{}
		agent.conn = acpsdk.NewAgentSideConnection(agent, os.Stdout, os.Stdin)
		<-agent.conn.Done()
		if forced {
			select {}
		}
		os.Exit(0)
	}
	conn := acpsdk.NewAgentSideConnection(sessionStopACPAgent{}, os.Stdout, os.Stdin)
	<-conn.Done()
	os.Exit(0)
}

func TestSessionStopACPWrapperProcess(_ *testing.T) {
	if os.Getenv(testSessionStopWrapperEnvKey) != "1" {
		return
	}

	bin, err := os.Executable()
	if err != nil {
		os.Exit(1)
	}

	cmd := exec.CommandContext(context.Background(), bin, "-test.run=TestSessionStopACPHelperProcess")
	cmd.Env = append([]string(nil), os.Environ()...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		os.Exit(1)
	}

	if pidFile := strings.TrimSpace(os.Getenv(testSessionStopWrapperPIDFile)); pidFile != "" {
		if writeErr := os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o644); writeErr != nil {
			if killErr := cmd.Process.Kill(); killErr != nil {
				os.Exit(1)
			}
			os.Exit(1)
		}
	}

	if err := cmd.Wait(); err != nil {
		os.Exit(1)
	}

	os.Exit(0)
}

func TestManagerIntegrationStopFinalizesWrappedACPProcess(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "wrapped-helper.pid")

	h := newHarness(t)
	command := sessionStopWrapperCommand(t, pidFile)
	h.cfg.Providers[acpmock.ProviderName] = acpmock.ProviderConfig(command)
	driver := newIntegrationACPDriver(
		acp.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		acp.WithStopTimeout(100*time.Millisecond),
	)
	h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
		ID:      h.workspaceID,
		RootDir: h.workspace,
		Name:    h.workspaceName,
		Config:  h.cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: acpmock.ProviderName,
			Command:  command,
			Prompt:   "You are a coding assistant.",
		}},
	})
	h.manager = newManagerWithHarness(t, h, WithDriver(NewACPDriverAdapter(driver)))

	session := createSession(t, h)
	childPID := waitForSessionStopWrapperChildPID(t, pidFile)

	stopCtx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if err := h.manager.Stop(stopCtx, session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}

	waitForSessionStopProcessExit(t, childPID, time.Second)
	h.notifier.waitForStopped(t, session.ID)
	if got := readMeta(t, session.MetaPath()).State; got != string(StateStopped) {
		t.Fatalf("meta.State = %q, want %q", got, StateStopped)
	}

	meta := readMeta(t, session.MetaPath())
	if meta.StopReason == nil {
		t.Fatal("meta.StopReason = nil, want non-nil")
	}
	if *meta.StopReason != store.StopUserCanceled {
		t.Fatalf("meta.StopReason = %q, want %q", *meta.StopReason, store.StopUserCanceled)
	}
}

// Invariant: a failed ACP tool update followed by silence reaches a verified
// inactivity stop. Owner: session lifecycle; canonical ACP stop integration suite.
func TestManagerIntegrationSupervisionAfterFailedACPTool(t *testing.T) {
	t.Run("Should warn and verify inactivity stop for a silent ACP prompt after a failed tool", func(t *testing.T) {
		t.Parallel()

		fixture, err := filepath.Abs(
			filepath.Join("..", "testutil", "acpmock", "testdata", "driver_fault_fixture.json"),
		)
		if err != nil {
			t.Fatal(err)
		}
		command := acpmock.BuildCommand(acpmock.RequireDriver(t), fixture, "faulty", "")
		cfg := compozyconfig.DefaultSessionSupervisionConfig()
		startedAt := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		var elapsed atomic.Int64
		now := func() time.Time { return startedAt.Add(time.Duration(elapsed.Load())) }
		h := newRealACPIntegrationHarness(t, command, WithNow(now), WithSessionSupervision(cfg))
		cleanupTestManager(t, h.manager)
		target := createSession(t, h)
		ctx := testutil.Context(t)
		stream, err := h.manager.Prompt(ctx, target.ID, "fail a tool and wait")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		failure := waitForPromptEvent(t, stream, acp.EventTypeToolResult)
		if failure.ToolStatus() != "failed" || !target.IsPrompting() {
			t.Fatalf("tool status = %q, prompting = %t, want failed tool and pending prompt",
				failure.ToolStatus(), target.IsPrompting())
		}
		for _, offset := range []time.Duration{0, cfg.QuietAfter} {
			elapsed.Store(int64(offset))
			if err := h.manager.Supervise(ctx, now()); err != nil {
				t.Fatal(err)
			}
		}
		warning := target.Info().Supervision.QuietWarning
		wantStopAt := startedAt.Add(cfg.QuietAfter + cfg.StopGrace)
		if warning == nil || warning.StopAt == nil || !warning.StopAt.Equal(wantStopAt) || !target.IsPrompting() {
			t.Fatalf("quiet warning = %+v, prompting = %t, want warning with stop at %v and pending prompt",
				warning, target.IsPrompting(), wantStopAt)
		}
		assertSupervisionEventCorrelation(t, h.manager, target, eventspkg.SessionSupervisionWarning)

		elapsed.Store(int64(cfg.QuietAfter + cfg.StopGrace))
		if err := h.manager.Supervise(ctx, now()); err != nil {
			t.Fatal(err)
		}
		outcome, err := h.manager.AwaitStopped(ctx, target.ID)
		if err != nil || !outcome.Verified || outcome.Cause != CauseInactivity {
			t.Fatalf("stop = %+v, %v, want verified inactivity stop", outcome, err)
		}
		meta := readMeta(t, target.MetaPath())
		if meta.State != string(StateStopped) || meta.StopReason == nil ||
			*meta.StopReason != store.StopTimeout || meta.StopDetail != "inactivity" {
			t.Fatalf("session state = %s, stop reason = %v, detail = %q, want stopped for inactivity",
				meta.State, meta.StopReason, meta.StopDetail)
		}
		assertSupervisionEventCorrelation(t, h.manager, target, eventspkg.SessionSupervisionStopped)
	})
}

// TestManagerIntegrationPermissionLifetime verifies settlement after a closed prompt or verified runtime exit.
func TestManagerIntegrationPermissionLifetime(t *testing.T) {
	for _, tc := range []struct {
		name  string
		known bool
	}{
		{name: "Should persist an approval on the completed turn", known: true},
		{name: "Should persist an approval separately when its turn is unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			catalog := openManagerInputQueueStore(t)
			h := newRealACPIntegrationHarness(t, sessionStopHelperCommand(t), WithSessionCatalog(catalog))
			registerManagerInputQueueWorkspace(t, catalog, h)
			cleanupTestManager(t, h.manager)
			target, err := h.manager.Create(ctx, &CreateOpts{
				AgentName: "coder", Workspace: h.workspaceID, Permissions: compozyconfig.PermissionModeApproveAll,
			})
			if err != nil {
				t.Fatal(err)
			}
			stream, err := h.manager.Prompt(ctx, target.ID, "complete the turn")
			if err != nil {
				t.Fatal(err)
			}
			var ended string
			for event := range stream {
				if event.Type == acp.EventTypeDone {
					ended = event.TurnID
				}
			}
			if ended == "" || target.CurrentTurnID() != "" {
				t.Fatalf("completed turn = %q, active turn = %q", ended, target.CurrentTurnID())
			}
			origin := ""
			if tc.known {
				origin = ended
			}
			meta, err := acpsdk.NewMeta(map[string]any{
				acp.PermissionTurnIDMetaKey: origin, acp.PermissionRequestIDMetaKey: "late-call",
			})
			if err != nil {
				t.Fatal(err)
			}
			response, err := h.manager.RequestPermission(ctx, target.ID, acp.RequestPermissionRequest{
				SessionId: acpsdk.SessionId(target.ID), Meta: meta,
				ToolCall: acpsdk.ToolCallUpdate{ToolCallId: "late-call", Kind: acpsdk.PatchSet(acpsdk.ToolKindExecute)},
				Options: []acpsdk.PermissionOption{
					{OptionId: "allow", Name: "Allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
					{OptionId: "reject", Name: "Reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
				},
			})
			if err != nil || response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "allow" {
				t.Fatalf("late approval = %+v, %v", response, err)
			}
			if err := h.manager.Stop(ctx, target.ID); err != nil {
				t.Fatal(err)
			}
			rows, err := h.manager.Events(ctx, target.ID, store.EventQuery{Type: acp.EventTypePermission})
			if err != nil || len(rows) != 1 || rows[0].TurnID == "" || (rows[0].TurnID == ended) != tc.known {
				t.Fatalf("permission history after stop = %+v, %v", rows, err)
			}
			got, err := transcript.UnmarshalAgentEvent(rows[0].Content)
			if err != nil || got.Decision != "allow-once" || got.RequestIDValue() != "late-call" {
				t.Fatalf("stored decision = %+v, %v", got, err)
			}
		})
	}
	for _, source := range []string{"daemon", "provider"} {
		for _, mode := range []string{"expiry", "stop", "forced stop", "crash"} {
			t.Run("Should settle a "+source+" permission on "+mode, func(t *testing.T) {
				t.Parallel()
				ctx := testutil.Context(t)
				catalog := openManagerInputQueueStore(t)
				wait := time.Hour
				if mode == "expiry" {
					wait = 500 * time.Millisecond
				}
				driver := newIntegrationACPDriver(
					acp.WithPermissionTimeout(wait),
					acp.WithStopTimeout(100*time.Millisecond),
				)
				command := sessionStopHelperCommand(t)
				effectPath := filepath.Join(t.TempDir(), "executed")
				if source == "provider" {
					force := "0"
					if mode == "forced stop" {
						force = "1"
					}
					command = shellquote.Join(
						"env",
						"COMPOZY_TEST_PERMISSION_PROVIDER=1",
						"COMPOZY_TEST_PERMISSION_FORCE="+force,
						"COMPOZY_TEST_PERMISSION_EFFECT="+effectPath,
					) + " " + command
				} else if mode == "forced stop" {
					command = shellquote.Join(
						"env",
						"COMPOZY_TEST_STUBBORN_PROMPTS="+filepath.Join(t.TempDir(), "prompts"),
					) + " " + command
				}
				h := newRealACPIntegrationHarness(
					t,
					command,
					WithSessionCatalog(catalog),
					WithDriver(NewACPDriverAdapter(driver)),
				)
				registerManagerInputQueueWorkspace(t, catalog, h)
				cleanupTestManager(t, h.manager)
				target, err := h.manager.Create(
					ctx,
					&CreateOpts{
						AgentName:   "coder",
						Workspace:   h.workspaceID,
						Permissions: compozyconfig.PermissionModeApproveReads,
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				// Complete the prompt before asking: there is no event pump to persist the decision.
				if source == "daemon" && mode != "forced stop" {
					stream, err := h.manager.Prompt(ctx, target.ID, "complete the turn")
					if err != nil {
						t.Fatal(err)
					}
					for range stream {
					}
				}
				result := make(chan error, 1)
				if source == "provider" {
					stream, err := h.manager.Prompt(ctx, target.ID, "request permission")
					if err != nil {
						t.Fatal(err)
					}
					go func() {
						for range stream {
						}
						result <- nil
					}()
				} else {
					go func() {
						response, err := h.manager.RequestPermission(ctx, target.ID, acp.RequestPermissionRequest{
							SessionId: acpsdk.SessionId(target.Info().ACPSessionID),
							ToolCall: acpsdk.ToolCallUpdate{
								ToolCallId: "permission-lifetime",
								Title:      acpsdk.PatchSet("Session Stop"),
								Kind:       acpsdk.PatchSet(acpsdk.ToolKindExecute),
							},
							Options: []acpsdk.PermissionOption{
								{OptionId: "allow", Name: "Allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
								{OptionId: "reject", Name: "Reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
							},
						})
						if response.Outcome.Selected != nil && response.Outcome.Selected.OptionId == "allow" {
							err = errors.New("expired or stopped permission approved the operation")
						}
						result <- err
					}()
				}
				var requestID, interactionID string
				statuses := []string{store.PendingInteractionStatusPending}
				if mode == "expiry" {
					// Expiry may finish before Prompt returns or the observer is scheduled.
					statuses = append(statuses, store.PendingInteractionStatusTimedOut)
				}
				waitForCondition(t, "permission settlement", func() bool {
					if mode != "expiry" {
						select {
						case err := <-result:
							t.Fatalf("request ended before pending: %v", err)
						default:
						}
					}
					rows, err := catalog.ListPendingInteractions(ctx, target.ID, statuses)
					if err != nil {
						t.Fatal(err)
					}
					if len(rows) == 1 {
						requestID, interactionID = rows[0].ProviderRequestID, rows[0].InteractionID
						if requestID == "" {
							t.Fatal("persisted permission has no provider identity")
						}
						return true
					}
					return false
				})
				if mode == "stop" || mode == "forced stop" {
					turnID := target.CurrentTurnID()
					if err := h.manager.RequestStop(ctx, target.ID, CauseUserRequested); err != nil {
						t.Fatal(err)
					}
					outcome, err := h.manager.AwaitStopped(ctx, target.ID)
					if err != nil || !outcome.Verified || (mode == "forced stop" && !outcome.Escalated) {
						t.Fatalf("stop = %#v, %v", outcome, err)
					}
					if source == "provider" && mode == "forced stop" {
						terminal, err := h.manager.Events(
							ctx,
							target.ID,
							store.EventQuery{
								TurnID:       turnID,
								TopLevelOnly: true,
								Types:        []string{acp.EventTypeDone, acp.EventTypeError},
								Limit:        2,
							},
						)
						if err != nil || turnID == "" || len(terminal) != 1 || terminal[0].Type != acp.EventTypeDone {
							t.Fatalf("terminal after forced stop of %q = %+v, %v", turnID, terminal, err)
						}
					}
				} else if mode == "crash" {
					process, err := os.FindProcess(target.processHandle().PID)
					if err != nil {
						t.Fatal(err)
					}
					if err := process.Kill(); err != nil {
						t.Fatal(err)
					}
				}
				if source == "provider" && mode == "crash" {
					waitForCondition(t, "crashed permission canceled before runtime recovery cleanup", func() bool {
						rows, err := catalog.ListPendingInteractions(
							ctx,
							target.ID,
							[]string{store.PendingInteractionStatusCanceled},
						)
						if err != nil {
							t.Fatal(err)
						}
						return slices.ContainsFunc(rows, func(row store.PendingInteraction) bool {
							return row.InteractionID == interactionID && row.ResolvedAt != nil
						})
					})
					// Runtime recovery may re-ask; stop that new work only after proving the lost request settled.
					if err := h.manager.Stop(ctx, target.ID); err != nil {
						t.Fatal(err)
					}
				}
				select {
				case err := <-result:
					if source == "daemon" && mode == "expiry" {
						if !errors.Is(err, acp.ErrPermissionExpired) {
							t.Fatalf("daemon expiry error = %v, want ErrPermissionExpired", err)
						}
						assertExpiredPermissionHistory(t, h.manager, target.ID, "permission-lifetime")
					} else if err != nil {
						t.Fatal(err)
					}
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				}
				if _, err := os.Stat(effectPath); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("permission executed: stat = %v", err)
				}
				want := store.PendingInteractionStatusCanceled
				if mode == "expiry" {
					want = store.PendingInteractionStatusTimedOut
				}
				waitForCondition(t, "permission settlement", func() bool {
					rows, err := catalog.ListPendingInteractions(ctx, target.ID, []string{want})
					if err != nil {
						t.Fatal(err)
					}
					return slices.ContainsFunc(rows, func(row store.PendingInteraction) bool {
						if row.InteractionID != interactionID || row.ResolvedAt == nil {
							return false
						}
						if mode == "expiry" && (row.ExpiresAt == nil || row.ResolvedAt.Before(*row.ExpiresAt) ||
							row.Resolution != "reject-once" || row.ResolvedBy != "timeout") {
							t.Fatalf("expiry attribution = %#v", row)
						}
						return true
					})
				})
				info, err := h.manager.Status(ctx, target.ID)
				if err != nil || info.PendingPermissionCount != 0 || BadgeForInfo(info) == BadgeWaitingForAuth {
					t.Fatalf("attention = %#v, %v", info, err)
				}
				_, err = h.manager.ApprovePermission(
					ctx,
					target.ID,
					acp.ApproveRequest{RequestID: interactionID, Decision: "allow-once"},
				)
				if mode == "expiry" && !errors.Is(err, ErrPendingPermissionExpired) {
					t.Fatalf("late response = %v", err)
				}
				if mode != "expiry" && !errors.Is(err, ErrPendingPermissionCanceled) {
					t.Fatalf("late response = %v", err)
				}
			})
		}
	}
}

func assertExpiredPermissionHistory(t *testing.T, manager *Manager, sessionID, requestID string) {
	t.Helper()
	events, err := manager.Events(
		t.Context(),
		sessionID,
		store.EventQuery{Type: acp.EventTypePermission, Forward: true},
	)
	if err != nil || len(events) != 2 || events[0].TurnID == "" || events[0].TurnID != events[1].TurnID {
		t.Fatalf("permission history after expiry = %+v, %v", events, err)
	}
	for index, decision := range []string{"", string(acp.PermissionDecisionRejectOnce)} {
		event, err := transcript.UnmarshalAgentEvent(events[index].Content)
		if err != nil || event.RequestIDValue() != requestID || event.Decision != decision {
			t.Fatalf("permission event %d = %+v, %v", index, event, err)
		}
	}
}

func TestManagerIntegrationSupervisedWorkRecovery(t *testing.T) {
	t.Parallel()

	t.Run("Should retire an idle completed ACP process with verified exit and no escalation", func(t *testing.T) {
		t.Parallel()
		pidFile := filepath.Join(t.TempDir(), "judge.pid")
		h := newRealACPIntegrationHarness(t, sessionStopWrapperCommand(t, pidFile))
		sess := createSession(t, h)
		childPID := waitForSessionStopWrapperChildPID(t, pidFile)
		events, err := h.manager.Prompt(testutil.Context(t), sess.ID, "Verify the completed work")
		if err != nil {
			t.Fatal(err)
		}
		for range events {
		}
		if err := h.manager.StopWithCause(testutil.Context(t), sess.ID, CauseCompleted, "judge completed"); err != nil {
			t.Fatal(err)
		}
		waitForSessionStopProcessExit(t, childPID, time.Second)
		meta := readMeta(t, sess.MetaPath())
		if meta.StopEscalated || meta.StopVerificationFailed || meta.StopReason == nil ||
			*meta.StopReason != store.StopCompleted {
			t.Fatalf("completed judge = %#v", meta)
		}
	})
	t.Run("Should recover owned work only after the frozen process tree exits", func(t *testing.T) {
		t.Parallel()
		base := time.Date(2026, 9, 11, 12, 0, 0, 0, time.UTC)
		var clock atomic.Int64
		clock.Store(base.UnixNano())
		pidFile := filepath.Join(t.TempDir(), "child.pid")
		promptFile := filepath.Join(t.TempDir(), "prompts.jsonl")
		command := shellquote.Join("env", "COMPOZY_TEST_STUBBORN_PROMPTS="+promptFile) + " " +
			sessionStopWrapperCommand(t, pidFile)
		h := newRealACPIntegrationHarness(t, command)
		config := testSupervisionConfig()
		config.QuietAfter, config.StopGrace = time.Second, time.Second
		h.manager = newManagerWithHarness(t, h, WithDriver(h.manager.driver),
			WithNow(func() time.Time { return time.Unix(0, clock.Load()).UTC() }),
			WithSessionSupervision(config),
			WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: 20 * time.Millisecond}))
		db := openManagerInputQueueStore(t)
		registerManagerInputQueueWorkspace(t, db, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, db, h, sess)
		proc := sess.processHandle()
		childPID := waitForSessionStopWrapperChildPID(t, pidFile)
		t.Cleanup(func() {
			if err := h.manager.Stop(context.Background(), sess.ID); err != nil {
				t.Errorf("cleanup Stop: %v", err)
			}
		})
		artifact := filepath.Join(h.workspace, "committed-output.txt")
		if err := os.WriteFile(artifact, []byte("part-1\npart-2\npart-3\npart-4\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		var (
			recoveryCalls  atomic.Int32
			recoveredSess  atomic.Value
			recoveredEvent atomic.Value
		)
		h.manager.SetSupervisedWorkRecovery(func(_ context.Context, info *Info, eventID string) error {
			if sessionStopProcessAlive(proc.PID) || sessionStopProcessAlive(childPID) {
				return fmt.Errorf("recovery ran before process tree exit")
			}
			recoveryCalls.Add(1)
			recoveredSess.Store(info.ID)
			recoveredEvent.Store(eventID)
			return nil
		})
		installAbsentWorkSources(h.manager)
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		promptEvents, err := h.manager.Prompt(ctx, sess.ID, "Continue the claimed work")
		if err != nil {
			t.Fatal(err)
		}
		prompts := waitForStubbornSessionPrompts(ctx, t, promptFile, 1)
		if prompts[0].PID != childPID || !sess.IsPrompting() {
			t.Fatalf("active prompt = %#v, child PID = %d, session = %#v", prompts, childPID, sess.Info())
		}
		if err := syscall.Kill(-proc.PID, syscall.SIGSTOP); err != nil {
			t.Fatal(err)
		}
		for tick := range 3 {
			at := base.Add(time.Duration(10+tick) * time.Second)
			clock.Store(at.UnixNano())
			if err := h.manager.Supervise(ctx, at); err != nil {
				t.Fatal(err)
			}
		}
		outcome, err := h.manager.AwaitStopped(ctx, sess.ID)
		if err != nil || !outcome.Verified || outcome.Cause != CauseInactivity {
			t.Fatalf("supervised stop = %#v, %v", outcome, err)
		}
		collectEvents(t, promptEvents)
		if got := recoveryCalls.Load(); got != 1 {
			t.Fatalf("supervised recovery calls = %d, want 1", got)
		}
		if got, _ := recoveredSess.Load().(string); got != sess.ID {
			t.Fatalf("recovered session = %q, want %q", got, sess.ID)
		}
		if got, _ := recoveredEvent.Load().(string); strings.TrimSpace(got) == "" {
			t.Fatal("recovered event id = empty, want non-empty supervision event id")
		}
		content, err := os.ReadFile(artifact)
		if err != nil || string(content) != "part-1\npart-2\npart-3\npart-4\n" {
			t.Fatalf("committed output = %q, %v", content, err)
		}
		assertSupervisionEventCorrelation(t, h.manager, sess, "session.supervision_stopped")
	})
}

func TestManagerIntegrationResumeReplayRestoresLoadUnsupportedContext(t *testing.T) {
	t.Parallel()

	driverPath := acpmock.RequireDriver(t)
	fixturePath, err := filepath.Abs(filepath.Join(
		"..",
		"testutil",
		"acpmock",
		"testdata",
		"resume_replay_fixture.json",
	))
	if err != nil {
		t.Fatalf("Abs(fixture) error = %v", err)
	}
	diagnosticsPath := filepath.Join(t.TempDir(), "resume-replay-diagnostics.jsonl")
	command := acpmock.BuildCommand(driverPath, fixturePath, "resume-replay", diagnosticsPath)

	h := newHarness(t)
	h.cfg.Providers[acpmock.ProviderName] = acpmock.ProviderConfig(driverPath)
	resolved, err := h.resolver.Resolve(testutil.Context(t), h.workspaceID)
	if err != nil {
		t.Fatalf("Resolve(%q) error = %v", h.workspaceID, err)
	}
	resolved.Config = h.cfg
	resolved.Agents = []compozyconfig.AgentDef{{
		Name:     "resume-replay",
		Provider: acpmock.ProviderName,
		Command:  command,
		Prompt:   "You are a deterministic resume replay agent.",
	}}
	h.resolver.upsert(&resolved)
	newRuntimeDriver := func() AgentDriver {
		return NewACPDriverAdapter(newIntegrationACPDriver(
			acp.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		))
	}
	h.manager = newManagerWithHarness(t, h, WithDriver(newRuntimeDriver()))

	session, err := h.manager.Create(testutil.Context(t), new(CreateOpts{
		AgentName: "resume-replay",
		Workspace: h.workspaceID,
	}))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	firstPrompt, err := h.manager.Prompt(
		testutil.Context(t),
		session.ID,
		"Remember that the recovery code is cobalt.",
	)
	if err != nil {
		t.Fatalf("Prompt(before restart) error = %v", err)
	}
	collectEvents(t, firstPrompt)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop(before restart) error = %v", err)
	}
	eventsBeforeResume := readStoredEvents(t, session)
	if err := h.manager.Shutdown(testutil.Context(t)); err != nil {
		t.Fatalf("Shutdown(before manager restart) error = %v", err)
	}
	h.manager = newManagerWithHarness(t, h, WithDriver(newRuntimeDriver()))

	resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Resume(load unsupported) error = %v", err)
	}
	t.Cleanup(func() {
		if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil &&
			!errors.Is(err, ErrSessionNotFound) {
			t.Fatalf("Stop(resumed) error = %v", err)
		}
	})

	secondPrompt, err := h.manager.Prompt(
		testutil.Context(t),
		resumed.ID,
		"What was the recovery code?",
	)
	if err != nil {
		t.Fatalf("Prompt(after restart) error = %v", err)
	}
	secondEvents := collectEvents(t, secondPrompt)
	if !slices.ContainsFunc(secondEvents, func(event acp.AgentEvent) bool {
		return event.Type == acp.EventTypeAgentMessage && strings.Contains(event.Text, "cobalt")
	}) {
		t.Fatalf("resumed prompt events = %#v, want pre-restart recovery code", secondEvents)
	}

	records, err := acpmock.ReadDiagnostics(diagnosticsPath)
	if err != nil {
		t.Fatalf("ReadDiagnostics() error = %v", err)
	}
	prompts := acpmock.PromptDiagnostics(acpmock.DiagnosticsForCompozySession(records, resumed.ID))
	if got, want := len(prompts), 2; got != want {
		t.Fatalf("resume replay prompt diagnostics = %#v, want %d prompt records", prompts, want)
	}
	if !strings.Contains(prompts[1].Prompt, deriveWorkspaceLine) ||
		!strings.Contains(prompts[1].Prompt, resumeReplayOpenTag) {
		t.Fatalf("resumed prompt lacks the workspace authority or replay: %s", prompts[1].Prompt)
	}
	assertResumeReplayEqualsPrunedEvents(t, prompts[1].Prompt, eventsBeforeResume)
	assertContextRebuiltMarkerCount(t, readStoredEvents(t, resumed), 1)
}

func TestManagerIntegrationKillProcessPersistsAgentCrashedStopReason(t *testing.T) {
	h := newHarness(t)
	driver := newIntegrationACPDriver(
		acp.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		acp.WithStopTimeout(100*time.Millisecond),
	)
	command := sessionStopHelperCommand(t)
	h.cfg.Providers[acpmock.ProviderName] = acpmock.ProviderConfig(command)
	h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
		ID:      h.workspaceID,
		RootDir: h.workspace,
		Name:    h.workspaceName,
		Config:  h.cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: acpmock.ProviderName,
			Command:  command,
			Prompt:   "You are a coding assistant.",
		}},
	})
	h.manager = newManagerWithHarness(t, h, WithDriver(NewACPDriverAdapter(driver)))

	session := createSession(t, h)
	proc := session.processHandle()
	if proc == nil {
		t.Fatal("session process = nil, want ACP process")
	}
	if err := syscall.Kill(proc.PID, syscall.SIGKILL); err != nil {
		t.Fatalf("syscall.Kill(%d, SIGKILL) error = %v", proc.PID, err)
	}

	h.notifier.waitForStopped(t, session.ID)

	meta := readMeta(t, session.MetaPath())
	if *meta.StopReason != store.StopAgentCrashed {
		t.Fatalf("meta.StopReason = %q, want %q", *meta.StopReason, store.StopAgentCrashed)
	}
}

func TestManagerIntegrationCreateAndResumeWithWorkspaceResolver(t *testing.T) {
	t.Run("Should create and resume with a resolved workspace", func(t *testing.T) {
		t.Parallel()

		homePaths, err := compozyconfig.ResolveHomePathsFrom(t.TempDir())
		if err != nil {
			t.Fatalf("ResolveHomePathsFrom() error = %v", err)
		}
		if err := compozyconfig.EnsureHomeLayout(homePaths); err != nil {
			t.Fatalf("EnsureHomeLayout() error = %v", err)
		}

		workspaceRoot := filepath.Join(t.TempDir(), "workspace")
		if err := os.MkdirAll(workspaceRoot, 0o755); err != nil {
			t.Fatalf("MkdirAll(workspace root) error = %v", err)
		}

		command := sessionStopHelperCommand(t)
		writeSessionIntegrationAgentDef(t, homePaths, "coder", command)

		registry, err := openSessionTestGlobalDB(t.Context(), homePaths.DatabaseFile)
		if err != nil {
			t.Fatalf("OpenGlobalDB() error = %v", err)
		}
		t.Cleanup(func() {
			if err := registry.Close(context.Background()); err != nil {
				t.Fatalf("registry.Close() error = %v", err)
			}
		})

		cfg := compozyconfig.DefaultWithHome(homePaths)
		cfg.Providers[acpmock.ProviderName] = acpmock.ProviderConfig(command)

		resolver, err := workspacepkg.NewResolver(
			registry,
			workspacepkg.WithHomePaths(homePaths),
			workspacepkg.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
			workspacepkg.WithConfigLoader(func(string) (compozyconfig.Config, error) { return cfg, nil }),
			workspacepkg.WithProfileConfigLoader(
				func(string, string) (compozyconfig.Config, error) { return cfg, nil },
			),
		)
		if err != nil {
			t.Fatalf("workspace.NewResolver() error = %v", err)
		}

		driver := newIntegrationACPDriver(acp.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
		manager, err := NewManager(
			WithHomePaths(homePaths),
			WithRuntimeMCPInventory(runtimeMCPFileInventory{systemRoot: t.TempDir()}),
			WithWorkspaceResolver(resolver),
			WithDriver(NewACPDriverAdapter(driver)),
			WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		)
		if err != nil {
			t.Fatalf("NewManager() error = %v", err)
		}
		cleanupTestManager(t, manager)
		// This fixture has no external MCP sources; retain its native permission intent.
		manager.SetMCPAuthorityResolver(
			lineageAuthorityFunc(func(ctx context.Context, id string) (store.SessionPermissionPolicy, error) {
				info := MCPAuthoritySession(ctx, id)
				if info == nil {
					var err error
					info, err = manager.StoredStatus(ctx, id)
					if err != nil {
						return store.SessionPermissionPolicy{}, err
					}
				}
				lineage := store.NormalizeSessionLineage(id, info.Lineage)
				policy := store.DecodeIntent(lineage.PermissionPolicy.Thaw(), lineage.Kind, string(info.Type))
				policy.MCPServers = store.BoundMCPServers(policy, nil)
				return policy, nil
			}),
		)

		session, err := manager.Create(testutil.Context(t), new(CreateOpts{
			AgentName:     "coder",
			WorkspacePath: workspaceRoot,
		}))
		if err != nil {
			t.Fatalf("Create() error = %v", err)
		}
		workspaceID := session.Info().WorkspaceID
		if workspaceID == "" {
			t.Fatal("Create() workspace id = empty, want resolved workspace id")
		}
		canonicalWorkspaceRoot := resolveIntegrationWorkspaceRoot(t, workspaceRoot)
		if got, want := session.Info().Workspace, canonicalWorkspaceRoot; got != want {
			t.Fatalf("Create() workspace root = %q, want %q", got, want)
		}
		events, err := manager.Prompt(testutil.Context(t), session.ID, "integration prompt")
		if err != nil {
			t.Fatalf("Prompt() error = %v", err)
		}
		for range events {
		}

		if err := manager.Stop(testutil.Context(t), session.ID); err != nil {
			t.Fatalf("Stop() error = %v", err)
		}
		waitForStoppedSession(t, manager, session)

		resumed, err := manager.Resume(testutil.Context(t), session.ID)
		if err != nil {
			t.Fatalf("Resume() error = %v", err)
		}
		t.Cleanup(func() {
			if err := manager.Stop(testutil.Context(t), resumed.ID); err != nil {
				t.Fatalf("cleanup Stop() error = %v", err)
			}
			waitForStoppedSession(t, manager, resumed)
		})

		if got := resumed.Info().WorkspaceID; got != workspaceID {
			t.Fatalf("Resume() workspace id = %q, want %q", got, workspaceID)
		}
		if got, want := resumed.Info().Workspace, canonicalWorkspaceRoot; got != want {
			t.Fatalf("Resume() workspace root = %q, want %q", got, want)
		}
		if got := readMeta(t, resumed.MetaPath()).WorkspaceID; got != workspaceID {
			t.Fatalf("meta workspace id = %q, want %q", got, workspaceID)
		}
	})
}

func TestManagerIntegrationCrashRecoveryRejectsDeadRuntimeAttachment(t *testing.T) {
	h := newRealACPIntegrationHarness(t, sessionStopHelperCommand(t))

	session := createSession(t, h)
	events, err := h.manager.Prompt(testutil.Context(t), session.ID, "bind before crash")
	if err != nil {
		t.Fatalf("Prompt(): %v", err)
	}
	_ = collectEvents(t, events)
	meta := readMeta(t, session.MetaPath())
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("Stop() error = %v", err)
	}
	waitForStoppedSession(t, h.manager, session)

	// A recorded agent failure must remain distinct from an interrupted daemon.
	meta.Failure = &store.SessionFailure{Kind: store.FailureProcess, Summary: resumeStopDetailAgentCrashed}
	meta.State = string(StateActive)
	meta.StopReason = nil
	meta.StopDetail = ""
	if err := store.WriteSessionMeta(session.MetaPath(), &meta); err != nil {
		t.Fatalf("WriteSessionMeta() error = %v", err)
	}

	h.manager = newManagerWithHarness(t, h, WithDriver(NewACPDriverAdapter(newIntegrationACPDriver(
		acp.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		acp.WithStopTimeout(100*time.Millisecond),
	))))
	cleanupTestManager(t, h.manager)
	if err := h.manager.RecoverPendingStops(testutil.Context(t)); err != nil {
		t.Fatalf("RecoverPendingStops(): %v", err)
	}

	if _, err := h.manager.Resume(testutil.Context(t), session.ID); !errors.Is(err, store.ErrSessionNotAttachable) {
		t.Fatalf("Resume(crashed runtime) error = %v, want ErrSessionNotAttachable", err)
	}
	if _, exists := h.manager.Get(session.ID); exists {
		t.Fatal("Resume materialized a dead runtime")
	}
	meta = readMeta(t, session.MetaPath())
	if meta.StopReason == nil || *meta.StopReason != store.StopAgentCrashed ||
		meta.StopDetail != resumeStopDetailAgentCrashed {
		t.Fatalf(
			"crash classification = %v/%q, want agent_crashed/%q",
			meta.StopReason,
			meta.StopDetail,
			resumeStopDetailAgentCrashed,
		)
	}
}

func TestManagerIntegrationFullStopResumeStopPersistsStopReasons(t *testing.T) {
	// Invariant: a stopped process with a healthy, partially checkpointed WAL can settle or be removed.
	// Owner: manager recovery integration; the storage suite owns owner/sidecar isolation.
	for _, action := range []string{"stop", "boot", "remove", "cleared-identity"} {
		t.Run("Should recover partial checkpoint through "+action, func(t *testing.T) {
			h := newRealACPIntegrationHarness(t, sessionStopHelperCommand(t))
			active := createSession(t, h)
			meta := readMeta(t, active.MetaPath())
			if err := h.manager.Stop(t.Context(), active.ID); err != nil {
				t.Fatal(err)
			}
			before := readStoredEvents(t, active)
			leavePartialCheckpointFixture(t, active.DBPath())
			if action == "cleared-identity" {
				meta = readMeta(t, active.MetaPath())
				meta.StopVerificationFailed = true
			}
			meta.State = string(StateStopping)
			meta.StopReason = new(store.StopAgentCrashed)
			meta.StopDetail = "agent process exited"
			if err := store.WriteSessionMeta(active.MetaPath(), &meta); err != nil {
				t.Fatal(err)
			}
			restarted := newManagerWithHarness(t, h)
			cleanupTestManager(t, restarted)
			var err error
			switch action {
			case "stop", "cleared-identity":
				err = restarted.Stop(t.Context(), active.ID)
			case "boot":
				err = restarted.RecoverPendingStops(t.Context())
			case "remove":
				err = restarted.Delete(t.Context(), active.ID)
			}
			if err != nil {
				t.Fatalf("%s with partial checkpoint: %v", action, err)
			}
			if action == "remove" {
				if _, err := os.Stat(active.MetaPath()); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("session remains after removal: %v", err)
				}
				return
			}
			if got := readMeta(t, active.MetaPath()).State; got != string(StateStopped) {
				t.Fatalf("recovered state = %s", got)
			}
			after := readStoredEvents(t, active)
			for _, retained := range before {
				if !slices.ContainsFunc(after, func(event store.SessionEvent) bool { return event.ID == retained.ID }) {
					t.Fatalf("recovery lost event %s", retained.ID)
				}
			}
		})
	}
	h := newRealACPIntegrationHarness(t, sessionStopHelperCommand(t))

	session := createSession(t, h)
	if err := h.manager.Stop(testutil.Context(t), session.ID); err != nil {
		t.Fatalf("first Stop() error = %v", err)
	}
	waitForStoppedSession(t, h.manager, session)

	resumed, err := h.manager.Resume(testutil.Context(t), session.ID)
	if err != nil {
		t.Fatalf("Resume() error = %v", err)
	}
	if err := h.manager.Stop(testutil.Context(t), resumed.ID); err != nil {
		t.Fatalf("second Stop() error = %v", err)
	}
	waitForStoppedSession(t, h.manager, resumed)

	meta := readMeta(t, resumed.MetaPath())
	if meta.StopReason == nil {
		t.Fatal("meta.StopReason = nil, want non-nil")
	}
	if *meta.StopReason != store.StopUserCanceled {
		t.Fatalf("meta.StopReason = %q, want %q", *meta.StopReason, store.StopUserCanceled)
	}

	events := readStoredEvents(t, resumed)
	if got := countEventType(events, EventTypeSessionStopped); got != 2 {
		t.Fatalf("session_stopped events = %d, want 2", got)
	}
	stopReasons := make([]string, 0, 2)
	for _, event := range events {
		if event.Type != EventTypeSessionStopped {
			continue
		}
		payload := decodeStoredEventPayload(t, event)
		stopReasons = append(stopReasons, payload["stop_reason"].(string))
	}
	if got, want := len(stopReasons), 2; got != want {
		t.Fatalf("stop reason payload count = %d, want %d", got, want)
	}
	for index, reason := range stopReasons {
		if reason != string(store.StopUserCanceled) {
			t.Fatalf("stop reason payload %d = %q, want %q", index, reason, store.StopUserCanceled)
		}
	}
}

func leavePartialCheckpointFixture(t *testing.T, path string) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	db.SetMaxOpenConns(1)
	for _, query := range []string{"PRAGMA journal_mode=WAL", "PRAGMA wal_autocheckpoint=0", "PRAGMA wal_checkpoint(TRUNCATE)"} {
		if _, err := db.ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 100 {
		if _, err := db.ExecContext(
			t.Context(),
			fmt.Sprintf("CREATE TABLE checkpoint_fixture_%d (value BLOB)", i),
		); err != nil {
			t.Fatal(err)
		}
	}
	main, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wal, err := os.ReadFile(path + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	pageSize := int(binary.BigEndian.Uint32(wal[8:12]))
	for offset := 32; offset+24+pageSize <= len(wal); offset += 24 + pageSize {
		if binary.BigEndian.Uint32(wal[offset:offset+4]) == 1 {
			copy(main[:pageSize], wal[offset+24:offset+24+pageSize])
		}
	}
	for suffix, contents := range map[string][]byte{"": main, "-wal": wal} {
		if err := os.WriteFile(path+suffix, contents, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func newRealACPIntegrationHarness(t *testing.T, command string, options ...Option) *harness {
	t.Helper()

	h := newHarness(t)
	h.cfg.Providers[acpmock.ProviderName] = acpmock.ProviderConfig(command)
	driver := newIntegrationACPDriver(
		acp.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
		acp.WithStopTimeout(100*time.Millisecond),
	)
	h.resolver.upsert(&workspacepkg.ResolvedWorkspace{
		ID:      h.workspaceID,
		RootDir: h.workspace,
		Name:    h.workspaceName,
		Config:  h.cfg,
		Agents: []compozyconfig.AgentDef{{
			Name:     "coder",
			Provider: acpmock.ProviderName,
			Command:  command,
			Prompt:   "You are a coding assistant.",
		}},
	})
	h.manager = newManagerWithHarness(t, h, append([]Option{WithDriver(NewACPDriverAdapter(driver))}, options...)...)
	return h
}

func newIntegrationACPDriver(options ...acp.Option) *acp.Driver {
	base := []acp.Option{acp.WithProviderPreStarter(providers.NewPreStarter())}
	return acp.New(append(base, options...)...)
}

func waitForStoppedSession(t *testing.T, manager *Manager, sess *Session) {
	t.Helper()
	if _, ok := manager.Get(sess.ID); ok {
		t.Fatalf("Get(%q) found session after Stop returned", sess.ID)
	}
	if got := readMeta(t, sess.MetaPath()).State; got != string(StateStopped) {
		t.Fatalf("meta.State = %q, want %q", got, StateStopped)
	}
}

func sessionStopWrapperCommand(t *testing.T, pidFile string) string {
	t.Helper()

	bin, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}

	return shellquote.Join(
		"env",
		testSessionStopHelperEnvKey+"=1",
		testSessionStopWrapperEnvKey+"=1",
		testSessionStopWrapperPIDFile+"="+pidFile,
		bin,
		"-test.run=TestSessionStopACPWrapperProcess",
	)
}

func sessionStopHelperCommand(t *testing.T) string {
	t.Helper()

	bin, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() error = %v", err)
	}

	return shellquote.Join(
		"env",
		testSessionStopHelperEnvKey+"=1",
		bin,
		"-test.run=TestSessionStopACPHelperProcess",
	)
}

func writeSessionIntegrationAgentDef(t *testing.T, homePaths compozyconfig.HomePaths, name string, command string) {
	t.Helper()

	path := filepath.Join(homePaths.AgentsDir, name, "AGENT.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll(agent dir) error = %v", err)
	}
	contents := strings.Join([]string{
		"---",
		"name: " + name,
		"provider: " + acpmock.ProviderName,
		"command: " + command,
		"---",
		"You are a coding assistant.",
		"",
	}, "\n")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile(agent def) error = %v", err)
	}
}

func resolveIntegrationWorkspaceRoot(t *testing.T, path string) string {
	t.Helper()

	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return normalizeResolverPath(path)
	}
	return normalizeResolverPath(resolved)
}

func waitForSessionStopWrapperChildPID(t *testing.T, path string) int {
	t.Helper()

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			text := strings.TrimSpace(string(data))
			if text == "" {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			pid, convErr := strconv.Atoi(text)
			if convErr != nil {
				t.Fatalf("strconv.Atoi(%q) error = %v", string(data), convErr)
			}
			if pid <= 0 {
				t.Fatalf("wrapper child pid = %d, want > 0", pid)
			}
			return pid
		}
		if !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("os.ReadFile(%q) error = %v", path, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("timed out waiting for wrapper child pid file %q", path)
	return 0
}

func waitForSessionStopProcessExit(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()

	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !sessionStopProcessAlive(pid) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}

	t.Fatalf("process %d is still alive after %v", pid, timeout)
}

func sessionStopProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}

	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

type permissionLifetimeACPAgent struct {
	sessionStopACPAgent
	conn *acpsdk.AgentSideConnection
}

func (a *permissionLifetimeACPAgent) Prompt(
	ctx context.Context,
	req acpsdk.PromptRequest,
) (acpsdk.PromptResponse, error) {
	response, err := a.conn.RequestPermission(ctx, acpsdk.RequestPermissionRequest{
		SessionId: req.SessionId,
		ToolCall: acpsdk.ToolCallUpdate{
			ToolCallId: "provider-permission",
			Title:      acpsdk.PatchSet("Run operation"),
			Kind:       acpsdk.PatchSet(acpsdk.ToolKindExecute),
		},
		Options: []acpsdk.PermissionOption{
			{OptionId: "allow", Name: "Allow", Kind: acpsdk.PermissionOptionKindAllowOnce},
			{OptionId: "reject", Name: "Reject", Kind: acpsdk.PermissionOptionKindRejectOnce},
		},
	})
	if err != nil {
		return acpsdk.PromptResponse{}, err
	}
	if response.Outcome.Selected != nil && response.Outcome.Selected.OptionId == "allow" {
		if err := os.WriteFile(os.Getenv("COMPOZY_TEST_PERMISSION_EFFECT"), []byte("executed"), 0o600); err != nil {
			return acpsdk.PromptResponse{}, err
		}
	}
	return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonEndTurn}, nil
}

type sessionStopACPAgent struct{}

func (sessionStopACPAgent) Authenticate(
	context.Context,
	acpsdk.AuthenticateRequest,
) (acpsdk.AuthenticateResponse, error) {
	return acpsdk.AuthenticateResponse{}, nil
}

func (sessionStopACPAgent) Logout(context.Context, acpsdk.LogoutRequest) (acpsdk.LogoutResponse, error) {
	return acpsdk.LogoutResponse{}, nil
}

func (sessionStopACPAgent) Initialize(context.Context, acpsdk.InitializeRequest) (acpsdk.InitializeResponse, error) {
	return acpsdk.InitializeResponse{
		ProtocolVersion: acpsdk.ProtocolVersionNumber,
		AgentCapabilities: acpsdk.AgentCapabilities{
			LoadSession: true,
		},
		AuthMethods: []acpsdk.AuthMethod{},
	}, nil
}

func (sessionStopACPAgent) Cancel(context.Context, acpsdk.CancelNotification) error {
	return nil
}

func (sessionStopACPAgent) CloseSession(
	context.Context,
	acpsdk.CloseSessionRequest,
) (acpsdk.CloseSessionResponse, error) {
	return acpsdk.CloseSessionResponse{}, nil
}

func (sessionStopACPAgent) DeleteSession(
	context.Context,
	acpsdk.DeleteSessionRequest,
) (acpsdk.DeleteSessionResponse, error) {
	return acpsdk.DeleteSessionResponse{}, acpsdk.NewMethodNotFound(acpsdk.AgentMethodSessionDelete)
}

func (sessionStopACPAgent) ListSessions(
	context.Context,
	acpsdk.ListSessionsRequest,
) (acpsdk.ListSessionsResponse, error) {
	return acpsdk.ListSessionsResponse{Sessions: []acpsdk.SessionInfo{}}, nil
}

func (sessionStopACPAgent) NewSession(context.Context, acpsdk.NewSessionRequest) (acpsdk.NewSessionResponse, error) {
	return acpsdk.NewSessionResponse{
		SessionId: "sess-stop-helper",
	}, nil
}

func (sessionStopACPAgent) LoadSession(context.Context, acpsdk.LoadSessionRequest) (acpsdk.LoadSessionResponse, error) {
	return acpsdk.LoadSessionResponse{}, nil
}

func (sessionStopACPAgent) ResumeSession(
	context.Context,
	acpsdk.ResumeSessionRequest,
) (acpsdk.ResumeSessionResponse, error) {
	return acpsdk.ResumeSessionResponse{}, nil
}

func (sessionStopACPAgent) Prompt(context.Context, acpsdk.PromptRequest) (acpsdk.PromptResponse, error) {
	return acpsdk.PromptResponse{
		StopReason: acpsdk.StopReasonEndTurn,
	}, nil
}

func (sessionStopACPAgent) SetSessionMode(
	context.Context,
	acpsdk.SetSessionModeRequest,
) (acpsdk.SetSessionModeResponse, error) {
	return acpsdk.SetSessionModeResponse{}, nil
}

func (sessionStopACPAgent) SetSessionConfigOption(
	context.Context,
	acpsdk.SetSessionConfigOptionRequest,
) (acpsdk.SetSessionConfigOptionResponse, error) {
	return acpsdk.SetSessionConfigOptionResponse{ConfigOptions: []acpsdk.SessionConfigOption{}}, nil
}

// stubbornSessionACPAgent blocks only the first durable prompt across process restarts.
// Routing uses the admission count, independent of rendered prompt text.
type stubbornSessionACPAgent struct {
	sessionStopACPAgent
	path string
}

type stubbornSessionPrompt struct {
	PID  int    `json:"pid"`
	Text string `json:"text"`
}

func (a stubbornSessionACPAgent) Prompt(_ context.Context, req acpsdk.PromptRequest) (acpsdk.PromptResponse, error) {
	file, err := os.OpenFile(a.path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return acpsdk.PromptResponse{}, err
	}
	info, err := file.Stat()
	if err != nil {
		return acpsdk.PromptResponse{}, errors.Join(err, file.Close())
	}
	var text strings.Builder
	for _, block := range req.Prompt {
		if block.Text != nil {
			text.WriteString(block.Text.Text)
		}
	}
	err = json.NewEncoder(file).Encode(stubbornSessionPrompt{PID: os.Getpid(), Text: text.String()})
	if err := errors.Join(err, file.Close()); err != nil {
		return acpsdk.PromptResponse{}, err
	}
	if info.Size() == 0 {
		// This process fixture must ignore request cancellation as well as SIGTERM.
		// Only verified process killing may release its first prompt.
		select {}
	}
	return acpsdk.PromptResponse{StopReason: acpsdk.StopReasonEndTurn}, nil
}

func TestManagerIntegrationSteerFallback(t *testing.T) {
	t.Run("Should escalate an ignored cancellation and rebind before ordered replacement dispatch", func(t *testing.T) {
		t.Parallel()
		path := filepath.Join(t.TempDir(), "prompts.jsonl")
		command := shellquote.Join("env", "COMPOZY_TEST_STUBBORN_PROMPTS="+path) + " " + sessionStopHelperCommand(t)
		h := newRealACPIntegrationHarness(t, command)
		queue := openManagerInputQueueStore(t)
		h.manager = newManagerWithHarness(
			t,
			h,
			WithDriver(h.manager.driver),
			WithSessionBusyInputConfig(compozyconfig.SessionBusyInputConfig{SteerBoundaryTimeout: 0}),
			WithSessionInputQueueStore(queue),
			WithSessionStopConfig(compozyconfig.SessionStopConfig{CooperativeGrace: 20 * time.Millisecond}),
		)
		registerManagerInputQueueWorkspace(t, queue, h)
		sess := createSession(t, h)
		registerManagerInputQueueSession(t, queue, h, sess)
		t.Cleanup(func() {
			if err := h.manager.Stop(context.Background(), sess.ID); err != nil {
				t.Errorf("cleanup Stop: %v", err)
			}
		})
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		active, err := h.manager.SendPrompt(ctx, sess.ID, SendPromptOpts{Message: "active prompt"})
		if err != nil {
			t.Fatal(err)
		}
		first := waitForStubbornSessionPrompts(ctx, t, path, 1)
		turnID := sess.CurrentTurnID()
		if _, err := h.manager.SendPrompt(
			ctx,
			sess.ID,
			SendPromptOpts{Message: "queued later", Mode: BusyInputModeQueue},
		); err != nil {
			t.Fatal(err)
		}
		result, err := h.manager.SendPrompt(
			ctx,
			sess.ID,
			SendPromptOpts{Message: "change direction", Mode: BusyInputModeSteer},
		)
		if err != nil || result.SteerDelivery != store.SteerDeliveryInterruptFallback {
			t.Fatalf("fallback = %#v, %v", result, err)
		}
		outcome, err := h.manager.AwaitTurnQuiesced(ctx, sess.ID, turnID)
		if err != nil || !outcome.Quiesced || !outcome.Escalated {
			t.Fatalf("cancel outcome = %#v, %v", outcome, err)
		}
		prompts := waitForStubbornSessionPrompts(ctx, t, path, 3)
		collectEvents(t, active.Events)
		if err := h.manager.WaitForPromptDrains(ctx); err != nil {
			t.Fatal(err)
		}
		if len(prompts) != 3 || !promptRequestEndsWith(prompts[1].Text, "change direction") ||
			!promptRequestEndsWith(prompts[2].Text, "queued later") {
			t.Fatalf("prompt order = %#v", prompts)
		}
		if prompts[1].PID == first[0].PID || prompts[2].PID != prompts[1].PID {
			t.Fatalf("process rebind = %#v", prompts)
		}
		waitForSessionStopProcessExit(t, first[0].PID, time.Second)
		if sess.Info().State != StateActive || sess.IsPrompting() {
			t.Fatalf("session after replacement = %#v", sess.Info())
		}
		if got := readMeta(t, sess.MetaPath()).State; got != string(StateActive) {
			t.Fatalf("persisted state = %s", got)
		}
	})
}

func waitForStubbornSessionPrompts(ctx context.Context, t *testing.T, path string, count int) []stubbornSessionPrompt {
	t.Helper()
	for {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		var prompts []stubbornSessionPrompt
		for line := range strings.SplitSeq(string(data), "\n") {
			if line == "" {
				continue
			}
			var prompt stubbornSessionPrompt
			if err := json.Unmarshal([]byte(line), &prompt); err != nil {
				break
			} // Writer may still be appending the final line.
			prompts = append(prompts, prompt)
		}
		if len(prompts) >= count {
			return prompts
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for %d subprocess prompts: got %d: %v", count, len(prompts), ctx.Err())
			return nil
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestManagerIntegrationSpawnProviderCommandRouting(t *testing.T) {
	t.Parallel()
	t.Run("Should launch inherited and explicit native routes and preserve routing on resume", func(t *testing.T) {
		t.Parallel()
		routes := t.TempDir()
		commands := map[string]string{}
		for _, account := range []string{"a", "b", "c"} {
			directory := filepath.Join(routes, account)
			if err := os.MkdirAll(directory, 0o700); err != nil {
				t.Fatal(err)
			}
			wrapper := filepath.Join(directory, "provider")
			script := "#!/bin/sh\n" + "touch " + shellquote.Join(
				directory,
			) + "/\"$COMPOZY_SESSION_ID\"\nexec " + sessionStopHelperCommand(
				t,
			) + "\n"
			if err := os.WriteFile(wrapper, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			commands[account] = shellquote.Join(wrapper)
		}
		h := newRealACPIntegrationHarness(t, commands["a"])
		workspace, err := h.resolver.Resolve(t.Context(), h.workspaceID)
		if err != nil {
			t.Fatal(err)
		}
		provider := acpmock.ProviderConfig(commands["a"])
		provider.AuthMode = compozyconfig.ProviderAuthModeNativeCLI
		provider.NoneSecurity = ""
		workspace.Config.Providers[acpmock.ProviderName] = provider
		workspace.Agents = []compozyconfig.AgentDef{
			{Name: "parent", Provider: acpmock.ProviderName, Command: commands["b"], Prompt: "Delegate."},
			{Name: "child", Provider: acpmock.ProviderName, Prompt: "Review."},
			{Name: "explicit", Provider: acpmock.ProviderName, Command: commands["c"], Prompt: "Review."},
		}
		h.resolver.upsert(&workspace)
		parent, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "parent", Workspace: h.workspaceID}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stopActiveIntegrationSession(t, h, parent.ID) })
		workspace.Agents[0].Command = commands["c"]
		h.resolver.upsert(&workspace)
		child, err := h.manager.Spawn(
			t.Context(),
			&SpawnOpts{ParentSessionID: parent.ID, AgentName: "child", TTL: time.Minute},
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stopActiveIntegrationSession(t, h, child.ID) })
		explicit, err := h.manager.Spawn(
			t.Context(),
			&SpawnOpts{ParentSessionID: parent.ID, AgentName: "explicit", TTL: time.Minute},
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stopActiveIntegrationSession(t, h, explicit.ID) })
		for _, route := range []struct{ sessionID, account string }{{parent.ID, "b"}, {child.ID, "b"}, {explicit.ID, "c"}} {
			if _, err := os.Stat(filepath.Join(routes, route.account, route.sessionID)); err != nil {
				t.Fatalf("provider route %s/%s was not executed: %v", route.account, route.sessionID, err)
			}
			if _, err := os.Stat(filepath.Join(routes, "a", route.sessionID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("global route unexpectedly executed for %s: %v", route.sessionID, err)
			}
		}
		if err := h.manager.Stop(t.Context(), child.ID); err != nil {
			t.Fatal(err)
		}
		resumed, err := h.manager.Resume(t.Context(), child.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := resumed.providerRoutingSnapshot().Command; got != commands["b"] {
			t.Fatalf("resumed command = %q, want creator launch snapshot", got)
		}
		if err := h.manager.Stop(t.Context(), child.ID); err != nil {
			t.Fatal(err)
		}
		if err := h.manager.Stop(t.Context(), parent.ID); err != nil {
			t.Fatal(err)
		}
		workspace.Agents[0].Command = commands["b"]
		h.resolver.upsert(&workspace)
		resumed, err = h.manager.Resume(t.Context(), child.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got := resumed.providerRoutingSnapshot().Command; got != commands["b"] {
			t.Fatalf("resumed command = %q, want persisted creator route resolution", got)
		}
	})
}

// Invariant: silent startup settles durably and stopping it reaps the owned process tree.
// Owner: session manager; canonical suite: manager_stop_integration_test.go.
func TestManagerIntegrationStalledACPStartup(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"timeout", "stop", "recover"} {
		stop := mode == "stop"
		name := "Should fail silent session creation within the control deadline"
		if stop {
			name = "Should stop a silent session creation and reap its process tree"
		}
		if mode == "recover" {
			name = "Should retry a silent session creation on a fresh process"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			requestFile, childFile := filepath.Join(root, "request.pid"), filepath.Join(root, "child.pid")
			command := "env " + shellquote.Join(
				"COMPOZY_TEST_STALLED_SESSION_NEW="+requestFile,
				"COMPOZY_TEST_STALLED_SESSION_NEW_ONCE="+strconv.FormatBool(mode == "recover"),
			) + " " + sessionStopWrapperCommand(
				t,
				childFile,
			)
			h := newRealACPIntegrationHarness(t, command)
			budget := 2 * time.Second
			if stop {
				budget = time.Minute
			}
			driver := newIntegrationACPDriver(
				acp.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
				acp.WithControlTimeout(budget),
				acp.WithStopTimeout(100*time.Millisecond),
			)
			h.manager = newManagerWithHarness(t, h, WithDriver(NewACPDriverAdapter(driver)))
			created := make(chan error, 1)
			go func() {
				_, err := h.manager.Create(t.Context(), new(CreateOpts{AgentName: "coder", Workspace: h.workspaceID}))
				created <- err
			}()
			childPID := waitForSessionStopWrapperChildPID(t, requestFile)
			wrapperChildPID := waitForSessionStopWrapperChildPID(t, childFile)
			wrapperPID, err := syscall.Getpgid(childPID)
			if err != nil {
				t.Fatal(err)
			}
			if childPID != wrapperChildPID {
				t.Fatalf("request PID = %d, wrapper child = %d", childPID, wrapperChildPID)
			}
			active, ok := h.manager.Get("sess-1")
			if !ok {
				t.Fatal("starting session is missing")
			}
			if stop {
				if err := h.manager.Stop(t.Context(), active.ID); err != nil {
					t.Fatalf("Stop() error = %v", err)
				}
			}
			select {
			case err := <-created:
				if stop || mode == "recover" {
					// A requested stop settles the accepted creation successfully.
					if err != nil {
						t.Fatalf("Create() after requested stop: %v", err)
					}
				} else {
					if !errors.Is(err, context.DeadlineExceeded) {
						t.Fatalf("Create() error = %v, want deadline exceeded", err)
					}
					if !strings.Contains(err.Error(), "session/new") ||
						!strings.Contains(err.Error(), acpmock.ProviderName) {
						t.Fatalf("Create() error missing ACP stage/provider: %v", err)
					}
				}
			case <-time.After(8 * time.Second):
				t.Fatal("startup did not settle")
			}
			waitForSessionStopProcessExit(t, childPID, time.Second)
			waitForSessionStopProcessExit(t, wrapperPID, time.Second)

			records, err := os.ReadFile(requestFile + ".attempts")
			if err != nil {
				t.Fatal(err)
			}
			attempts := strings.Fields(string(records))
			wantAttempts := 2
			if stop {
				wantAttempts = 1
			}
			if len(attempts) != wantAttempts {
				t.Fatalf("startup attempts = %d, want %d", len(attempts), wantAttempts)
			}
			if mode == "recover" {
				if active.processHandle() == nil {
					t.Fatal("recovered session has no process")
				}
				if err := h.manager.Stop(t.Context(), active.ID); err != nil {
					t.Fatal(err)
				}
			}
			for _, record := range attempts {
				for id := range strings.SplitSeq(record, ",") {
					pid, err := strconv.Atoi(id)
					if err != nil {
						t.Fatal(err)
					}
					waitForSessionStopProcessExit(t, pid, time.Second)
				}
			}
			if state := readMeta(t, active.MetaPath()).State; state != string(StateStopped) {
				t.Fatalf("persisted state = %q, want stopped", state)
			}
		})
	}
}

type stalledSessionACPAgent struct {
	sessionStopACPAgent
	path string
}

func (a stalledSessionACPAgent) NewSession(
	context.Context,
	acpsdk.NewSessionRequest,
) (acpsdk.NewSessionResponse, error) {
	pgid, err := syscall.Getpgid(os.Getpid())
	if err != nil {
		return acpsdk.NewSessionResponse{}, err
	}
	f, err := os.OpenFile(a.path+".attempts", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return acpsdk.NewSessionResponse{}, err
	}
	_, writeErr := fmt.Fprintf(f, "%d,%d\n", os.Getpid(), pgid)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return acpsdk.NewSessionResponse{}, err
	}
	marker, err := os.OpenFile(a.path+".first", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) && os.Getenv("COMPOZY_TEST_STALLED_SESSION_NEW_ONCE") == "true" {
		return acpsdk.NewSessionResponse{SessionId: "recovered-session"}, nil
	}
	if err == nil {
		if err := marker.Close(); err != nil {
			return acpsdk.NewSessionResponse{}, err
		}
	} else if !errors.Is(err, os.ErrExist) {
		return acpsdk.NewSessionResponse{}, err
	}
	if err := os.WriteFile(a.path, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		return acpsdk.NewSessionResponse{}, err
	}
	select {}
}
