import type { ComputerTagProps } from "@/systems/computers/components/computer-mark";

import type { SubagentPayload } from "../../adapters/subagent-api";

/**
 * Props-side view of one subagent row. Field types come from the generated
 * `SubagentPayload`; the view narrows the wire's free-string enums, names the
 * row `id`, and adds `created_at` as the roster's ordering key (the wire has
 * none). `subagentViewFromPayload` is the one mapping. These components never
 * fetch or stream.
 */
export type SubagentStatus =
  | "queued"
  | "running"
  | "waiting"
  | "completed"
  | "failed"
  | "canceled"
  | "interrupted";

export type SubagentOrigin = "delegated" | "provider_native";

export type SubagentWorkState = "working" | "waiting_for_children" | "result_available";

/**
 * The delegated child session's own activity, independent of the subagent's
 * terminal status: a child that resumed after its result settled reads `working`.
 */
export type SubagentChildActivity = "working" | "idle" | "stopped";

export type SubagentRuntimeView = SubagentPayload["runtime"];

/** `worktree`: the subagent runs on its own branch (S5); `shared`: in the parent's checkout. */
export type SubagentIsolation = "shared" | "worktree";

export type SubagentPullRequestState = "open" | "draft" | "merged" | "closed";

/**
 * `unknown`: CompozyOS could not check (no forge provider, lookup failed);
 * `none`: the forge answered with no PR. Never conflate the two (US-018).
 */
export type SubagentPullRequestStatus = "unknown" | "none" | SubagentPullRequestState;

export interface SubagentPullRequestView {
  url: string;
  number: number;
  state: SubagentPullRequestState;
}

/**
 * Daemon-observed facts of an isolated subagent's worktree. Static facts exist
 * from creation; git and PR facts are snapshotted once at settle and stay
 * `null` (absent, never zero) until then or when the read failed.
 */
export interface SubagentWorktreeView {
  id: string;
  name: string;
  branch: string;
  /** Requested ref, or the parent's HEAD sha when none was requested. */
  base_ref: string;
  base_sha: string | null;
  path: string;
  head_sha: string | null;
  commits_ahead: number | null;
  dirty_files: number | null;
  observed_at: string | null;
  /** `null` until the subagent settles. */
  pull_request_status: SubagentPullRequestStatus | null;
  /** Present only when `pull_request_status` is a PR state. */
  pull_request: SubagentPullRequestView | null;
}

/** Whether the other computer answers. `removed`: it is no longer linked. */
export type SubagentConnection = "connected" | "offline" | "removed";

/** `unknown`: the request left, and the other computer did not confirm it. */
export type SubagentRemoteStart = "pending" | "unknown" | "confirmed";

export type SubagentRemoteWait = "slot" | "quota" | "subagents" | "approval" | "question";

/** Why the work did not run on the other computer. */
export interface SubagentFailureView {
  /** The stable code of the daemon. A later daemon can send one that this app does not know. */
  code: string;
  /** The skill, agent, model or server that the computer does not have. */
  name: string | null;
}

/** The other computer that runs the subagent. */
export interface SubagentComputerView {
  id: string;
  name: string;
  /** Its icon, from the computer registry; absent when this app does not know the computer. */
  mark?: Required<Pick<ComputerTagProps, "platform" | "iconKind">> | null;
  /** The session and its workspace there; `null` until that computer confirms them. */
  session_id: string | null;
  workspace_id: string | null;
  connection: SubagentConnection;
  start: SubagentRemoteStart;
  /** A stop was requested and is not confirmed. */
  stop_requested: boolean;
  waiting_for: SubagentRemoteWait | null;
  /** The provider account that does the work; `null` when its name is not known. */
  account_label: string | null;
  last_contact_at: string | null;
  /** What the call requested and that computer does not have. */
  absent: SubagentAbsentView | null;
  /** Absent when the failure has no code. */
  failure?: SubagentFailureView | null;
}

/** Each list has the first names only; the total counts all of them. */
export interface SubagentAbsentView {
  skills: readonly string[];
  skills_total: number;
  mcp_servers: readonly string[];
  mcp_servers_total: number;
}

export type SubagentCodeReturnState =
  | "pending"
  | "returned"
  | "no_commits"
  | "too_large"
  | "failed";

/** The commits that came back from the other computer. */
export interface SubagentCodeReturnView {
  state: SubagentCodeReturnState;
  ref: string | null;
  commits: number;
  changed_files: readonly string[];
  changed_files_total: number;
  /** Files without a commit. They stayed on the other computer. */
  uncommitted_files: number;
  merge: "clean" | "conflicts" | "unknown";
  /** The last day for another try; `null` when no try is possible. */
  expires_at: string | null;
}

export type SubagentFileReturnState = "pending" | "returned" | "no_files" | "too_large" | "failed";

/** The listed files that came back. A local subagent can have them too. */
export interface SubagentFileReturnView {
  state: SubagentFileReturnState;
  path: string | null;
  files: readonly string[];
  files_total: number;
  bytes: number;
  skipped: readonly { path: string; reason: string }[];
  expires_at: string | null;
}

export type SubagentView = Pick<
  SubagentPayload,
  | "parent_session_id"
  | "child_session_id"
  | "title"
  | "progress"
  | "result_preview"
  | "error"
  | "runtime"
  | "started_at"
  | "settled_at"
  | "updated_at"
  | "delivery"
> &
  Partial<Pick<SubagentPayload, "role" | "depth" | "result" | "result_truncated" | "usage">> & {
    id: string;
    status: SubagentStatus;
    origin: SubagentOrigin;
    work_state?: SubagentWorkState | null;
    /** Absent from older daemons and provider-native rows. */
    child_activity?: SubagentChildActivity | null;
    /** When the delegated child session was archived; absent or `null` while it is not. */
    archived_at?: string | null;
    /** The child session's Needs you can be marked as seen; absent reads `false`. */
    attention_dismissible?: boolean;
    /** The operator marked the child session's failure as seen; absent reads `false`. */
    failure_seen?: boolean;
    attention_acknowledgeable?: boolean;
    attention_acknowledged?: boolean;
    /** The child session waits until a provider account has quota; absent reads `false`. */
    waiting_for_quota?: boolean;
    /** When an account returns; absent or `null` when the time is unknown. */
    quota_wait_until?: string | null;
    created_at: string;
    /** Absent reads as `shared` (older daemons, fixtures). */
    isolation?: SubagentIsolation;
    /** Only for `isolation: "worktree"`; shared subagents have no facts. */
    worktree?: SubagentWorktreeView | null;
    /** Present only when another computer runs the subagent. */
    computer?: SubagentComputerView | null;
    /** Why the subagent runs where it runs. Absent from older daemons. */
    placement?: SubagentPayload["placement"];
    /** The computer that made the placement, from the registry; absent when it is this computer. */
    placed_from?: string | null;
    code_return?: SubagentCodeReturnView | null;
    file_return?: SubagentFileReturnView | null;
  };

/** Where a subagent works, shown in the hover card only when it differs from the parent. */
export interface SubagentLocationView {
  workspace?: string | null;
  worktree?: string | null;
}
