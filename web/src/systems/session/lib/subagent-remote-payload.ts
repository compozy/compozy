import type { SubagentPayload } from "../adapters/subagent-api";
import type {
  SubagentAbsentView,
  SubagentCodeReturnState,
  SubagentCodeReturnView,
  SubagentComputerView,
  SubagentConnection,
  SubagentFailureView,
  SubagentFileReturnState,
  SubagentFileReturnView,
  SubagentRemoteStart,
  SubagentRemoteWait,
  SubagentView,
} from "../components/subagents/types";

const CONNECTIONS: readonly SubagentConnection[] = ["connected", "offline", "removed"];
const STARTS: readonly SubagentRemoteStart[] = ["pending", "unknown", "confirmed"];
const WAITS: readonly SubagentRemoteWait[] = ["slot", "quota", "subagents", "approval", "question"];
const CODE_STATES: readonly SubagentCodeReturnState[] = [
  "pending",
  "returned",
  "no_commits",
  "too_large",
  "failed",
];
const FILE_STATES: readonly SubagentFileReturnState[] = [
  "pending",
  "returned",
  "no_files",
  "too_large",
  "failed",
];
const MERGES: readonly SubagentCodeReturnView["merge"][] = ["clean", "conflicts", "unknown"];

const text = (value: string | null | undefined): string | null => value?.trim() || null;

function known<T extends string>(values: readonly T[], value: string | null | undefined): T | null {
  return values.find(item => item === value) ?? null;
}

function absentView(absent: NonNullable<SubagentPayload["computer"]>["absent"]) {
  if (!absent || absent.skills_total + absent.mcp_servers_total === 0) return null;
  return absent satisfies SubagentAbsentView;
}

function failureView(
  failure: NonNullable<SubagentPayload["computer"]>["failure"]
): SubagentFailureView | null {
  const code = text(failure?.code);
  return code === null ? null : { code, name: text(failure?.name) };
}

/**
 * A value from a newer daemon never reads as more certain than it is: an unknown connection is
 * offline, and an unknown start is not confirmed.
 */
function computerView(computer: SubagentPayload["computer"]): SubagentComputerView | null {
  if (!computer) return null;
  return {
    id: computer.id,
    name: text(computer.name) ?? computer.id,
    session_id: text(computer.session_id),
    workspace_id: text(computer.workspace_id),
    connection: known(CONNECTIONS, computer.connection) ?? "offline",
    start: known(STARTS, computer.start) ?? "unknown",
    stop_requested: computer.cancel === "requested",
    waiting_for: known(WAITS, computer.waiting_for),
    account_label: text(computer.account_label),
    last_contact_at: text(computer.last_contact_at),
    absent: absentView(computer.absent),
    failure: failureView(computer.failure),
  };
}

/** A state that this app does not know shows no group, because no text describes it. */
function codeReturnView(code: SubagentPayload["code_return"]): SubagentCodeReturnView | null {
  const state = known(CODE_STATES, code?.state);
  if (!code || state === null) return null;
  return {
    state,
    ref: text(code.ref),
    commits: code.commits,
    changed_files: code.changed_files ?? [],
    changed_files_total: code.changed_files_total,
    uncommitted_files: code.uncommitted_files,
    merge: known(MERGES, code.merge) ?? "unknown",
    expires_at: text(code.expires_at),
  };
}

function fileReturnView(files: SubagentPayload["file_return"]): SubagentFileReturnView | null {
  const state = known(FILE_STATES, files?.state);
  if (!files || state === null) return null;
  return {
    state,
    path: text(files.path),
    files: files.files ?? [],
    files_total: files.files_total,
    bytes: files.bytes,
    skipped: files.skipped ?? [],
    expires_at: text(files.expires_at),
  };
}

/** Where the subagent runs and what came back from it. */
export function subagentRemoteFields(
  payload: SubagentPayload
): Required<Pick<SubagentView, "computer" | "placement" | "code_return" | "file_return">> {
  return {
    computer: computerView(payload.computer),
    placement: payload.placement ?? null,
    code_return: codeReturnView(payload.code_return),
    file_return: fileReturnView(payload.file_return),
  };
}
