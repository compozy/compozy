package globaldb

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/actor"
	looppkg "github.com/compozy/compozy/internal/loop"
	"github.com/compozy/compozy/internal/loop/dsl"
	"github.com/compozy/compozy/internal/loop/execution"
	"github.com/compozy/compozy/internal/store"
	"github.com/compozy/compozy/internal/testutil"
	"github.com/compozy/compozy/internal/workspaceaccess"
)

func TestGlobalDBLoopExecutionReadSummaryAndRedaction(t *testing.T) {
	t.Parallel()

	t.Run("Should translate @user selector and align local-day summary buckets", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openLoopTestGlobalDB(t, "ws-proj")
		endedAt := time.Date(2026, 6, 15, 18, 30, 0, 0, time.UTC)
		wantLocalDay := endedAt.In(time.Local).Format("2006-01-02")

		userRun := testLoopRun("run-user-scope", endedAt.Add(-time.Hour), looppkg.StatusRunning)
		userRun.WorkspaceID = ""
		if _, err := db.CreateLoopRunForStart(ctx, userRun, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(user) error = %v", err)
		}
		projRun := testLoopRun("run-proj-scope", endedAt.Add(-time.Hour), looppkg.StatusRunning)
		projRun.WorkspaceID = "ws-proj"
		if _, err := db.CreateLoopRunForStart(ctx, projRun, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart(proj) error = %v", err)
		}

		nodeA := "step_a"
		gen := int64(1)
		idx := int64(0)
		seedLoopExecutionForTest(ctx, t, db, &execution.Execution{
			ID: "exec-user-1", ProfileID: store.DefaultProfileID, WorkspaceID: "",
			LoopRunID: "run-user-scope", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeA, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusCompleted, QueuedAt: endedAt.Add(-time.Minute), EndedAt: endedAt,
		})
		seedLoopExecutionForTest(ctx, t, db, &execution.Execution{
			ID: "exec-proj-1", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-proj",
			LoopRunID: "run-proj-scope", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeA, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusCompleted, QueuedAt: endedAt.Add(-time.Minute), EndedAt: endedAt,
		})

		// Single-workspace @user selector resolves to empty workspace_id "".
		userList, err := db.ListLoopExecutions(ctx, execution.Query{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: workspaceaccess.UserSelector,
			Kinds:       []execution.Kind{execution.KindWorker},
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ListLoopExecutions(@user) error = %v", err)
		}
		if len(userList.Executions) != 1 || userList.Executions[0].ID != "exec-user-1" {
			t.Fatalf("ListLoopExecutions(@user) = %+v, want [exec-user-1]", userList.Executions)
		}

		// Multi-workspace AllWorkspaces + WorkspaceIDs with @user includes user-scoped rows.
		multiList, err := db.ListLoopExecutions(ctx, execution.Query{
			ReadScope:     actor.ReadScope{ProfileID: store.DefaultProfileID},
			AllWorkspaces: true,
			WorkspaceIDs:  []string{workspaceaccess.UserSelector, "ws-proj"},
			Kinds:         []execution.Kind{execution.KindWorker},
			Limit:         10,
		})
		if err != nil {
			t.Fatalf("ListLoopExecutions(@user + ws-proj) error = %v", err)
		}
		if len(multiList.Executions) != 2 {
			t.Fatalf("ListLoopExecutions(@user + ws-proj) len = %d, want 2", len(multiList.Executions))
		}

		// SummarizeLoopExecutions translates @user and buckets by daemon-local day.
		summary, err := db.SummarizeLoopExecutions(ctx, execution.SummaryQuery{
			ReadScope:     actor.ReadScope{ProfileID: store.DefaultProfileID},
			AllWorkspaces: true,
			WorkspaceIDs:  []string{workspaceaccess.UserSelector},
			EndedSince:    endedAt.Add(-24 * time.Hour),
		})
		if err != nil {
			t.Fatalf("SummarizeLoopExecutions(@user) error = %v", err)
		}
		if len(summary.Days) != 1 || summary.Days[0].Date != wantLocalDay || summary.Days[0].Finished != 1 {
			t.Fatalf("SummarizeLoopExecutions(@user) = %+v, want [{Date:%s Finished:1}]", summary.Days, wantLocalDay)
		}
	})

	t.Run("Should project external blob has_result, slice UTF-8 pages, and redact legacy secrets", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openLoopTestGlobalDB(t, "ws-res")
		now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

		run := testLoopRun("run-res", now, looppkg.StatusRunning)
		run.WorkspaceID = "ws-res"
		if _, err := db.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		if _, err := db.DB().ExecContext(
			ctx, `UPDATE loop_runs SET generation = 1 WHERE id = ?`, string(run.ID),
		); err != nil {
			t.Fatalf("set loop run generation = 1: %v", err)
		}

		nodeBlob := "node_blob"
		nodeSecret := "node_secret"
		gen := int64(1)
		idx := int64(0)
		// 1. Blob-only execution (result_json IS NULL, payload > 64 KiB with multi-byte UTF-8).
		seedLoopExecutionForTest(ctx, t, db, &execution.Execution{
			ID: "exec-blob-only", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-res",
			LoopRunID: "run-res", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeBlob, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusCompleted, QueuedAt: now, EndedAt: now.Add(time.Second),
		})
		largePayload := `{"text":"` + strings.Repeat("áéíóú🚀", 10000) + `"}`
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at)
			 VALUES ('blob://exec-blob-only', ?, ?, ?, ?)`,
			largePayload, len(largePayload), store.FormatTimestamp(now), store.FormatTimestamp(now),
		); err != nil {
			t.Fatalf("insert loop_output_blobs: %v", err)
		}
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, output_ref, execution_id, attempt, epoch
			) VALUES ('run-res', 1, 'node_blob', 0, 'succeeded', 'blob://exec-blob-only', 'exec-blob-only', 1, 1)`,
		); err != nil {
			t.Fatalf("insert loop_generation_outputs: %v", err)
		}

		// 2. Legacy inline execution containing raw claim token in result_json and error.
		rawToken, err := actor.NewClaimToken()
		if err != nil {
			t.Fatalf("NewClaimToken() error = %v", err)
		}
		secretExec := &execution.Execution{
			ID: "exec-legacy-secret", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-res",
			LoopRunID: "run-res", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeSecret, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusFailed, QueuedAt: now.Add(time.Second), EndedAt: now.Add(2 * time.Second),
			Error: "failed with " + rawToken,
		}
		secretExec.SetResult(json.RawMessage(`{"claim_token":"` + rawToken + `","note":"leak ` + rawToken + `"}`))
		seedLoopExecutionForTest(ctx, t, db, secretExec)

		// ListLoopExecutions reports HasResult=true for blob-only execution and redacts error.
		listed, err := db.ListLoopExecutions(ctx, execution.Query{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-res",
			RunID:       "run-res",
			Limit:       10,
		})
		if err != nil {
			t.Fatalf("ListLoopExecutions() error = %v", err)
		}
		byID := make(map[string]execution.Record, len(listed.Executions))
		for _, rec := range listed.Executions {
			byID[rec.ID] = rec
		}
		if !byID["exec-blob-only"].HasResult {
			t.Fatal("ListLoopExecutions(exec-blob-only).HasResult = false, want true")
		}
		if byID["exec-legacy-secret"].Error == nil ||
			strings.Contains(*byID["exec-legacy-secret"].Error, rawToken) ||
			actor.ContainsRawClaimToken(*byID["exec-legacy-secret"].Error) {
			t.Fatalf("ListLoopExecutions(exec-legacy-secret).Error leaked token: %v", byID["exec-legacy-secret"].Error)
		}

		// GetLoopExecution projects HasResult=true for blob-only and inline rows without loading result_json.
		blobKey := execution.Key{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-res",
			RunID:       "run-res",
			ExecutionID: "exec-blob-only",
		}
		detail, err := db.GetLoopExecution(ctx, blobKey)
		if err != nil || !detail.HasResult {
			t.Fatalf("GetLoopExecution(exec-blob-only) = (%+v, %v), want HasResult=true", detail, err)
		}
		secretKey := execution.Key{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-res",
			RunID:       "run-res",
			ExecutionID: "exec-legacy-secret",
		}
		secretDetail, err := db.GetLoopExecution(ctx, secretKey)
		if err != nil || !secretDetail.HasResult {
			t.Fatalf(
				"GetLoopExecution(exec-legacy-secret) = (%+v, %v), want HasResult=true",
				secretDetail,
				err,
			)
		}
		if secretDetail.Error == nil || strings.Contains(*secretDetail.Error, rawToken) ||
			actor.ContainsRawClaimToken(*secretDetail.Error) {
			t.Fatalf("GetLoopExecution(exec-legacy-secret).Error leaked token: %v", secretDetail.Error)
		}

		// Multi-page byte-range read reconstructs exact UTF-8 payload across 64 KiB boundary.
		var assembled bytes.Buffer
		var offset int64
		pages := 0
		for {
			page, readErr := db.ReadLoopExecutionResult(ctx, blobKey, offset, execution.MaxResultPageBytes)
			if readErr != nil {
				t.Fatalf("ReadLoopExecutionResult(offset=%d) error = %v", offset, readErr)
			}
			chunk, decErr := base64.StdEncoding.DecodeString(page.DataBase64)
			if decErr != nil {
				t.Fatalf("base64 decode page %d: %v", pages, decErr)
			}
			assembled.Write(chunk)
			pages++
			offset = page.NextOffset
			if page.EOF {
				break
			}
		}
		if pages < 2 {
			t.Fatalf("expected >= 2 pages for >64KiB payload, got %d", pages)
		}
		if assembled.String() != largePayload {
			t.Fatalf("reconstructed payload len=%d differs from original len=%d", assembled.Len(), len(largePayload))
		}

		// Legacy secret result_json is redacted on public ReadLoopExecutionResult, while DB stays verbatim.
		secretPage, err := db.ReadLoopExecutionResult(ctx, secretKey, 0, execution.MaxResultPageBytes)
		if err != nil {
			t.Fatalf("ReadLoopExecutionResult(secret) error = %v", err)
		}
		decodedSecret, err := base64.StdEncoding.DecodeString(secretPage.DataBase64)
		if err != nil {
			t.Fatalf("decode secret page: %v", err)
		}
		if strings.Contains(string(decodedSecret), rawToken) || actor.ContainsRawClaimToken(string(decodedSecret)) {
			t.Fatalf("ReadLoopExecutionResult leaked raw claim token: %s", decodedSecret)
		}
		var storedRaw string
		if err := db.DB().QueryRowContext(
			ctx, `SELECT result_json FROM loop_executions WHERE id = 'exec-legacy-secret'`,
		).Scan(&storedRaw); err != nil || !strings.Contains(storedRaw, rawToken) {
			t.Fatalf("stored DB row was unexpectedly modified: %q (%v)", storedRaw, err)
		}
	})

	t.Run("Should guard quarantined node cancellation, paginate by cursor, and expose item_index", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openLoopTestGlobalDB(t, "ws-q")
		now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

		run := testLoopRun("run-q", now, looppkg.StatusRunning)
		run.WorkspaceID = "ws-q"
		if _, err := db.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		if _, err := db.DB().ExecContext(
			ctx, `UPDATE loop_runs SET generation = 1 WHERE id = ?`, string(run.ID),
		); err != nil {
			t.Fatalf("set loop run generation = 1: %v", err)
		}
		for i, nodeID := range []looppkg.NodeID{"node_a", "node_b", "node_c"} {
			entry, err := looppkg.EncodeQuarantineEntry(looppkg.QuarantineEntry{
				NodeID: nodeID,
				Reason: looppkg.QuarantineReasonRetiredWatchEvent,
			})
			if err != nil {
				t.Fatalf("EncodeQuarantineEntry(%s): %v", nodeID, err)
			}
			if _, err := db.DB().ExecContext(
				ctx,
				`INSERT INTO loop_node_controls (
					loop_run_id, node_id, quarantined, quarantine_entry_json, quarantined_at, revision, updated_at
				) VALUES (?, ?, 1, ?, ?, 3, ?)`,
				string(run.ID), string(nodeID), string(entry), now, now,
			); err != nil {
				t.Fatalf("insert loop_node_controls(%s): %v", nodeID, err)
			}
			if _, err := db.DB().ExecContext(
				ctx,
				`INSERT INTO loop_generation_outputs (
					loop_run_id, generation, node_id, item_index, status, attempt, epoch
				) VALUES (?, 1, ?, ?, 'quarantined', 1, 1)`,
				string(run.ID), string(nodeID), i+2,
			); err != nil {
				t.Fatalf("insert loop_generation_outputs(%s): %v", nodeID, err)
			}
		}

		// Cursor pagination returns page 1 then page 2 with exact item_index values.
		page1, err := db.ListQuarantinedNodesByReason(ctx, looppkg.QuarantinedNodeQuery{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-q",
			Reason:      looppkg.QuarantineReasonRetiredWatchEvent,
			Limit:       2,
		})
		if err != nil || len(page1) != 2 {
			t.Fatalf("ListQuarantinedNodesByReason(page1) = (%d, %v), want 2", len(page1), err)
		}
		if page1[0].NodeID != "node_a" || page1[0].ItemIndex != 2 ||
			page1[1].NodeID != "node_b" || page1[1].ItemIndex != 3 {
			t.Fatalf("page1 = %+v, want node_a(2), node_b(3)", page1)
		}
		page2, err := db.ListQuarantinedNodesByReason(ctx, looppkg.QuarantinedNodeQuery{
			ReadScope:        actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID:      "ws-q",
			Reason:           looppkg.QuarantineReasonRetiredWatchEvent,
			HasCursor:        true,
			AfterWorkspaceID: page1[1].WorkspaceID,
			AfterRunID:       page1[1].RunID,
			AfterNodeID:      page1[1].NodeID,
			Limit:            2,
		})
		if err != nil || len(page2) != 1 || page2[0].NodeID != "node_c" || page2[0].ItemIndex != 4 {
			t.Fatalf("page2 = (%+v, %v), want [node_c(4)]", page2, err)
		}

		// Guarded RequestNodeCancellation rejects stale revision and mismatched reason.
		staleRev := int64(2)
		if _, err := db.RequestNodeCancellation(ctx, looppkg.CancellationMutation{
			WorkspaceID:              "ws-q",
			RunID:                    run.ID,
			NodeID:                   "node_a",
			Reason:                   "bulk cancel",
			ExpectedRevision:         &staleRev,
			ExpectedQuarantineReason: looppkg.QuarantineReasonRetiredWatchEvent,
			Actor:                    operatorActorContextForTest("op"),
			RequestedAt:              now.Add(time.Minute),
		}); !errors.Is(err, looppkg.ErrNodeBusy) {
			t.Fatalf("RequestNodeCancellation(stale rev) error = %v, want ErrNodeBusy", err)
		}

		exactRev := int64(3)
		if _, err := db.RequestNodeCancellation(ctx, looppkg.CancellationMutation{
			WorkspaceID:              "ws-q",
			RunID:                    run.ID,
			NodeID:                   "node_a",
			Reason:                   "bulk cancel",
			ExpectedRevision:         &exactRev,
			ExpectedQuarantineReason: "different_reason",
			Actor:                    operatorActorContextForTest("op"),
			RequestedAt:              now.Add(time.Minute),
		}); !errors.Is(err, looppkg.ErrNodeBusy) {
			t.Fatalf("RequestNodeCancellation(wrong reason) error = %v, want ErrNodeBusy", err)
		}

		// Matching revision + reason cancels node_a and terminalizes its quarantined output.
		res, err := db.RequestNodeCancellation(ctx, looppkg.CancellationMutation{
			WorkspaceID:              "ws-q",
			RunID:                    run.ID,
			NodeID:                   "node_a",
			Reason:                   "bulk cancel",
			ExpectedRevision:         &exactRev,
			ExpectedQuarantineReason: looppkg.QuarantineReasonRetiredWatchEvent,
			Actor:                    operatorActorContextForTest("op"),
			RequestedAt:              now.Add(time.Minute),
		})
		if err != nil || !res.Applied {
			t.Fatalf("RequestNodeCancellation(matching) = (%+v, %v), want Applied=true", res, err)
		}
		var quarantined int
		var cancelState, outputStatus string
		if err := db.DB().QueryRowContext(
			ctx,
			`SELECT c.quarantined, c.cancel_state, o.status
			 FROM loop_node_controls AS c
			 JOIN loop_generation_outputs AS o ON o.loop_run_id = c.loop_run_id AND o.node_id = c.node_id
			 WHERE c.loop_run_id = ? AND c.node_id = 'node_a'`,
			string(run.ID),
		).Scan(&quarantined, &cancelState, &outputStatus); err != nil {
			t.Fatalf("verify canceled quarantined node: %v", err)
		}
		if quarantined != 0 || cancelState != string(looppkg.CancelStateCanceled) || outputStatus != "canceled" {
			t.Fatalf(
				"canceled quarantined node = (quarantined=%d, cancel_state=%q, output=%q), "+
					"want (0, canceled, canceled)",
				quarantined, cancelState, outputStatus,
			)
		}
	})

	t.Run("Should redact Unicode-escaped claim tokens and prepare large results once across pages", func(
		t *testing.T,
	) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openLoopTestGlobalDB(t, "ws-red")
		now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

		run := testLoopRun("run-red", now, looppkg.StatusRunning)
		run.WorkspaceID = "ws-red"
		if _, err := db.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		if _, err := db.DB().ExecContext(
			ctx, `UPDATE loop_runs SET generation = 1 WHERE id = ?`, string(run.ID),
		); err != nil {
			t.Fatalf("set loop run generation = 1: %v", err)
		}
		rawToken, err := actor.NewClaimToken()
		if err != nil {
			t.Fatalf("NewClaimToken() error = %v", err)
		}
		escapedToken := `\u0043` + rawToken[1:]
		padding := strings.Repeat("a", 70*1024)
		gen := int64(1)
		idx := int64(0)

		// 1. Inline execution with Unicode-escaped claim token and key > 64 KiB.
		nodeInline := "node_unicode_inline"
		inlinePayload := `{"\u0063laim_token":"` + escapedToken + `","note":"prefix ` + escapedToken +
			`","pad":"` + padding + `"}`
		inlineExec := &execution.Execution{
			ID: "exec-unicode-inline", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-red",
			LoopRunID: "run-red", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeInline, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusCompleted, QueuedAt: now, EndedAt: now.Add(time.Second),
		}
		inlineExec.SetResult(json.RawMessage(inlinePayload))
		seedLoopExecutionForTest(ctx, t, db, inlineExec)

		// 2. External blob execution with Unicode-escaped claim token > 64 KiB.
		nodeBlob := "node_unicode_blob"
		seedLoopExecutionForTest(ctx, t, db, &execution.Execution{
			ID: "exec-unicode-blob", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-red",
			LoopRunID: "run-red", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeBlob, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusCompleted, QueuedAt: now.Add(time.Second), EndedAt: now.Add(2 * time.Second),
		})
		blobPayload := `{"secret":"` + escapedToken + `","pad":"` + padding + `"}`
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at)
			 VALUES ('blob://exec-unicode-blob', ?, ?, ?, ?)`,
			blobPayload, len(blobPayload), store.FormatTimestamp(now), store.FormatTimestamp(now),
		); err != nil {
			t.Fatalf("insert unicode blob: %v", err)
		}
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, output_ref, execution_id, attempt, epoch
			) VALUES ('run-red', 1, 'node_unicode_blob', 0, 'succeeded', 'blob://exec-unicode-blob', 'exec-unicode-blob', 1, 1)`,
		); err != nil {
			t.Fatalf("insert unicode blob output: %v", err)
		}

		// 3. Clean large external blob > 200 KiB to verify O(1)-per-page slicing after single prepare.
		nodeClean := "node_clean_large"
		seedLoopExecutionForTest(ctx, t, db, &execution.Execution{
			ID: "exec-clean-large", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-red",
			LoopRunID: "run-red", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeClean, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusCompleted, QueuedAt: now.Add(2 * time.Second), EndedAt: now.Add(3 * time.Second),
		})
		cleanPayload := `{"data":"` + strings.Repeat("clean-chunk-", 20000) + `"}`
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at)
			 VALUES ('blob://exec-clean-large', ?, ?, ?, ?)`,
			cleanPayload, len(cleanPayload), store.FormatTimestamp(now), store.FormatTimestamp(now),
		); err != nil {
			t.Fatalf("insert clean blob: %v", err)
		}
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, output_ref, execution_id, attempt, epoch
			) VALUES ('run-red', 1, 'node_clean_large', 0, 'succeeded', 'blob://exec-clean-large', 'exec-clean-large', 1, 1)`,
		); err != nil {
			t.Fatalf("insert clean blob output: %v", err)
		}

		// 4. Duplicate-key payloads (inline and blob) hiding a raw claim token under the first key.
		nodeDupInline := "node_dup_inline"
		dupInlinePayload := `{"a":"` + rawToken + `","a":"ok","pad":"` + padding + `"}`
		dupInlineExec := &execution.Execution{
			ID: "exec-dup-inline", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-red",
			LoopRunID: "run-red", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeDupInline, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusCompleted, QueuedAt: now.Add(3 * time.Second), EndedAt: now.Add(4 * time.Second),
		}
		dupInlineExec.SetResult(json.RawMessage(dupInlinePayload))
		seedLoopExecutionForTest(ctx, t, db, dupInlineExec)

		nodeDupBlob := "node_dup_blob"
		seedLoopExecutionForTest(ctx, t, db, &execution.Execution{
			ID: "exec-dup-blob", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-red",
			LoopRunID: "run-red", Kind: execution.KindWorker,
			Generation: &gen, NodeID: &nodeDupBlob, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
			Status: execution.StatusCompleted, QueuedAt: now.Add(4 * time.Second), EndedAt: now.Add(5 * time.Second),
		})
		dupBlobPayload := `{"a":"` + rawToken + `","a":"ok","pad":"` + padding + `"}`
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at)
			 VALUES ('blob://exec-dup-blob', ?, ?, ?, ?)`,
			dupBlobPayload, len(dupBlobPayload), store.FormatTimestamp(now), store.FormatTimestamp(now),
		); err != nil {
			t.Fatalf("insert duplicate-key blob: %v", err)
		}
		if _, err := db.DB().ExecContext(
			ctx,
			`INSERT INTO loop_generation_outputs (
				loop_run_id, generation, node_id, item_index, status, output_ref, execution_id, attempt, epoch
			) VALUES ('run-red', 1, 'node_dup_blob', 0, 'succeeded', 'blob://exec-dup-blob', 'exec-dup-blob', 1, 1)`,
		); err != nil {
			t.Fatalf("insert duplicate-key blob output: %v", err)
		}

		readAllPages := func(execID string, pageSize int64) (string, int) {
			t.Helper()
			key := execution.Key{
				ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-red",
				RunID:       "run-red",
				ExecutionID: execID,
			}
			var buf bytes.Buffer
			var offset int64
			pages := 0
			var total int64
			for {
				page, readErr := db.ReadLoopExecutionResult(ctx, key, offset, pageSize)
				if readErr != nil {
					t.Fatalf("ReadLoopExecutionResult(%s, offset=%d) error = %v", execID, offset, readErr)
				}
				if pages == 0 {
					total = page.TotalBytes
				} else if page.TotalBytes != total {
					t.Fatalf("TotalBytes drifted on %s page %d: got %d, want %d", execID, pages, page.TotalBytes, total)
				}
				chunk, decErr := base64.StdEncoding.DecodeString(page.DataBase64)
				if decErr != nil {
					t.Fatalf("decode page %d of %s: %v", pages, execID, decErr)
				}
				buf.Write(chunk)
				pages++
				offset = page.NextOffset
				if page.EOF {
					break
				}
			}
			if int64(buf.Len()) != total {
				t.Fatalf("%s assembled %d bytes, want TotalBytes %d", execID, buf.Len(), total)
			}
			return buf.String(), pages
		}

		for _, id := range []string{"exec-unicode-inline", "exec-unicode-blob"} {
			before := db.resultPrepareCount.Load()
			got, pages := readAllPages(id, 16*1024)
			after := db.resultPrepareCount.Load()
			if pages < 4 {
				t.Fatalf("%s expected >= 4 pages, got %d", id, pages)
			}
			if after-before != 1 {
				t.Fatalf("%s prepare count delta = %d across %d pages, want 1", id, after-before, pages)
			}
			if strings.Contains(got, rawToken) || strings.Contains(got, escapedToken) ||
				actor.ContainsRawClaimToken(got) {
				t.Fatalf("%s leaked Unicode-escaped claim token: %s", id, got[:min(len(got), 200)])
			}
			if !strings.Contains(got, "compozy_claim_[REDACTED]") {
				t.Fatalf("%s missing redaction marker %q", id, "compozy_claim_[REDACTED]")
			}
			if strings.Contains(got, `"claim_token"`) {
				t.Fatalf("%s failed to strip Unicode-escaped claim_token key", id)
			}
		}

		for _, id := range []string{"exec-dup-inline", "exec-dup-blob"} {
			before := db.resultStorageReads.Load()
			got, pages := readAllPages(id, 16*1024)
			after := db.resultStorageReads.Load()
			if pages < 4 {
				t.Fatalf("%s expected >= 4 pages, got %d", id, pages)
			}
			if after-before != 1 {
				t.Fatalf("%s storage reads = %d across %d pages, want 1", id, after-before, pages)
			}
			if strings.Contains(got, rawToken) || actor.ContainsRawClaimToken(got) {
				t.Fatalf("%s leaked duplicate-key claim token: %s", id, got[:min(len(got), 200)])
			}
			if !strings.Contains(got, `"a":"ok"`) {
				t.Fatalf("%s missing surviving clean value after duplicate-key redaction", id)
			}
		}

		beforeClean := db.resultPrepareCount.Load()
		beforeCleanReads := db.resultStorageReads.Load()
		gotClean, cleanPages := readAllPages("exec-clean-large", 16*1024)
		afterClean := db.resultPrepareCount.Load()
		afterCleanReads := db.resultStorageReads.Load()
		if cleanPages < 10 {
			t.Fatalf("exec-clean-large expected >= 10 pages, got %d", cleanPages)
		}
		if afterClean-beforeClean != 1 {
			t.Fatalf("exec-clean-large prepare count delta = %d across %d pages, want 1",
				afterClean-beforeClean, cleanPages)
		}
		if afterCleanReads-beforeCleanReads != 1 {
			t.Fatalf("exec-clean-large SQLite BLOB reads = %d across %d pages, want 1 (zero redundant BLOB reads)",
				afterCleanReads-beforeCleanReads, cleanPages)
		}
		if gotClean != cleanPayload {
			t.Fatalf(
				"exec-clean-large reconstructed len=%d differs from original len=%d",
				len(gotClean),
				len(cleanPayload),
			)
		}
	})

	t.Run("Should bucket loop execution summaries by IANA timezone across 14-day DST transitions", func(t *testing.T) {
		t.Parallel()
		ctx := testutil.Context(t)
		db := openLoopTestGlobalDB(t, "ws-tz")

		// 14-day fall-back window in America/New_York (DST ends 2026-11-01 02:00 EDT -> 01:00 EST):
		// - 2026-10-30T04:30:00Z is 2026-10-30 00:30 EDT (UTC-4) -> must stay on 2026-10-30, NOT shift to 2026-10-29!
		// - 2026-11-02T05:30:00Z is 2026-11-02 00:30 EST (UTC-5) -> must stay on 2026-11-02.
		// Plus spring-forward window (DST begins 2026-03-08 02:00 EST -> 03:00 EDT):
		// - 2026-03-07T05:30:00Z is 2026-03-07 00:30 EST -> 2026-03-07.
		// - 2026-03-09T04:30:00Z is 2026-03-09 00:30 EDT -> 2026-03-09.
		beforeFallBack := time.Date(2026, 10, 30, 4, 30, 0, 0, time.UTC)
		afterFallBack := time.Date(2026, 11, 2, 5, 30, 0, 0, time.UTC)
		beforeSpring := time.Date(2026, 3, 7, 5, 30, 0, 0, time.UTC)
		afterSpring := time.Date(2026, 3, 9, 4, 30, 0, 0, time.UTC)

		run := testLoopRun("run-tz", beforeSpring.Add(-time.Hour), looppkg.StatusRunning)
		run.WorkspaceID = "ws-tz"
		if _, err := db.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
			t.Fatalf("CreateLoopRunForStart() error = %v", err)
		}
		nodeA := "step_tz"
		gen := int64(1)
		for i, endedAt := range []time.Time{beforeSpring, afterSpring, beforeFallBack, afterFallBack} {
			idx := int64(i)
			seedLoopExecutionForTest(ctx, t, db, &execution.Execution{
				ID: fmt.Sprintf("exec-tz-%d", i), ProfileID: store.DefaultProfileID, WorkspaceID: "ws-tz",
				LoopRunID: "run-tz", Kind: execution.KindWorker,
				Generation: &gen, NodeID: &nodeA, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
				Status: execution.StatusCompleted, QueuedAt: endedAt.Add(-time.Minute), EndedAt: endedAt,
			})
		}

		fallBackSummary, err := db.SummarizeLoopExecutions(ctx, execution.SummaryQuery{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-tz",
			EndedSince:  time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC),
			TimeZone:    "America/New_York",
		})
		if err != nil {
			t.Fatalf("SummarizeLoopExecutions(fall-back NY) error = %v", err)
		}
		if len(fallBackSummary.Days) != 2 ||
			fallBackSummary.Days[0].Date != "2026-10-30" || fallBackSummary.Days[0].Finished != 1 ||
			fallBackSummary.Days[1].Date != "2026-11-02" || fallBackSummary.Days[1].Finished != 1 {
			t.Fatalf("SummarizeLoopExecutions(fall-back NY) = %+v, want [2026-10-30:1, 2026-11-02:1]",
				fallBackSummary.Days)
		}

		springSummary, err := db.SummarizeLoopExecutions(ctx, execution.SummaryQuery{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-tz",
			EndedSince:  time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC),
			TimeZone:    "America/New_York",
		})
		if err != nil {
			t.Fatalf("SummarizeLoopExecutions(spring NY) error = %v", err)
		}
		if len(springSummary.Days) < 2 ||
			springSummary.Days[0].Date != "2026-03-07" || springSummary.Days[0].Finished != 1 ||
			springSummary.Days[1].Date != "2026-03-09" || springSummary.Days[1].Finished != 1 {
			t.Fatalf("SummarizeLoopExecutions(spring NY) = %+v, want [2026-03-07:1, 2026-03-09:1, ...]",
				springSummary.Days)
		}

		utcSummary, err := db.SummarizeLoopExecutions(ctx, execution.SummaryQuery{
			ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
			WorkspaceID: "ws-tz",
			EndedSince:  time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC),
			TimeZone:    "UTC",
		})
		if err != nil {
			t.Fatalf("SummarizeLoopExecutions(UTC) error = %v", err)
		}
		if len(utcSummary.Days) != 2 ||
			utcSummary.Days[0].Date != "2026-10-30" || utcSummary.Days[1].Date != "2026-11-02" {
			t.Fatalf("SummarizeLoopExecutions(UTC) = %+v, want [2026-10-30, 2026-11-02]", utcSummary.Days)
		}

		for _, invalid := range []string{"Invalid/Zone", "Local", "UTC+5"} {
			_, err := db.SummarizeLoopExecutions(ctx, execution.SummaryQuery{
				ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
				WorkspaceID: "ws-tz",
				EndedSince:  beforeFallBack.Add(-24 * time.Hour),
				TimeZone:    invalid,
			})
			if !errors.Is(err, execution.ErrValidation) {
				t.Fatalf("SummarizeLoopExecutions(%q) error = %v, want execution.ErrValidation", invalid, err)
			}
		}
	})

	t.Run(
		"Should spill oversized public results to 0600 temp files, serve via ReadAt, and clean on eviction and close",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openLoopTestGlobalDB(t, "ws-spill")
			now := time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

			if db.resultCache.maxBytes != executionResultCacheMaxBytes {
				t.Fatalf("default resultCache.maxBytes = %d, want %d (32 MiB)",
					db.resultCache.maxBytes, executionResultCacheMaxBytes)
			}
			// Lower the spill threshold & spill entry cap for fast, memory-light CI verification of the exact spill path.
			db.resultCache.maxBytes = 32 * 1024
			db.resultCache.maxSpills = 1

			run := testLoopRun("run-spill", now, looppkg.StatusRunning)
			run.WorkspaceID = "ws-spill"
			if _, err := db.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
				t.Fatalf("CreateLoopRunForStart() error = %v", err)
			}
			rawToken, err := actor.NewClaimToken()
			if err != nil {
				t.Fatalf("NewClaimToken() error = %v", err)
			}
			gen := int64(1)
			idx := int64(0)
			nodeRedacted := "node_spill_redacted"
			nodeClean := "node_spill_clean"

			redactedPayload := `{"secret":"` + rawToken + `","pad":"` + strings.Repeat("r", 128*1024) + `"}`
			execRedacted := &execution.Execution{
				ID: "exec-spill-redacted", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-spill",
				LoopRunID: "run-spill", Kind: execution.KindWorker,
				Generation: &gen, NodeID: &nodeRedacted, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
				Status: execution.StatusCompleted, QueuedAt: now, EndedAt: now.Add(time.Second),
			}
			execRedacted.SetResult(json.RawMessage(redactedPayload))
			seedLoopExecutionForTest(ctx, t, db, execRedacted)

			cleanPayload := `{"data":"` + strings.Repeat("c", 128*1024) + `"}`
			execClean := &execution.Execution{
				ID: "exec-spill-clean", ProfileID: store.DefaultProfileID, WorkspaceID: "ws-spill",
				LoopRunID: "run-spill", Kind: execution.KindWorker,
				Generation: &gen, NodeID: &nodeClean, ItemIndex: &idx, Attempt: 1, CellEpoch: 1,
				Status: execution.StatusCompleted, QueuedAt: now.Add(time.Second), EndedAt: now.Add(2 * time.Second),
			}
			execClean.SetResult(json.RawMessage(cleanPayload))
			seedLoopExecutionForTest(ctx, t, db, execClean)

			readAll := func(execID string, pageSize int64) (string, int) {
				t.Helper()
				key := execution.Key{
					ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
					WorkspaceID: "ws-spill",
					RunID:       "run-spill",
					ExecutionID: execID,
				}
				var buf bytes.Buffer
				var offset, total int64
				pages := 0
				for {
					page, readErr := db.ReadLoopExecutionResult(ctx, key, offset, pageSize)
					if readErr != nil {
						t.Fatalf("ReadLoopExecutionResult(%s, offset=%d) error = %v", execID, offset, readErr)
					}
					if pages == 0 {
						total = page.TotalBytes
					} else if page.TotalBytes != total {
						t.Fatalf(
							"TotalBytes drifted on %s page %d: got %d, want %d",
							execID,
							pages,
							page.TotalBytes,
							total,
						)
					}
					chunk, decErr := base64.StdEncoding.DecodeString(page.DataBase64)
					if decErr != nil {
						t.Fatalf("decode page %d of %s: %v", pages, execID, decErr)
					}
					buf.Write(chunk)
					pages++
					offset = page.NextOffset
					if page.EOF {
						break
					}
				}
				return buf.String(), pages
			}

			activeSpill := func() *executionResultSpill {
				db.resultCache.mu.Lock()
				defer db.resultCache.mu.Unlock()
				for elem := db.resultCache.order.Front(); elem != nil; elem = elem.Next() {
					if entry, ok := elem.Value.(*executionResultCacheEntry); ok && entry.value.spill != nil {
						return entry.value.spill
					}
				}
				return nil
			}

			beforePrep := db.resultPrepareCount.Load()
			beforeReads := db.resultStorageReads.Load()
			gotRedacted, redactedPages := readAll("exec-spill-redacted", 16*1024)
			if redactedPages < 8 {
				t.Fatalf("exec-spill-redacted pages = %d, want >= 8", redactedPages)
			}
			if db.resultPrepareCount.Load()-beforePrep != 1 {
				t.Fatalf("exec-spill-redacted prepare count = %d, want 1", db.resultPrepareCount.Load()-beforePrep)
			}
			if db.resultStorageReads.Load()-beforeReads != 1 {
				t.Fatalf("exec-spill-redacted SQLite reads = %d, want 1", db.resultStorageReads.Load()-beforeReads)
			}
			if strings.Contains(gotRedacted, rawToken) || actor.ContainsRawClaimToken(gotRedacted) {
				t.Fatalf("exec-spill-redacted leaked raw claim token")
			}
			if !strings.Contains(gotRedacted, "compozy_claim_[REDACTED]") {
				t.Fatalf("exec-spill-redacted missing redaction marker")
			}
			firstSpill := activeSpill()
			if firstSpill == nil || firstSpill.path == "" {
				t.Fatal("expected spilled temp file for oversized redacted payload")
			}
			info, statErr := firstSpill.file.Stat()
			if statErr != nil {
				t.Fatalf("fstat first spill file %q: %v", firstSpill.path, statErr)
			}
			if runtime.GOOS != "windows" {
				if info.Mode().Perm() != 0o600 {
					t.Fatalf("spill file %q mode = %o, want 0600", firstSpill.path, info.Mode().Perm())
				}
				if _, err := os.Stat(firstSpill.path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("unix spill file %q still linked in temp dir: %v", firstSpill.path, err)
				}
			} else if _, err := os.Stat(firstSpill.path); err != nil {
				t.Fatalf("stat windows spill file %q: %v", firstSpill.path, err)
			}

			// Reading a second oversized payload evicts the first spill (maxSpills = 1) and closes/removes it.
			beforeCleanPrep := db.resultPrepareCount.Load()
			beforeCleanReads := db.resultStorageReads.Load()
			gotClean, cleanPages := readAll("exec-spill-clean", 16*1024)
			if cleanPages < 8 || gotClean != cleanPayload {
				t.Fatalf("exec-spill-clean pages=%d len=%d, want >=8 and exact match", cleanPages, len(gotClean))
			}
			if db.resultPrepareCount.Load()-beforeCleanPrep != 1 || db.resultStorageReads.Load()-beforeCleanReads != 1 {
				t.Fatalf("exec-spill-clean expected 1 prepare & 1 storage read across %d pages", cleanPages)
			}
			if _, err := os.Stat(firstSpill.path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("evicted spill file %q still exists: %v", firstSpill.path, err)
			}
			if _, err := firstSpill.file.Stat(); err == nil {
				t.Fatalf("evicted spill file descriptor %q remained open", firstSpill.path)
			}
			secondSpill := activeSpill()
			if secondSpill == nil || secondSpill.path == "" || secondSpill == firstSpill {
				t.Fatal("expected new spilled temp file for oversized clean payload")
			}
			if runtime.GOOS != "windows" {
				if _, err := os.Stat(secondSpill.path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("second unix spill file %q still linked in temp dir: %v", secondSpill.path, err)
				}
			}

			// Closing GlobalDB must close and clean up all remaining spill temp files.
			if err := db.Close(ctx); err != nil {
				t.Fatalf("db.Close() error = %v", err)
			}
			if _, err := os.Stat(secondSpill.path); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("spill file %q survived GlobalDB.Close(): %v", secondSpill.path, err)
			}
			if _, err := secondSpill.file.Stat(); err == nil {
				t.Fatalf("spill file descriptor %q remained open after GlobalDB.Close()", secondSpill.path)
			}
		})

	t.Run(
		"Should verify blob hash and byte_size integrity while allowing shared blob references",
		func(t *testing.T) {
			t.Parallel()
			ctx := testutil.Context(t)
			db := openLoopTestGlobalDB(t, "ws-blob-int")
			now := time.Date(2026, 6, 15, 16, 0, 0, 0, time.UTC)
			stamp := store.FormatTimestamp(now)

			run := testLoopRun("run-blob-int", now, looppkg.StatusRunning)
			run.WorkspaceID = "ws-blob-int"
			if _, err := db.CreateLoopRunForStart(ctx, run, dsl.ConcurrencyAllow); err != nil {
				t.Fatalf("CreateLoopRunForStart() error = %v", err)
			}
			if _, err := db.DB().ExecContext(
				ctx, `UPDATE loop_runs SET generation = 1 WHERE id = ?`, string(run.ID),
			); err != nil {
				t.Fatalf("set loop run generation = 1: %v", err)
			}

			gen := int64(1)
			seedBlobExec := func(execID, nodeID string, itemIdx int64, ref string) execution.Key {
				t.Helper()
				seedLoopExecutionForTest(ctx, t, db, &execution.Execution{
					ID: execID, ProfileID: store.DefaultProfileID, WorkspaceID: "ws-blob-int",
					LoopRunID: "run-blob-int", Kind: execution.KindWorker,
					Generation: &gen, NodeID: &nodeID, ItemIndex: &itemIdx,
					Attempt: 1, CellEpoch: 1,
					Status: execution.StatusCompleted, QueuedAt: now, EndedAt: now.Add(time.Second),
				})
				if _, err := db.DB().ExecContext(ctx, `
				INSERT INTO loop_generation_outputs (
					loop_run_id, generation, node_id, item_index,
					status, output_ref, execution_id, attempt, epoch
				) VALUES ('run-blob-int', 1, ?, ?, 'succeeded', ?, ?, 1, 1)`,
					nodeID, itemIdx, ref, execID,
				); err != nil {
					t.Fatalf("insert output for %s: %v", execID, err)
				}
				return execution.Key{
					ReadScope:   actor.ReadScope{ProfileID: store.DefaultProfileID},
					WorkspaceID: "ws-blob-int",
					RunID:       "run-blob-int",
					ExecutionID: execID,
				}
			}

			// 1. Two executions sharing the same content-addressed blob both read cleanly.
			sharedPayload := `{"result":"shared-valid-payload"}`
			sharedRef := looppkg.OutputRefForPayload(json.RawMessage(sharedPayload))
			if _, err := db.DB().ExecContext(ctx, `
			INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at)
			VALUES (?, ?, ?, ?, ?)`,
				sharedRef, sharedPayload, len(sharedPayload), stamp, stamp,
			); err != nil {
				t.Fatalf("insert shared blob: %v", err)
			}
			keyA := seedBlobExec("exec-shared-a", "node_shared", 0, sharedRef)
			keyB := seedBlobExec("exec-shared-b", "node_shared", 1, sharedRef)
			for _, k := range []execution.Key{keyA, keyB} {
				page, err := db.ReadLoopExecutionResult(ctx, k, 0, execution.MaxResultPageBytes)
				if err != nil {
					t.Fatalf("ReadLoopExecutionResult(%s) error = %v", k.ExecutionID, err)
				}
				got, decErr := base64.StdEncoding.DecodeString(page.DataBase64)
				if decErr != nil || string(got) != sharedPayload {
					t.Fatalf("ReadLoopExecutionResult(%s) = (%q, %v), want %q",
						k.ExecutionID, string(got), decErr, sharedPayload)
				}
			}

			// 2. Content-addressed blob replaced with same-length valid JSON fails with ErrResultCorrupt.
			origPayload := `{"value":"aaaa"}`
			tamperedPayload := `{"value":"zzzz"}`
			hashRef := looppkg.OutputRefForPayload(json.RawMessage(origPayload))
			if _, err := db.DB().ExecContext(ctx, `
			INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at)
			VALUES (?, ?, ?, ?, ?)`,
				hashRef, tamperedPayload, len(tamperedPayload), stamp, stamp,
			); err != nil {
				t.Fatalf("insert tampered-hash blob: %v", err)
			}
			hashKey := seedBlobExec("exec-bad-hash", "node_bad_hash", 0, hashRef)
			_, err := db.ReadLoopExecutionResult(ctx, hashKey, 0, execution.MaxResultPageBytes)
			if !errors.Is(err, execution.ErrResultCorrupt) {
				t.Fatalf("ReadLoopExecutionResult(bad hash) error = %v, want ErrResultCorrupt", err)
			}

			// 3. Valid JSON blob with mismatched byte_size fails with ErrResultCorrupt.
			sizePayload := `{"value":"valid-json"}`
			if _, err := db.DB().ExecContext(ctx, `
			INSERT INTO loop_output_blobs (output_ref, payload_json, byte_size, created_at, last_used_at)
			VALUES ('blob://bad-size', ?, ?, ?, ?)`,
				sizePayload, len(sizePayload)+5, stamp, stamp,
			); err != nil {
				t.Fatalf("insert bad-size blob: %v", err)
			}
			sizeKey := seedBlobExec("exec-bad-size", "node_bad_size", 0, "blob://bad-size")
			_, err = db.ReadLoopExecutionResult(ctx, sizeKey, 0, execution.MaxResultPageBytes)
			if !errors.Is(err, execution.ErrResultCorrupt) {
				t.Fatalf(
					"ReadLoopExecutionResult(bad byte_size) error = %v, want ErrResultCorrupt",
					err,
				)
			}
		})
}
