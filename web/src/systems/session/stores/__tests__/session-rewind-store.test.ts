// Suite: session-rewind-store
// Invariant: XState Store owns rewind picker/dialog/unresolved-attempt state and dialog error
// ownership transitions so dismissing or reopening never drops an unresolved attempt and stale
// async completions cannot clear or overwrite newer errors.
import { describe, expect, it } from "vitest";

import type { UnresolvedRewindAttempt } from "../../lib/session-rewind-dialog-actions";
import {
  sessionCheckpointPickerStoreLogic,
  sessionRewindDialogStoreLogic,
  sessionWindowRewindStoreLogic,
} from "../session-rewind-store";

function unresolvedAttemptFixture(): UnresolvedRewindAttempt {
  return {
    target: {
      messageId: "msg-003",
      promptPreview: "Locked prompt",
      attachmentCount: 0,
    },
    request: {
      message_id: "msg-003",
      idempotency_key: "idem-locked-1",
      expected_epoch: 0,
      expected_generation: 5,
      expected_max_sequence: 40,
      restore_files: false,
    },
    mode: "conversation",
    preview: {
      target_message_id: "msg-003",
      target_prompt_preview: "Locked prompt",
      target_attachment_count: 0,
      transcript_epoch: 0,
      generation: 5,
      max_sequence: 40,
      discarded_turns: 1,
      discarded_messages: 2,
      active_turn_running: false,
      active_turn_id: "",
      has_open_decision: false,
      pending_inputs: 0,
      file_restore_eligible: false,
      file_restore_ineligible_reason: "",
      has_hidden_conflicts: false,
      conflicting_sessions: [],
      head_moved: false,
      files_to_restore: [],
      files_next_cursor: "",
      files_truncated: false,
      total_files_to_restore: 0,
    },
    extraFiles: [],
    error: {
      code: "rewind_outcome_unknown",
      title: "Rewind outcome unconfirmed",
      description: "Retry unchanged.",
      canSwitchToConversationOnly: false,
      attemptLocked: true,
      blocksConfirm: true,
    },
  };
}

describe("session-rewind-store", () => {
  it("preserves unresolved attempts across dialog close, picker open, and new target selection", () => {
    const store = sessionWindowRewindStoreLogic.createStore();
    const attempt = unresolvedAttemptFixture();

    store.trigger.dialogOpened({ target: attempt.target, fromPicker: true });
    store.trigger.unresolvedAttemptUpdated({ attempt });
    store.trigger.dialogClosed();

    expect(store.getSnapshot().context.dialog).toBeNull();
    expect(store.getSnapshot().context.unresolvedAttempt).toEqual(attempt);

    // Attempting to open picker or return to picker while locked reopens the locked dialog instead.
    store.trigger.pickerOpened({ initialQuery: "other" });
    expect(store.getSnapshot().context.picker.open).toBe(false);
    expect(store.getSnapshot().context.dialog?.target.messageId).toBe("msg-003");

    store.trigger.returnedToPicker();
    expect(store.getSnapshot().context.picker.open).toBe(false);

    // Once resolved, returning to picker works normally.
    store.trigger.unresolvedAttemptUpdated({ attempt: null });
    store.trigger.dialogOpened({ target: attempt.target, fromPicker: true });
    store.trigger.returnedToPicker();
    expect(store.getSnapshot().context.picker.open).toBe(true);
    expect(store.getSnapshot().context.dialog).toBeNull();
  });

  it("preserves typed picker search query on Back and resets it only on a fresh picker flow", () => {
    const store = sessionWindowRewindStoreLogic.createStore();
    const target = unresolvedAttemptFixture().target;

    store.trigger.pickerOpened({ initialQuery: "" });
    expect(store.getSnapshot().context.picker).toEqual({ open: true, query: "", nonce: 1 });

    store.trigger.pickerQueryChanged({ query: "migration" });
    store.trigger.dialogOpened({ target, fromPicker: true });
    expect(store.getSnapshot().context.picker.open).toBe(false);
    expect(store.getSnapshot().context.picker.query).toBe("migration");

    // Clicking Back reopens the picker with the typed query intact.
    store.trigger.returnedToPicker();
    expect(store.getSnapshot().context.picker).toEqual({
      open: true,
      query: "migration",
      nonce: 1,
    });
    expect(store.getSnapshot().context.dialog).toBeNull();

    // Starting a brand-new picker flow resets the query and advances the nonce.
    store.trigger.pickerClosed();
    store.trigger.pickerOpened({ initialQuery: "auth" });
    expect(store.getSnapshot().context.picker).toEqual({ open: true, query: "auth", nonce: 2 });
  });

  it("guards async error clears and writes by monotonic owner sequence", () => {
    const store = sessionRewindDialogStoreLogic.createStore();

    store.trigger.errorOwnerClaimed();
    const owner1 = store.getSnapshot().context.errorOwnerSeq;
    store.trigger.errorOwnerClaimed();
    const owner2 = store.getSnapshot().context.errorOwnerSeq;

    store.trigger.errorRecorded({
      owner: owner2,
      state: {
        code: "rewind_fence_conflict",
        title: "Newer error",
        description: "Owned by request 2",
        canSwitchToConversationOnly: false,
      },
    });

    // Stale request 1 cannot clear or overwrite request 2's error.
    store.trigger.errorCleared({ owner: owner1 });
    expect(store.getSnapshot().context.ownedError?.state.title).toBe("Newer error");

    store.trigger.errorRecorded({
      owner: owner1,
      state: {
        code: "network_error",
        title: "Stale error",
        description: "Should be ignored",
        canSwitchToConversationOnly: false,
      },
    });
    expect(store.getSnapshot().context.ownedError?.state.title).toBe("Newer error");

    // Request 2 can clear its own error.
    store.trigger.errorCleared({ owner: owner2 });
    expect(store.getSnapshot().context.ownedError).toBeNull();

    // Even after a newer owner clears ownedError back to null, stale request 1 cannot write an error.
    store.trigger.errorRecorded({
      owner: owner1,
      state: {
        code: "network_error",
        title: "Late stale error",
        description: "Must be ignored after newer owner cleared",
        canSwitchToConversationOnly: false,
      },
    });
    expect(store.getSnapshot().context.ownedError).toBeNull();
  });

  it("tracks picker query and stale refresh indicator per instance", () => {
    const store = sessionCheckpointPickerStoreLogic.createStore({ initialQuery: "seed" });
    expect(store.getSnapshot().context).toEqual({ query: "seed", staleRefreshing: false });

    store.trigger.queryChanged({ query: "needle" });
    store.trigger.staleRefreshingChanged({ refreshing: true });
    expect(store.getSnapshot().context).toEqual({ query: "needle", staleRefreshing: true });
  });
});
