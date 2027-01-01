import type { components } from "@compozy/client";

import { sessionRuntimeProjection } from "./session-runtime";

type SessionPayload = components["schemas"]["SessionPayload"];
type RuntimePayload = components["schemas"]["SessionRuntimePayload"];

/** What the session runs, ran, and runs next. The provider's capability list stays out. */
export type SessionRuntimeSummary = Pick<
  RuntimePayload,
  | "status"
  | "effective"
  | "last_known"
  | "selected"
  | "requested"
  | "failure"
  | "recovery"
  | "generation"
  | "acp_session_id"
  | "selection_revision"
>;

/** Payload fields that the phone keeps as the computer sends them. */
const PAYLOAD_FIELDS = [
  "id",
  "name",
  "type",
  "instance_id",
  "instance_summary",
  "agent_name",
  "profile_name",
  "badge",
  "board_column",
  "state",
  "created_at",
  "updated_at",
  "archived_at",
  "pinned_at",
  "later",
  "returned_from_later_at",
  "waiting_on",
  "restart",
  "attention",
  "attention_dismissible",
  "attention_acknowledgeable",
  "attention_acknowledged",
  "annotated",
  "attention_changed_at",
  "pending_credential_count",
  "supervision",
  "failure",
  "lineage",
  "parent_title",
  "tree_parent_session_id",
  "children",
  "session_labels",
  "label_root_id",
  "worktree_id",
  "worktree_missing",
  "worktree_name",
  "branch",
  "pull_request",
  "pull_request_lookup",
  "linked_work",
  "computer_move",
  "subagent_summary",
  "process_summary",
  "monitor_summary",
  "queue",
  "activity",
  "busy_input",
  "available_commands",
] as const satisfies readonly (keyof SessionPayload)[];

type PayloadFields = Pick<SessionPayload, (typeof PAYLOAD_FIELDS)[number]>;

/**
 * The session fields that the phone shows. The names and types follow the computer's DTO, because
 * `@compozy/client-core` reads the same names.
 */
export interface SessionSummary extends PayloadFields {
  runtime: SessionRuntimeSummary;
  /** Provider that runs the agent now, or that ran it last. It picks the provider mark. */
  provider: string | null;
  /** A turn is in progress, so the phone offers "Stop". */
  turn_running: boolean;
  workspace_id: string;
  workspace_name: string | null;
  workspace_path: string | null;
  pending_interactions: SessionPayload["pending_interactions"];
}

/**
 * The workspace selector of a session that belongs to no single project. Its `workspace_name` is
 * null, and `projectName` gives the words.
 */
export const ALL_PROJECTS_ID = "@user";

/** Last path segment, for a project whose name is not loaded. */
function folderName(path: string | null | undefined): string | null {
  const name = path?.split(/[\\/]/).filter(Boolean).at(-1);
  return name || null;
}

/**
 * True while a turn is in progress, a stalled one included. The computer keeps `turn_id` for the
 * whole turn, and the `running` badge covers the moment before the activity arrives.
 */
function turnRunning(payload: SessionPayload): boolean {
  if (payload.state === "starting" || payload.state === "stopped") return false;
  return Boolean(payload.activity?.turn_id?.trim()) || payload.badge === "running";
}

function pickFields(payload: PayloadFields): PayloadFields {
  const picked: Partial<Record<keyof SessionPayload, unknown>> = {};
  for (const field of PAYLOAD_FIELDS) {
    if (payload[field] !== undefined) picked[field] = payload[field];
  }
  return picked as PayloadFields;
}

function runtimeSummary(runtime: RuntimePayload): SessionRuntimeSummary {
  return {
    status: runtime.status,
    effective: runtime.effective,
    last_known: runtime.last_known,
    selected: runtime.selected,
    requested: runtime.requested,
    failure: runtime.failure,
    selection_revision: runtime.selection_revision,
    recovery: runtime.recovery,
    generation: runtime.generation,
    acp_session_id: runtime.acp_session_id,
  };
}

/** Keeps the fields that the phone shows. `workspaceNames` maps a workspace ID to its name. */
export function toSessionSummary(
  payload: SessionPayload,
  workspaceNames: ReadonlyMap<string, string>
): SessionSummary {
  const path = payload.workspace_path ?? null;
  const allProjects = !payload.workspace_id && payload.scope === "user";
  const workspaceId = allProjects ? ALL_PROJECTS_ID : (payload.workspace_id ?? "");
  return {
    ...pickFields(payload),
    // Only a resolved directory confirms that a bound worktree is available again.
    // An older computer can omit both fields. Keep the path out of the phone cache.
    ...(payload.worktree_id && payload.working_dir && !payload.worktree_missing
      ? { worktree_missing: false }
      : {}),
    // A computer of an earlier release can leave these lists out.
    available_commands: payload.available_commands ?? [],
    pending_interactions: payload.pending_interactions ?? [],
    runtime: runtimeSummary(payload.runtime),
    provider: sessionRuntimeProjection(payload.runtime).current?.provider || null,
    turn_running: turnRunning(payload),
    workspace_id: workspaceId,
    workspace_name: allProjects ? null : workspaceNames.get(workspaceId) || folderName(path),
    workspace_path: path,
  };
}

/**
 * A row of the list with the values of a later read of its session. The row keeps the fields that
 * only a list read fills, and it does not take the ones that only an open session needs. The fields
 * have the order of a list read, so `shareEqual` finds a row that did not change.
 */
export function updatedRow(
  row: SessionSummary,
  session: SessionSummary,
  session_labels = row.session_labels
): SessionSummary {
  const { available_commands, instance_summary, label_root_id, queue } = row;
  const { pending_interactions, runtime, provider, turn_running } = session;
  const { workspace_id, workspace_name, workspace_path } = session;
  return {
    ...pickFields({
      ...session,
      session_labels,
      available_commands,
      instance_summary,
      label_root_id,
      queue,
    }),
    pending_interactions,
    runtime,
    provider,
    turn_running,
    workspace_id,
    workspace_name,
    workspace_path,
  };
}

/**
 * The part of a summary that the encrypted list cache keeps (Business Rule 35): the row facts,
 * without the command list, which only an open session on a live computer uses.
 */
export function toCachedSummary(summary: SessionSummary): SessionSummary {
  return { ...summary, available_commands: [] };
}
