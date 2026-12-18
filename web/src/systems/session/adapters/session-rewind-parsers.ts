import type {
  RecoverCheckoutRewindResponse,
  SessionCheckpointFileState,
  SessionCheckpointPayload,
  SessionCheckpointsResponse,
  SessionRewindConflictingSession,
  SessionRewindFileAction,
  SessionRewindPreviewResponse,
  SessionRewindRestoredFile,
  SessionRewindResult,
} from "./session-rewind-api";

const VALID_FILE_ACTIONS: ReadonlySet<string> = new Set(["modified", "deleted", "created"]);
const VALID_FILE_STATES: ReadonlySet<string> = new Set([
  "ready",
  "unavailable",
  "failed",
  "pruned",
]);

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function asString(value: unknown, fallback = ""): string {
  return typeof value === "string" ? value : fallback;
}

function asNumber(value: unknown, fallback = 0): number {
  return typeof value === "number" && Number.isFinite(value) ? value : fallback;
}

function asBoolean(value: unknown, fallback = false): boolean {
  return typeof value === "boolean" ? value : fallback;
}

function parseConflictingSessions(value: unknown): SessionRewindConflictingSession[] {
  if (!Array.isArray(value)) return [];
  const rows: SessionRewindConflictingSession[] = [];
  for (const item of value) {
    if (!isRecord(item) || typeof item.session_id !== "string") continue;
    rows.push({
      session_id: item.session_id,
      title: asString(item.title, item.session_id),
      state: asString(item.state, "active"),
    });
  }
  return rows;
}

function parseFileChanges(value: unknown): SessionRewindRestoredFile[] | null {
  if (value === undefined || value === null) return [];
  if (!Array.isArray(value)) return null;
  const rows: SessionRewindRestoredFile[] = [];
  for (const item of value) {
    if (!isRecord(item) || typeof item.path !== "string" || item.path.trim() === "") {
      return null;
    }
    if (typeof item.action !== "string" || !VALID_FILE_ACTIONS.has(item.action)) {
      return null;
    }
    rows.push({
      path: item.path,
      action: item.action as SessionRewindFileAction,
      ...(typeof item.mode === "string" ? { mode: item.mode } : {}),
      ...(typeof item.insertions === "number" && Number.isFinite(item.insertions)
        ? { insertions: item.insertions }
        : {}),
      ...(typeof item.deletions === "number" && Number.isFinite(item.deletions)
        ? { deletions: item.deletions }
        : {}),
    });
  }
  return rows;
}

function parseCheckpointItem(value: unknown): SessionCheckpointPayload | null {
  if (!isRecord(value) || typeof value.message_id !== "string") return null;
  const rawState = asString(value.file_state, "unavailable");
  const fileState: SessionCheckpointFileState = VALID_FILE_STATES.has(rawState)
    ? (rawState as SessionCheckpointFileState)
    : "unavailable";
  return {
    message_id: value.message_id,
    turn_id: asString(value.turn_id),
    checkpoint_index: asNumber(value.checkpoint_index),
    sequence: asNumber(value.sequence),
    created_at: asString(value.created_at),
    prompt_preview: asString(value.prompt_preview),
    attachment_count: asNumber(value.attachment_count),
    file_state: fileState,
    unavailable_reason: asString(value.unavailable_reason),
    files_changed: asNumber(value.files_changed),
    insertions: asNumber(value.insertions),
    deletions: asNumber(value.deletions),
    ...(typeof value.checkout_root === "string" ? { checkout_root: value.checkout_root } : {}),
    ...(typeof value.head_sha === "string" ? { head_sha: value.head_sha } : {}),
  };
}

export function parseCheckpointsResponse(value: unknown): SessionCheckpointsResponse | null {
  if (
    !isRecord(value) ||
    typeof value.session_id !== "string" ||
    !Array.isArray(value.checkpoints)
  ) {
    return null;
  }
  const checkpoints: SessionCheckpointPayload[] = [];
  for (const item of value.checkpoints) {
    const parsed = parseCheckpointItem(item);
    if (parsed) checkpoints.push(parsed);
  }
  return {
    session_id: value.session_id,
    transcript_epoch: asNumber(value.transcript_epoch),
    generation: asNumber(value.generation),
    max_sequence: asNumber(value.max_sequence),
    rewind_eligible: asBoolean(value.rewind_eligible, true),
    rewind_ineligible_reason: asString(value.rewind_ineligible_reason),
    file_restore_supported: asBoolean(value.file_restore_supported),
    file_restore_eligible: asBoolean(value.file_restore_eligible),
    file_restore_ineligible_reason: asString(value.file_restore_ineligible_reason),
    has_hidden_conflicts: asBoolean(value.has_hidden_conflicts),
    conflicting_sessions: parseConflictingSessions(value.conflicting_sessions),
    checkpoints,
    next_cursor: asString(value.next_cursor),
  };
}

export function parsePreviewResponse(
  value: unknown,
  options: { paged?: boolean } = {}
): SessionRewindPreviewResponse | null {
  if (!isRecord(value) || typeof value.target_message_id !== "string") {
    return null;
  }
  const filesToRestore = parseFileChanges(value.files_to_restore);
  if (filesToRestore === null) {
    return null;
  }
  const filesTruncated = asBoolean(value.files_truncated);
  const totalFilesToRestore = asNumber(value.total_files_to_restore);
  if (totalFilesToRestore < 0 || filesToRestore.length > totalFilesToRestore) {
    return null;
  }
  if (!options.paged && !filesTruncated && filesToRestore.length !== totalFilesToRestore) {
    return null;
  }
  const skippedPaths = Array.isArray(value.skipped_paths)
    ? value.skipped_paths.filter((item): item is string => typeof item === "string")
    : undefined;
  return {
    target_message_id: value.target_message_id,
    target_prompt_preview: asString(value.target_prompt_preview),
    target_attachment_count: asNumber(value.target_attachment_count),
    transcript_epoch: asNumber(value.transcript_epoch),
    generation: asNumber(value.generation),
    max_sequence: asNumber(value.max_sequence),
    discarded_turns: asNumber(value.discarded_turns),
    discarded_messages: asNumber(value.discarded_messages),
    active_turn_running: asBoolean(value.active_turn_running),
    active_turn_id: asString(value.active_turn_id),
    has_open_decision: asBoolean(value.has_open_decision),
    pending_inputs: asNumber(value.pending_inputs),
    file_restore_eligible: asBoolean(value.file_restore_eligible),
    file_restore_ineligible_reason: asString(value.file_restore_ineligible_reason),
    has_hidden_conflicts: asBoolean(value.has_hidden_conflicts),
    conflicting_sessions: parseConflictingSessions(value.conflicting_sessions),
    head_moved: asBoolean(value.head_moved),
    ...(typeof value.checkpoint_head_sha === "string"
      ? { checkpoint_head_sha: value.checkpoint_head_sha }
      : {}),
    ...(typeof value.current_head_sha === "string"
      ? { current_head_sha: value.current_head_sha }
      : {}),
    ...(typeof value.restore_plan_digest === "string"
      ? { restore_plan_digest: value.restore_plan_digest }
      : {}),
    files_to_restore: filesToRestore,
    files_next_cursor: asString(value.files_next_cursor),
    files_truncated: filesTruncated,
    total_files_to_restore: totalFilesToRestore,
    ...(skippedPaths ? { skipped_paths: skippedPaths } : {}),
    ...(typeof value.checkout_root === "string" ? { checkout_root: value.checkout_root } : {}),
    ...(typeof value.recovery_checkout_root === "string" &&
    value.recovery_checkout_root.trim() !== ""
      ? { recovery_checkout_root: value.recovery_checkout_root }
      : {}),
    ...(typeof value.recovery_token === "string" && value.recovery_token.trim() !== ""
      ? { recovery_token: value.recovery_token }
      : {}),
  };
}

export function isSessionRewindResult(value: unknown): value is SessionRewindResult {
  if (!isRecord(value) || !isRecord(value.session) || !isRecord(value.rewind)) {
    return false;
  }
  return typeof value.session.id === "string" && typeof value.rewind.draft_text === "string";
}

export function isRecoverResponse(value: unknown): value is RecoverCheckoutRewindResponse {
  if (
    !isRecord(value) ||
    typeof value.recovered !== "boolean" ||
    typeof value.checkout_root !== "string" ||
    typeof value.unpinned_refs !== "number"
  ) {
    return false;
  }
  if (
    value.acknowledged_records !== undefined &&
    (typeof value.acknowledged_records !== "number" || !Number.isFinite(value.acknowledged_records))
  ) {
    return false;
  }
  if (
    value.acknowledged_recovery_ids !== undefined &&
    (!Array.isArray(value.acknowledged_recovery_ids) ||
      !value.acknowledged_recovery_ids.every(item => typeof item === "string"))
  ) {
    return false;
  }
  if (
    value.pending_cleanup_refs !== undefined &&
    (typeof value.pending_cleanup_refs !== "number" || !Number.isFinite(value.pending_cleanup_refs))
  ) {
    return false;
  }
  return true;
}
