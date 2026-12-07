//go:build integration

package transcript_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/store/sessiondb"
	"github.com/compozy/compozy/internal/testutil/acpmock"
	"github.com/compozy/compozy/internal/transcript"
)

func TestNativeSubagentFixtureReplay(t *testing.T) {
	// IT-020 transcript side: real ACP subprocess -> canonical SQLite ledger -> UI parts.
	t.Run("Should persist and project parent tool attribution from adapter frames", func(t *testing.T) {
		t.Parallel()
		raw, err := os.ReadFile("../acp/testdata/claude_agent_subagent.jsonl")
		if err != nil {
			t.Fatal(err)
		}
		var steps []acpmock.Step
		for line := range strings.SplitSeq(strings.TrimSpace(string(raw)), "\n") {
			steps = append(
				steps,
				acpmock.Step{Kind: acpmock.StepKindDriverControl, DriverControl: &acpmock.DriverControlStep{
					Action:     acpmock.DriverControlWriteRawJSONRPC,
					RawJSONRPC: strings.ReplaceAll(line, `"session-native"`, `"native-session-1"`),
				}},
			)
		}
		fixture := acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{
			{
				Name:     "native",
				Provider: "claude",
				Turns:    []acpmock.TurnFixture{{Match: acpmock.TurnMatch{UserText: "replay"}, Steps: steps}},
			},
		}}
		encoded, err := json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		fixturePath := filepath.Join(dir, "fixture.json")
		if err := os.WriteFile(fixturePath, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		driver := acp.New()
		proc, err := driver.Start(ctx, acp.StartOpts{
			AgentName: "native",
			Cwd:       dir,
			Command: acpmock.BuildCommand(
				acpmock.RequireDriver(t),
				fixturePath,
				"native",
				filepath.Join(dir, "diagnostics.jsonl"),
			),
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := driver.Stop(context.Background(), proc); err != nil {
				t.Errorf("stop: %v", err)
			}
		})
		db, err := sessiondb.OpenSessionDB(
			ctx,
			store.SessionDBOwner{SessionID: "parent", WorkspaceID: "workspace"},
			filepath.Join(dir, "events.db"),
		)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(context.Background()); err != nil {
				t.Errorf("close database: %v", err)
			}
		})
		stream, err := driver.Prompt(ctx, proc, acp.PromptRequest{TurnID: "turn", Message: "replay"})
		if err != nil {
			t.Fatal(err)
		}
		for event := range stream {
			if event.Type == acp.EventTypeError {
				t.Fatalf("provider error: %s", event.Error)
			}
			payload, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Record(
				ctx,
				store.SessionEvent{
					SessionID: "parent",
					AgentName: "native",
					TurnID:    event.TurnID,
					Type:      event.Type,
					Timestamp: event.Timestamp,
					Content:   payload,
				},
			); err != nil {
				t.Fatal(err)
			}
		}
		rows, err := db.Query(ctx, store.EventQuery{})
		if err != nil {
			t.Fatal(err)
		}
		inner, native := 0, 0
		for _, row := range rows {
			event, err := transcript.UnmarshalAgentEvent(row.Content)
			if err != nil {
				t.Fatal(err)
			}
			if event.ParentToolCallID() == "toolu_agent" {
				inner++
			}
			if event.ProviderToolName() == "Agent" {
				native++
			}
		}
		if inner != 3 || native != 2 {
			t.Fatalf("persisted inner/native events = %d/%d, want 3/2", inner, native)
		}
		messages, err := transcript.ToUIMessages(rows)
		if err != nil {
			t.Fatal(err)
		}
		cards, childText := 0, 0
		for _, message := range messages {
			for _, part := range message.Parts {
				if part.Type == "data-compozy-subagent" {
					cards++
					var payload transcript.UISubagentPayload
					if err := json.Unmarshal(part.Data, &payload); err != nil {
						t.Fatal(err)
					}
					if payload.TurnID != "turn" {
						t.Fatalf("native card turn = %q, want turn", payload.TurnID)
					}
				}
				if part.Type == "text" && part.Text == "Inspecting the diff." &&
					part.ParentToolCallID == "toolu_agent" {
					childText++
				}
			}
		}
		if cards != 1 || childText != 1 {
			t.Fatalf("cards/child text = %d/%d, want 1/1", cards, childText)
		}
	})
}

func TestAgyFixtureReplay(t *testing.T) {
	t.Run("Should project native command failure and late edit diff from ACP frames", func(t *testing.T) {
		t.Parallel()
		if runtime.GOOS == "windows" {
			t.Skip("native shell fixture requires Unix")
		}
		updates := []string{
			`{"sessionUpdate":"tool_call_update","toolCallId":"command","status":"completed","rawOutput":{"exit_code":2,"output":"command failed"}}`,
			`{"sessionUpdate":"tool_call","toolCallId":"command","kind":"execute","title":"example --check","status":"in_progress","rawInput":{"CommandLine":"example --check"}}`,
			`{"sessionUpdate":"tool_call","toolCallId":"edit","kind":"edit","title":"File source.go","status":"in_progress","rawInput":{"Path":"source.go"}}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"edit","status":"completed","rawOutput":{},"content":[{"type":"diff","path":"source.go","oldText":"whole before","newText":"whole after"}]}`,
			`{"sessionUpdate":"tool_call","toolCallId":"progress-edit","kind":"edit","title":"File progress.go","status":"in_progress","rawInput":{"Path":"progress.go","Target":"original","Replacement":"changed"}}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"progress-edit","status":"in_progress","locations":[{"path":"progress.go","line":7}]}`,
			`{"sessionUpdate":"tool_call_update","toolCallId":"progress-edit","status":"completed","rawOutput":{}}`,
			`{"sessionUpdate":"tool_call","toolCallId":"hosted","kind":"other","title":"Running compozy__session_prompt","status":"in_progress","rawInput":{"ServerName":"compozy-hosted-tools","Arguments":{"session_id":"target-session","message":"example"},"toolSummary":"Send example"}}`,
		}
		var steps []acpmock.Step
		for _, update := range updates {
			steps = append(steps, acpmock.Step{Kind: acpmock.StepKindDriverControl,
				DriverControl: &acpmock.DriverControlStep{
					Action:     acpmock.DriverControlWriteRawJSONRPC,
					RawJSONRPC: `{"jsonrpc":"2.0","method":"session/update","params":{"sessionId":"native-session-1","update":` + update + `}}`,
				}})
		}
		fixture := acpmock.Fixture{Version: acpmock.FixtureVersion, Agents: []acpmock.AgentFixture{{
			Name: "native", Provider: "agy",
			Turns: []acpmock.TurnFixture{{Match: acpmock.TurnMatch{UserText: "replay"}, Steps: steps}},
		}}}
		encoded, err := json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		fixturePath := filepath.Join(dir, "fixture.json")
		if err := os.WriteFile(fixturePath, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		command := acpmock.BuildCommand(
			acpmock.RequireDriver(t), fixturePath, "native", filepath.Join(dir, "diagnostics.jsonl"),
		)
		executable := filepath.Join(dir, "agy")
		if err := os.WriteFile(executable, []byte("#!/bin/sh\nexec "+command+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		driver := acp.New()
		proc, err := driver.Start(ctx, acp.StartOpts{
			AgentName: "native", Cwd: dir, Command: fmt.Sprintf("%q acp", executable),
			Permissions: compozyconfig.PermissionModeApproveAll,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := driver.Stop(context.Background(), proc); err != nil {
				t.Errorf("stop: %v", err)
			}
		})
		stream, err := driver.Prompt(ctx, proc, acp.PromptRequest{TurnID: "turn", Message: "replay"})
		if err != nil {
			t.Fatal(err)
		}
		var rows []store.SessionEvent
		for event := range stream {
			if event.Type == acp.EventTypeError {
				t.Fatalf("provider error: %s", event.Error)
			}
			payload, err := transcript.MarshalAgentEvent(event)
			if err != nil {
				t.Fatal(err)
			}
			rows = append(rows, store.SessionEvent{
				ID: fmt.Sprintf("event-%d", len(rows)), SessionID: "parent", TurnID: event.TurnID,
				Type: event.Type, Timestamp: event.Timestamp, Sequence: int64(len(rows) + 1), Content: payload})
			if event.ToolCallID == "hosted" {
				var stored struct {
					Input map[string]json.RawMessage `json:"tool_input"`
				}
				if err := json.Unmarshal([]byte(payload), &stored); err != nil {
					t.Fatal(err)
				}
				if stored.Input["Arguments"] == nil || stored.Input["toolSummary"] == nil {
					t.Fatalf("stored hosted envelope changed: %s", payload)
				}
			}
		}
		messages, err := transcript.ToUIMessages(rows)
		if err != nil {
			t.Fatal(err)
		}
		commandSeen, editSeen, hostedSeen, progressSeen := false, false, false, false
		for _, message := range messages {
			for _, part := range message.Parts {
				if part.Type == "data-compozy-session-message" {
					var card transcript.UISessionMessagePayload
					if err := json.Unmarshal(part.Data, &card); err != nil {
						t.Fatal(err)
					}
					hostedSeen = card.TargetSessionID == "target-session"
				}
				if part.ToolCallID == "progress-edit" {
					var input struct {
						Old string `json:"old_string"`
						New string `json:"new_string"`
					}
					if err := json.Unmarshal(part.Input, &input); err != nil {
						t.Fatal(err)
					}
					if input.Old != "original" || input.New != "changed" || part.State != "output-available" {
						t.Fatalf("location-only update replaced edit arguments: %+v, state=%s", input, part.State)
					}
					progressSeen = true
				}
				if part.ToolCallID != "command" && part.ToolCallID != "edit" {
					continue
				}
				var payload transcript.UIAgentEventPayload
				if err := json.Unmarshal(part.Output, &payload); err != nil {
					t.Fatal(err)
				}
				var result transcript.ToolResult
				if err := json.Unmarshal(payload.Raw, &result); err != nil {
					t.Fatal(err)
				}
				if part.ToolCallID == "command" {
					var raw struct {
						ExitCode int `json:"exit_code"`
					}
					if err := json.Unmarshal(result.RawOutput, &raw); err != nil {
						t.Fatal(err)
					}
					if part.Type != "tool-Bash" || part.State != "output-error" || part.ErrorText != "command failed" ||
						result.Stdout != "command failed" || raw.ExitCode != 2 {
						t.Fatalf("command = %#v, result = %#v", part, result)
					}
					commandSeen = true
				} else {
					var diffs []map[string]any
					if err := json.Unmarshal(result.StructuredPatch, &diffs); err != nil {
						t.Fatal(err)
					}
					if part.Type != "tool-Edit" || result.FilePath != "source.go" ||
						len(diffs) != 1 || diffs[0]["newText"] != "whole after" {
						t.Fatalf("edit = %#v, result = %#v", part, result)
					}
					var input struct {
						Path string `json:"file_path"`
						Old  string `json:"old_string"`
						New  string `json:"new_string"`
					}
					if err := json.Unmarshal(part.Input, &input); err != nil {
						t.Fatal(err)
					}
					if input.Path != "source.go" || input.Old != "whole before" || input.New != "whole after" {
						t.Fatalf("edit card input = %+v", input)
					}
					editSeen = true
				}
			}
		}
		if !progressSeen {
			t.Fatal("missing edit card after location-only progress update")
		}
		if !commandSeen || !editSeen || !hostedSeen {
			t.Fatalf("projected command/edit/hosted = %t/%t/%t", commandSeen, editSeen, hostedSeen)
		}
	})
}
