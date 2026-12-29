//go:build integration && !windows

package daemon

import (
	"bytes"
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	compozycontract "github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/credential"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/redact"
	"github.com/compozy/compozy/internal/store"
	terminalpkg "github.com/compozy/compozy/internal/terminal"
	terminalpty "github.com/compozy/compozy/internal/terminal/pty"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	e2etest "github.com/compozy/compozy/internal/testutil/e2e"
	_ "modernc.org/sqlite"
)

const (
	plantedRedactionSecret = "sk-ant-api03-compozyredactionfixture1234567890"
	loopRedactionSecret    = "compozy_claim_LOOP_REDACTION_SECRET_1234567890"
	// A gate command does not receive a variable whose name marks a credential.
	loopRedactionEnv      = "COMPOZY_E2E_LOOP_REDACTION_SAMPLE"
	loopRedactionWorker   = "loop-redaction-worker"
	wantClaimTokenHash    = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	wantEnvelopeSessionID = "550e8400-e29b-41d4-a716-446655440000"
	wantEnvelopeRunID     = "62f82910-18ca-4f2e-aa4a-54dcde9fe761"
)

func TestDaemonE2ERedactsAgentOutputBeforeStreamingAndDurableAppend(t *testing.T) {
	t.Parallel()
	t.Run("Should redact before SSE history logs and both durable appends", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)
		testDaemonRedactionBoundary(t)
	})
	t.Run("Should redact Loop verdict diagnostics across every public and durable surface", func(t *testing.T) {
		t.Parallel()
		acpmock.RequireDriver(t)
		testLoopVerdictRedactionBoundary(t)
	})
}

func testLoopVerdictRedactionBoundary(t *testing.T) {
	t.Helper()
	fixturePath := mockFixturePath(t, "loop_generation_feedback_fixture.json")
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		Env: map[string]string{loopRedactionEnv: loopRedactionSecret},
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath: fixturePath, FixtureAgent: "redaction_worker", AgentName: loopRedactionWorker,
		}},
	})
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()

	definition := loopVerdictRedactionDefinition()
	createLoopViaHTTP(t, ctx, harness, definition)
	run := runFeedbackLoopViaHTTP(t, ctx, harness, definition)
	waitForLoopRunStatus(t, ctx, harness, run.ID, compozycontract.LoopRunStatusExhausted)

	sqlRows, err := querySQLiteText(
		harness.HomePaths.DatabaseFile,
		"SELECT blocking_issues_json || char(10) || criteria_json FROM loop_gate_verdicts WHERE loop_run_id = ? ORDER BY generation",
		run.ID,
	)
	if err != nil {
		t.Fatalf("query Loop verdict rows error = %v", err)
	}
	assertLoopVerdictRedacted(t, "loop_gate_verdicts rows", sqlRows, true)

	statusPath := "/api/workspaces/" + url.PathEscape(harness.WorkspaceID) +
		"/loop-runs/" + url.PathEscape(run.ID)
	var httpDetail compozycontract.LoopRunResponse
	if err := harness.HTTPJSON(ctx, http.MethodGet, statusPath, nil, &httpDetail); err != nil {
		t.Fatalf("HTTP Loop status error = %v", err)
	}
	assertLoopVerdictRedactedJSON(t, "HTTP Loop status", httpDetail, true)

	var udsDetail compozycontract.LoopRunResponse
	if err := harness.UDSJSON(ctx, http.MethodGet, statusPath, nil, &udsDetail); err != nil {
		t.Fatalf("UDS Loop status error = %v", err)
	}
	assertLoopVerdictRedactedJSON(t, "UDS Loop status", udsDetail, true)

	stdout, stderr, err := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"loop", "status", "--workspace", harness.WorkspaceID, "--run-id", run.ID, "-o", "json",
	)
	if err != nil {
		t.Fatalf("CLI Loop status error = %v; stderr=%s", err, stderr)
	}
	assertLoopVerdictRedacted(t, "CLI Loop status", stdout+stderr, true)

	nativeDetail := invokeLoopRuntimeNativeStatus(t, ctx, harness, harness.WorkspaceID, run.ID)
	assertLoopVerdictRedactedJSON(t, "native Loop status", nativeDetail, true)

	events := readLoopRunSSEUntil(
		t,
		ctx,
		harness,
		loopRunEventsPath(harness.WorkspaceID, run.ID, 0),
		func(events []loopRunSSEEvent) bool {
			count := 0
			for _, event := range events {
				if event.Kind == compozycontract.LoopRunEventGateVerdict {
					count++
				}
			}
			return count >= 2
		},
	)
	assertLoopVerdictRedactedJSON(t, "Loop SSE replay", events, true)

	registration, ok := harness.MockAgentRegistration(loopRedactionWorker)
	if !ok {
		t.Fatalf("MockAgentRegistration(%q) missing", loopRedactionWorker)
	}
	diagnostics, err := acpmock.ReadDiagnostics(registration.DiagnosticsPath)
	if err != nil {
		t.Fatalf("ReadDiagnostics(%q) error = %v", registration.DiagnosticsPath, err)
	}
	assertLoopVerdictRedactedJSON(t, "previous namespace prompt", acpmock.PromptDiagnostics(diagnostics), true)

	logPayload, err := os.ReadFile(harness.HomePaths.LogFile)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", harness.HomePaths.LogFile, err)
	}
	assertLoopVerdictRedacted(t, "structured Loop logs", string(logPayload), false)
	assertNoSecretInTree(t, harness.HomePaths.HomeDir, loopRedactionSecret, "Loop claim token")
}

func loopVerdictRedactionDefinition() compozycontract.LoopDefinitionDocument {
	definition := feedbackBaseDefinition("loop-verdict-redaction", "redaction draft", 2)
	definition.Graph.Nodes[0].Params["agent"] = loopRedactionWorker
	shouldRepair := dsl.Node{
		ID: "should_repair", Class: dsl.NodeClassControl, Kind: "branch",
		Condition: "generation > 1",
	}
	repair := definition.Graph.Nodes[0]
	repair.ID = "repair"
	repair.Params = map[string]any{
		"agent":  loopRedactionWorker,
		"prompt": `repair {{ toJson .previous.verdicts.contract.criteria }}`,
		"output_schema": map[string]any{
			"type": "object", "required": []any{"summary", "value"},
			"properties": map[string]any{
				"summary": map[string]any{"type": "string"},
				"value":   map[string]any{"type": "string"},
			},
		},
	}
	definition.Graph.Nodes = append(definition.Graph.Nodes, shouldRepair, repair)
	definition.Graph.Edges = []dsl.Edge{{From: "should_repair", To: "repair"}}
	// This gate intentionally always rejects so every public surface carries redacted diagnostics.
	definition.Contract.Verification = []dsl.GateCriterion{{
		ID:       "claim_guard",
		Type:     "command",
		Check:    `printf '%s' "$` + loopRedactionEnv + `"`,
		Expect:   "stdout_contains",
		Contains: "expected-redaction-sentinel",
	}}
	return definition
}

func assertLoopVerdictRedactedJSON(t testing.TB, source string, value any, requireMarker bool) {
	t.Helper()
	payload, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal(%s) error = %v", source, err)
	}
	assertLoopVerdictRedacted(t, source, string(payload), requireMarker)
}

func assertLoopVerdictRedacted(t testing.TB, source string, payload string, requireMarker bool) {
	t.Helper()
	if strings.Contains(payload, loopRedactionSecret) {
		t.Fatalf("%s leaked Loop claim token: %s", source, payload)
	}
	if requireMarker && !strings.Contains(payload, "compozy_claim_[REDACTED]") {
		t.Fatalf("%s missing Loop claim-token redaction marker: %s", source, payload)
	}
}

func testDaemonRedactionBoundary(t *testing.T) {
	t.Helper()
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{
		MockAgents: []e2etest.MockAgentSpec{{
			FixturePath:  mockFixturePath(t, "redaction_fixture.json"),
			FixtureAgent: "redaction-probe",
			AgentName:    "redaction-probe",
		}},
	})

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	session := createFixtureBackedSession(t, ctx, harness, "redaction-probe", "redaction-boundary")
	stream, err := harness.PromptSessionHTTP(ctx, session.ID, "emit redaction evidence")
	if err != nil {
		t.Fatalf("PromptSessionHTTP() error = %v", err)
	}
	assertRedactedBoundaryPayload(t, "HTTP SSE stream", joinedSSEPayload(stream), true)

	events, err := harness.SessionEvents(ctx, session.ID)
	if err != nil {
		t.Fatalf("SessionEvents() error = %v", err)
	}
	eventsPayload, err := json.Marshal(events)
	if err != nil {
		t.Fatalf("json.Marshal(events) error = %v", err)
	}
	assertRedactedBoundaryPayload(t, "history events", string(eventsPayload), true)

	transcript, err := harness.SessionTranscript(ctx, session.ID)
	if err != nil {
		t.Fatalf("SessionTranscript() error = %v", err)
	}
	transcriptPayload, err := json.Marshal(transcript)
	if err != nil {
		t.Fatalf("json.Marshal(transcript) error = %v", err)
	}
	assertRedactedBoundaryPayload(t, "history transcript", string(transcriptPayload), true)

	sessionDBPath := filepath.Join(harness.HomePaths.SessionsDir, session.ID, store.SessionDatabaseName)
	waitForRuntimeCondition(t, "redacted runtime ledger append", 5*time.Second, func() bool {
		payload, readErr := querySQLiteText(
			harness.HomePaths.DatabaseFile+".telemetry.db",
			"SELECT COALESCE(summary, '') || char(10) || content_json FROM event_summaries WHERE session_id = ?",
			session.ID,
		)
		return readErr == nil && strings.Contains(payload, redact.Marker)
	})

	runtimeRows, err := querySQLiteText(
		harness.HomePaths.DatabaseFile+".telemetry.db",
		"SELECT COALESCE(summary, '') || char(10) || content_json FROM event_summaries WHERE session_id = ?",
		session.ID,
	)
	if err != nil {
		t.Fatalf("query runtime event summaries error = %v", err)
	}
	assertRedactedBoundaryPayload(t, "compozy.db event summaries", runtimeRows, true)

	sessionRows, err := querySQLiteText(sessionDBPath, "SELECT content FROM events ORDER BY sequence")
	if err != nil {
		t.Fatalf("query events.db rows error = %v", err)
	}
	assertRedactedBoundaryPayload(t, "events.db rows", sessionRows, true)
	for name, value := range map[string]string{
		"claim_token_hash": wantClaimTokenHash,
		"session_id":       wantEnvelopeSessionID,
		"run_id":           wantEnvelopeRunID,
	} {
		if !strings.Contains(sessionRows, value) {
			t.Fatalf("events.db rows missing intact %s %q: %s", name, value, sessionRows)
		}
	}

	logPayload, err := os.ReadFile(harness.HomePaths.LogFile)
	if err != nil {
		t.Fatalf("os.ReadFile(%q) error = %v", harness.HomePaths.LogFile, err)
	}
	assertRedactedBoundaryPayload(t, "structured log sink", string(logPayload), false)
	assertNoRawSecretInTree(t, harness.HomePaths.HomeDir)
}

func joinedSSEPayload(stream []e2etest.SSEEvent) string {
	var payload strings.Builder
	for _, event := range stream {
		payload.WriteString(event.Event)
		payload.WriteByte('\n')
		payload.Write(event.Data)
		payload.WriteByte('\n')
	}
	return payload.String()
}

func assertRedactedBoundaryPayload(t testing.TB, source string, payload string, requireMarker bool) {
	t.Helper()
	if strings.Contains(payload, plantedRedactionSecret) {
		t.Fatalf("%s leaked planted secret: %s", source, payload)
	}
	if requireMarker && !strings.Contains(payload, redact.Marker) {
		t.Fatalf("%s missing redaction marker: %s", source, payload)
	}
}

func assertNoRawSecretInTree(t testing.TB, root string) {
	t.Helper()
	assertNoSecretInTree(t, root, plantedRedactionSecret, "planted secret")
}

func assertNoSecretInTree(t testing.TB, root string, rawSecret string, secretLabel string) {
	t.Helper()
	secret := []byte(rawSecret)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return fmt.Errorf("walk %q: %w", path, walkErr)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		payload, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %q: %w", path, err)
		}
		if bytes.Contains(payload, secret) {
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return fmt.Errorf("resolve leaked artifact path %q: %w", path, err)
			}
			return fmt.Errorf("raw %s found in %q", secretLabel, relative)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("harness artifact scan error = %v", err)
	}
}

func querySQLiteText(path string, query string, args ...any) (string, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return "", fmt.Errorf("open sqlite %q: %w", path, err)
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		closeErr := db.Close()
		return "", errors.Join(fmt.Errorf("query sqlite %q: %w", path, err), closeErr)
	}

	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			rowsCloseErr := rows.Close()
			dbCloseErr := db.Close()
			return "", errors.Join(fmt.Errorf("scan sqlite %q: %w", path, err), rowsCloseErr, dbCloseErr)
		}
		values = append(values, value)
	}
	iterationErr := rows.Err()
	rowsCloseErr := rows.Close()
	dbCloseErr := db.Close()
	if err := errors.Join(iterationErr, rowsCloseErr, dbCloseErr); err != nil {
		return "", fmt.Errorf("close sqlite query %q: %w", path, err)
	}
	return strings.Join(values, "\n"), nil
}

// IT-009. Use the terminal result after removal, when the dynamic redaction registration has ended.
func TestDaemonE2ETerminalCredentialBoundaries(t *testing.T) {
	t.Parallel()
	acpmock.RequireDriver(t)
	evidence := runTerminalCredentialProbe(t, credentialFixture{})
	fixture, err := os.ReadFile(mockFixturePath(t, "redaction_fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	fixture = bytes.Replace(fixture, []byte("\"user_text\""), []byte("\"user_text_contains\""), 1)
	path := filepath.Join(t.TempDir(), "probe.json")
	if err := os.WriteFile(path, fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	const agent = "redaction-probe"
	harness := e2etest.StartRuntimeHarness(t, &e2etest.RuntimeHarnessOptions{MockAgents: []e2etest.MockAgentSpec{{
		FixturePath: path, FixtureAgent: agent, AgentName: agent,
	}}})
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	sess := createFixtureBackedSession(t, ctx, harness, agent, "terminal-credential-boundary")
	stream, err := harness.PromptSessionHTTP(ctx, sess.ID, "emit redaction evidence\n"+evidence)
	if err != nil {
		t.Fatal(err)
	}
	assertTerminalCredentialAbsent(t, "session stream", []byte(joinedSSEPayload(stream)))
	records, err := acpmock.ReadDiagnostics(harness.MockAgents[agent].DiagnosticsPath)
	if err != nil {
		t.Fatal(err)
	}
	var prompts strings.Builder
	for _, r := range acpmock.PromptDiagnostics(records) {
		prompts.WriteString(r.Prompt)
	}
	transcript, err := harness.SessionTranscript(ctx, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(transcript)
	if err != nil {
		t.Fatal(err)
	}
	for name, b := range map[string][]byte{"mock provider input": []byte(prompts.String()), "transcript": payload} {
		assertTerminalCredentialAbsent(t, name, b)
		if !bytes.Contains(b, []byte("[REDACTED]|[REDACTED]")) {
			t.Fatalf("missing terminal evidence in %s", name)
		}
	}
	rows, err := querySQLiteText(
		filepath.Join(harness.HomePaths.SessionsDir, sess.ID, store.SessionDatabaseName),
		"SELECT content FROM events ORDER BY sequence",
	)
	if err != nil {
		t.Fatal(err)
	}
	assertTerminalCredentialAbsent(t, "session database", []byte(rows))
	logData, err := os.ReadFile(harness.HomePaths.LogFile)
	if err != nil {
		t.Fatal(err)
	}
	assertTerminalCredentialAbsent(t, "daemon logs", logData)
	bundle := filepath.Join(t.TempDir(), "support.tar.gz")
	if _, _, err := harness.CLI.RunInDir(
		ctx,
		harness.WorkspaceRoot,
		"support",
		"bundle",
		"--yes",
		"--output",
		bundle,
		"--json",
	); err != nil {
		t.Fatal(err)
	}
	archive, err := os.ReadFile(bundle)
	if err != nil {
		t.Fatal(err)
	}
	reader, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		t.Fatal(err)
	}
	contents, err := io.ReadAll(reader)
	if err := errors.Join(err, reader.Close()); err != nil {
		t.Fatal(err)
	}
	assertTerminalCredentialAbsent(t, "support bundle", contents)
	for _, value := range []string{probeInput, probePrompt, probeEnv} {
		assertNoSecretInTree(t, harness.HomePaths.HomeDir, value, "terminal credential")
	}
}

// The process boundary supplies creation facts. Approval, delivery and history use the daemon engine.
type receiptStarter struct {
	failure   error
	attempts  int
	failInput bool
}

func (p *receiptStarter) Start(ctx context.Context, spec terminalpkg.ProcSpec) (terminalpkg.Proc, error) {
	p.attempts++
	if p.failure != nil {
		return nil, p.failure
	}
	proc, err := terminalpty.New().Start(ctx, spec)
	if err != nil || !p.failInput {
		return proc, err
	}
	return failedCredentialInput{Proc: proc}, nil
}

type failedCredentialInput struct{ terminalpkg.Proc }

func (failedCredentialInput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
func (p failedCredentialInput) CloseInput() error {
	pipe, ok := p.Proc.(interface{ CloseInput() error })
	if !ok {
		return io.ErrClosedPipe
	}
	return pipe.CloseInput()
}

func newCredentialTerminal(
	t *testing.T,
	opts ...terminalpkg.Option,
) (*terminalpkg.Service, *terminalApprovals, terminalpkg.Actor) {
	t.Helper()
	source := &credentialProbe{root: t.TempDir(), base: credentialFixture{}}
	m, err := terminalpkg.NewManager(
		append(
			opts,
			terminalpkg.WithWorkspaceResolver(source),
			terminalpkg.WithJournal(nativeTerminalJournalStub{}),
		)...)
	if err != nil {
		t.Fatal(err)
	}
	a := newTerminalApprovals(t, t.TempDir(), "ws", source, m)
	actor := terminalpkg.Actor{
		Kind:       terminalpkg.ActorKindAgent,
		ID:         "agent-a",
		SessionID:  a.caller.SessionID,
		ProfileID:  a.caller.ProfileID,
		RunID:      "run-a",
		Generation: 1,
	}
	if err := m.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	return m, a, actor
}

// IT-007. The stored grant and the process layer must agree, including on a retry.
func TestNativeTerminalStoredReceipts(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		failure error
		outcome credential.ReceiptOutcome
		state   string
	}{
		{"Should release a once grant before process creation", &terminalpty.StartError{Err: io.ErrClosedPipe}, credential.NotStarted, "active"},
		{"Should consume a once grant after process creation", &terminalpty.StartError{Started: true, Err: io.ErrClosedPipe}, credential.Delivered, "used"},
		{"Should consume a once grant after an uncertain start", io.ErrUnexpectedEOF, credential.Unknown, "used"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			starter := &receiptStarter{failure: tc.failure}
			m, a, actor := newCredentialTerminal(t, terminalpkg.WithPTY(starter))
			root := a.root
			fields := []credential.FieldBinding{{Ref: probePasswordRef, Env: "KEY"}}
			cmd := credential.Command{Command: "/bin/sh", Args: []string{"-c", "test -n \"$KEY\""}, Cwd: root}
			req := terminalpkg.ExecRequest{
				WS:          "ws",
				Actor:       actor,
				Command:     cmd.Command,
				Args:        cmd.Args,
				Cwd:         root,
				Credentials: fields,
				Approval:    "approved_once",
			}
			grant := a.approve(t, a.request(t, credential.Destination{Command: &cmd}, fields), "once")
			if _, err := m.Exec(t.Context(), req); !errors.Is(err, tc.failure) {
				t.Fatalf("unexpected start result: %v", err)
			}
			row := a.history(t, grant, tc.state, 1)[0]
			if row.Result != string(tc.outcome) || row.ErrorCode != "terminal_start_failed" {
				t.Fatal("incorrect stored receipt")
			}
			starter.failure = nil
			out, err := m.Exec(t.Context(), req)
			if tc.outcome != credential.NotStarted {
				if !errors.Is(err, credential.ErrApprovalRequired) || starter.attempts != 1 {
					t.Fatal("consumed grant reached a second start")
				}
				return
			}
			if err != nil || out.ExitCode == nil || *out.ExitCode != 0 || starter.attempts != 2 {
				t.Fatalf("retry after preflight: %v", err)
			}
			rows := a.history(t, grant, "used", 2)
			if rows[0].Result != "delivered" && rows[1].Result != "delivered" {
				t.Fatal("retry did not consume the grant")
			}
		})
	}
	t.Run("Should refuse an expired grant before start", func(t *testing.T) {
		t.Parallel()
		starter := &receiptStarter{}
		m, a, actor := newCredentialTerminal(t, terminalpkg.WithPTY(starter))
		fields := []credential.FieldBinding{{Ref: probePasswordRef, Env: "KEY"}}
		cmd := credential.Command{Command: "/bin/true", Cwd: a.root}
		grant := a.approve(t, a.request(t, credential.Destination{Command: &cmd}, fields), "once")
		a.clock.Store(grant.ExpiresAt.Unix())
		if _, err := m.Exec(
			t.Context(),
			terminalpkg.ExecRequest{
				WS:          "ws",
				Actor:       actor,
				Command:     cmd.Command,
				Cwd:         cmd.Cwd,
				Credentials: fields,
				Approval:    "approved_once",
			},
		); !errors.Is(err, credential.ErrApprovalRequired) ||
			starter.attempts != 0 {
			t.Fatalf("expired grant reached the process: %v", err)
		}
		if _, err := a.engine.Sweep(t.Context(), false, ""); err != nil {
			t.Fatal(err)
		}
		a.history(t, grant, "expired", 0)
	})
	t.Run("Should annotate incomplete stdin without returning a grant or changing the exit", func(t *testing.T) {
		t.Parallel()
		m, a, actor := newCredentialTerminal(t, terminalpkg.WithPTY(&receiptStarter{failInput: true}))
		fields := []credential.FieldBinding{{Ref: probePasswordRef, Stdin: true}}
		cmd := credential.Command{Command: "/bin/sh", Args: []string{"-c", "read -r line || exit 7"}, Cwd: a.root}
		grant := a.approve(t, a.request(t, credential.Destination{Command: &cmd}, fields), "once")
		out, err := m.Exec(
			t.Context(),
			terminalpkg.ExecRequest{
				WS:          "ws",
				Actor:       actor,
				Command:     cmd.Command,
				Args:        cmd.Args,
				Cwd:         cmd.Cwd,
				Credentials: fields,
				Approval:    "approved_once",
			},
		)
		if err != nil || out.ExitCode == nil || *out.ExitCode != 7 {
			t.Fatalf("incomplete credential input: %v", err)
		}
		row := a.history(t, grant, "used", 1)[0]
		if row.Result != "delivered" || row.ErrorCode != "credential_stdin_incomplete" {
			t.Fatal("missing late stdin error")
		}
	})
}

type credentialPromptProc interface {
	terminalpkg.Proc
	TerminalState() (terminalpty.TerminalState, error)
	InputEchoEnabled() (bool, error)
	InputVisible() (bool, error)
	WriteRedacted([]byte) (terminalpty.RedactedWriteResult, error)
}

type shortPromptWriter struct {
	credentialPromptProc
	attempted bool
}

func (p *shortPromptWriter) WriteRedacted(input []byte) (terminalpty.RedactedWriteResult, error) {
	if !p.attempted {
		p.attempted = true
		return terminalpty.RedactedWriteResult{}, io.ErrClosedPipe
	}
	result, err := p.credentialPromptProc.WriteRedacted(input[:1])
	return result, errors.Join(err, io.ErrClosedPipe)
}

type shortPromptPTY struct{}

func (shortPromptPTY) Start(ctx context.Context, spec terminalpkg.ProcSpec) (terminalpkg.Proc, error) {
	proc, err := terminalpty.New().Start(ctx, spec)
	if err != nil {
		return nil, err
	}
	interactive, ok := proc.(credentialPromptProc)
	if !ok {
		return nil, errors.Join(terminalpkg.ErrInteractive, proc.Close())
	}
	return &shortPromptWriter{credentialPromptProc: interactive}, nil
}

// IT-008. Approval follows the detected input ID through the real PTY lifecycle.
func TestNativeTerminalStoredPromptApprovals(t *testing.T) {
	t.Parallel()
	const passwordScript = "stty -echo; printf 'Password: '; IFS= read -r a"
	fields := []credential.FieldBinding{{Ref: probePasswordRef, Prompt: true}}
	start := func(t *testing.T, ctx context.Context, script string, opts ...terminalpkg.Option) (*terminalpkg.Service, *terminalApprovals, terminalpkg.Actor, terminalpkg.Handle, func() terminalpkg.InputRequestID) {
		t.Helper()
		m, a, actor := newCredentialTerminal(t, opts...)
		requests := make(chan terminalpkg.InputRequestID, 4)
		m.Observe(func(_ context.Context, e terminalpkg.Event) {
			if e.Kind == terminalpkg.EventKindInputRequested && e.Detail != nil {
				select {
				case requests <- e.Detail.RequestID:
				default:
				}
			}
		})
		out, err := m.Exec(
			ctx,
			terminalpkg.ExecRequest{
				WS:       "ws",
				Actor:    actor,
				Command:  "/bin/sh",
				Args:     []string{"-c", script},
				Visible:  true,
				YieldMs:  250,
				Approval: "approved_once",
			},
		)
		if err != nil || out.TerminalID == nil {
			t.Fatalf("start prompt: %v", err)
		}
		h, err := m.Handle(ctx, "ws", actor.ProfileID, *out.TerminalID)
		if err != nil {
			t.Fatal(err)
		}
		next := func() terminalpkg.InputRequestID {
			t.Helper()
			select {
			case id := <-requests:
				return id
			case <-ctx.Done():
				t.Fatal("missing terminal input request")
			}
			return ""
		}
		return m, a, actor, h, next
	}
	t.Run("Should bind once to one input and accept a command session grant on the next input", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		_, a, actor, h, next := start(
			t,
			ctx,
			passwordScript+"; printf '\nPassword: '; IFS= read -r b; stty echo; test -n \"$a\" && test \"$a\" = \"$b\"",
		)
		first := next()
		req := a.request(t, credential.Destination{TerminalID: string(h.Info().ID)}, fields)
		if req.InputRequestID != string(first) {
			t.Fatal("request did not bind to the first prompt")
		}
		grant := a.approve(t, req, "once")
		ref := credential.Ref(probePasswordRef)
		answer := terminalpkg.InputAnswer{Credential: &ref}
		if _, err := h.AnswerInput(ctx, actor, first, answer); err != nil {
			t.Fatal(err)
		}
		second := next()
		if second == first {
			t.Fatal("reused a prompt ID")
		}
		if _, err := h.AnswerInput(ctx, actor, second, answer); !errors.Is(err, credential.ErrApprovalRequired) {
			t.Fatalf("once grant reached a second prompt: %v", err)
		}
		a.history(t, grant, "used", 1)
		cmd := credential.Destination{Command: &credential.Command{Command: "/bin/true", Cwd: a.root}}
		sessionGrant := a.approve(t, a.request(t, cmd, []credential.FieldBinding{{Ref: ref, Env: "KEY"}}), "session")
		out, err := h.AnswerInput(ctx, actor, second, answer)
		if err != nil || !out.Redacted || out.DeliveredBytes != 0 || out.Length != 0 {
			t.Fatalf("session answer: %v", err)
		}
		exit, err := h.Wait(ctx, terminalpkg.WaitCondition{Until: "exit"})
		if err != nil || exit.ExitCode == nil || *exit.ExitCode != 0 {
			t.Fatal("the PTY did not receive matching values")
		}
		if row := a.history(t, sessionGrant, "active", 1)[0]; row.Result != "delivered" {
			t.Fatal("missing prompt receipt")
		}
	})
	t.Run("Should keep a once grant at zero bytes and use it on the first byte", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		_, a, actor, h, next := start(t, ctx, passwordScript, terminalpkg.WithPTY(shortPromptPTY{}))
		id := next()
		grant := a.approve(t, a.request(t, credential.Destination{TerminalID: string(h.Info().ID)}, fields), "once")
		ref := credential.Ref(probePasswordRef)
		answer := terminalpkg.InputAnswer{Credential: &ref}
		if _, err := h.AnswerInput(ctx, actor, id, answer); err == nil {
			t.Fatal("missing zero-byte error")
		}
		if row := a.history(t, grant, "active", 1)[0]; row.Result != "failed" {
			t.Fatal("zero-byte receipt consumed the grant")
		}
		if _, err := h.AnswerInput(ctx, actor, id, answer); err == nil {
			t.Fatal("missing short write error")
		}
		rows := a.history(t, grant, "used", 2)
		if rows[0].Result != "delivered" && rows[1].Result != "delivered" {
			t.Fatal("no receipt for a partial answer")
		}
	})
	t.Run("Should refuse a visible prompt before requesting approval", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		m, a, actor, h, next := start(t, ctx, "stty echo; printf 'Password: '; read -r input")
		// Visible prompts defer to the active run for thirty seconds.
		if m.RunEnded(ctx, "ws", actor) != 1 {
			t.Fatal("run was not bound to the terminal")
		}
		actor.RunID = "run-b"
		id := next()
		ref := credential.Ref(probePasswordRef)
		if _, err := h.AnswerInput(
			ctx,
			actor,
			id,
			terminalpkg.InputAnswer{Credential: &ref},
		); !errors.Is(
			err,
			credential.ErrPromptVisible,
		) {
			t.Fatalf("visible answer: %v", err)
		}
		if _, err := a.engine.Request(
			ctx,
			a.caller,
			credential.RequestInput{
				SessionID: actor.SessionID,
				Purpose:   "visible",
				Fields:    fields,
				Use:       credential.Destination{TerminalID: string(h.Info().ID)},
			},
		); !errors.Is(
			err,
			credential.ErrPromptVisible,
		) {
			t.Fatalf("visible approval: %v", err)
		}
		if _, err := h.PendingInput(id); err != nil {
			t.Fatal("the visible prompt received input")
		}
	})
	for _, tc := range []struct {
		name    string
		release bool
	}{
		{"Should cancel pending approval when the program exits", false},
		{"Should cancel pending approval when the terminal closes", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			m, a, actor, h, next := start(t, ctx, passwordScript)
			id := next()
			req := a.request(t, credential.Destination{TerminalID: string(h.Info().ID)}, fields)
			if req.InputRequestID != string(id) {
				t.Fatal("missing prompt identity")
			}
			if tc.release {
				if err := m.Release(ctx, "ws", actor.ProfileID, h.Info().ID, actor); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := h.Signal(ctx, actor, terminalpkg.SignalTERM); err != nil {
					t.Fatal(err)
				}
				if _, err := h.Wait(ctx, terminalpkg.WaitCondition{Until: "exit"}); err != nil {
					t.Fatal(err)
				}
			}
			row, err := a.engine.Read(ctx, req.RequestID, a.caller)
			if err != nil || row.Status != "canceled" || row.Reason != "prompt_closed" {
				t.Fatalf("request after close = %s (%s), %v", row.Status, row.Reason, err)
			}
		})
	}
}
