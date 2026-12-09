/**
 * Maps the controller's preflight (`POST /api/session-moves/preflight`) to the move dialog's view
 * models (`_uiux.md` S2). Pure: the container passes the computer registry lookup in, so rows get
 * the computer's mark without this module reading the registry.
 */
import type {
  ComputerIconKind,
  ComputerPlatform,
  ComputerStatus,
} from "@/systems/computers/mocks/remote-computers-types";

import type {
  SessionMovePreflightResponse,
  SessionMovePreflightTarget,
} from "../adapters/session-move-api";
import type { SessionReleaseCheckoutPreview } from "../adapters/session-release-checkout-api";
import type { ComputerMoveWriterPayload } from "../types";
import type {
  SessionMoveCapture,
  SessionMoveIgnoredFacts,
  SessionMoveReleaseHold,
  SessionMoveTargetRow,
  SessionMoveWriter,
} from "./session-move-view";

/** The computer's mark, from the registry. Unknown computers fall back to a generic server. */
export interface SessionMoveComputerMark {
  platform: ComputerPlatform;
  iconKind: ComputerIconKind;
}

export type SessionMoveComputerMarkLookup = (computerId: string) => SessionMoveComputerMark;

/** "4.2 MB", "312 MB", "96 B": one decimal above a kilobyte, dropped when it is zero. */
export function sessionMoveSizeLabel(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 1_024) return `${Math.max(0, Math.round(bytes || 0))} B`;
  const units = ["KB", "MB", "GB"] as const;
  let value = bytes;
  let unit: (typeof units)[number] = "KB";
  for (const next of units) {
    value /= 1_024;
    unit = next;
    if (value < 1_024) break;
  }
  const rounded = Math.round(value * 10) / 10;
  return `${Number.isInteger(rounded) ? rounded.toFixed(0) : rounded.toFixed(1)} ${unit}`;
}

const KNOWN_STATUSES: ReadonlySet<string> = new Set([
  "connected",
  "connecting",
  "offline",
  "needs_attention",
  "needs_pro",
  "incompatible",
  "disabled",
]);

function statusOf(status: string): ComputerStatus {
  return (KNOWN_STATUSES.has(status) ? status : "offline") as ComputerStatus;
}

/**
 * A target without the project that can clone it: the `move_project_not_found` refusal with
 * `can_add_project` and the source's `origin_url`. The operator chooses "Add project and move".
 */
export function preflightAddProject(
  target: SessionMovePreflightTarget
): { originUrl: string } | null {
  const refusal = target.refusal;
  if (refusal?.code !== "move_project_not_found" || refusal.can_add_project !== true) return null;
  const originUrl = refusal.origin_url?.trim() ?? "";
  return originUrl === "" ? null : { originUrl };
}

/**
 * A branch held by this session's kept worktree on the target: the target carries the removal
 * preview (`release_preview`) with the `move_branch_held_by_retained_worktree` refusal.
 */
export function preflightReleasePreview(
  target: SessionMovePreflightTarget
): SessionReleaseCheckoutPreview | null {
  return target.release_preview ?? null;
}

/** The release block of a branch held by this session's kept worktree on the target. */
export function sessionMoveReleaseHold(
  branch: string,
  preview: SessionReleaseCheckoutPreview
): SessionMoveReleaseHold {
  return {
    branch,
    files: preview.differing_files.map(file => ({ path: file.path })),
    ignoredCount: preview.ignored.count,
  };
}

function targetRow(
  target: SessionMovePreflightTarget,
  mark: SessionMoveComputerMarkLookup,
  sessionModel: string
): SessionMoveTargetRow {
  const clone = preflightAddProject(target);
  const release = preflightReleasePreview(target);
  const branch = target.branch;
  const derived =
    branch?.state === "derived" && branch.target_name && branch.target_name !== branch.name
      ? { branch: branch.name, derived: branch.target_name }
      : null;
  const fallback =
    target.runtime?.fallback === true
      ? { model: sessionModel || "This session's model", fallback: target.runtime.model }
      : null;
  // A missing project the target can clone and a branch held by this session's kept worktree
  // are not refusals: the operator chooses "Add project and move" or "Release and move".
  const refused = !target.eligible && clone === null && release === null;
  return {
    computerId: target.computer_id,
    name: target.computer_name || target.computer_id,
    ...mark(target.computer_id),
    status: statusOf(target.status),
    projectPath: target.project?.path ?? null,
    refusal: refused ? target.refusal?.message || `${target.computer_name} can't take it.` : null,
    // The refusal names no clone path: the target clones into its projects folder.
    clone: clone ? { originUrl: clone.originUrl, path: "the projects folder" } : null,
    derivedBranch: derived,
    runtimeFallback: fallback,
    releaseHold: release ? sessionMoveReleaseHold(branch?.name ?? "", release) : null,
    defaultProfile: target.profile?.name ?? null,
  };
}

/**
 * Eligible rows first, each group in the controller's order. `sessionModel` names the model the
 * runtime-fallback note says is missing on the target.
 */
export function sessionMoveTargetRows(
  response: SessionMovePreflightResponse,
  mark: SessionMoveComputerMarkLookup,
  sessionModel = ""
): SessionMoveTargetRow[] {
  const rows = response.targets.map(target => targetRow(target, mark, sessionModel));
  return [...rows.filter(row => row.refusal === null), ...rows.filter(row => row.refusal !== null)];
}

/** What moves, from the preflight capture. The preflight counts files, not lines. */
export function sessionMoveCaptureView(
  capture: SessionMovePreflightResponse["capture"]
): SessionMoveCapture | null {
  if (!capture) return null;
  return {
    branch: capture.branch,
    unpushedCommits: capture.unpushed_commits,
    changedFiles: capture.staged_files + capture.unstaged_files,
    sizeLabel: sessionMoveSizeLabel(capture.estimated_bytes),
  };
}

/** The ignored-files facts for the Q19 warning (UT-066). */
export function sessionMoveIgnoredFacts(
  capture: SessionMovePreflightResponse["capture"]
): SessionMoveIgnoredFacts | null {
  if (!capture) return null;
  return {
    runsInWorkspaceRoot: capture.runs_in_workspace_root,
    entries: capture.ignored_entries,
    sizeLabel: sessionMoveSizeLabel(capture.ignored_bytes),
    partial: capture.ignored_bytes_partial,
    regenerablePresent: capture.ignored_regenerable_present,
  };
}

/** The writer list that stops before the copy. `previous` marks writers that appeared since. */
export function sessionMovePreflightWriters(
  writers: readonly ComputerMoveWriterPayload[],
  previous: readonly string[] | null = null
): SessionMoveWriter[] {
  const known = previous === null ? null : new Set(previous);
  return writers.map(writer => ({
    id: writer.id,
    name: writer.name,
    command: writer.command ?? "",
    kind: writer.kind === "terminal" ? "terminal" : "process",
    ...(known !== null && !known.has(writer.id) ? { isNew: true } : {}),
  }));
}

/** Monitors that do not follow the session: they are cancelled and the agent is told. */
export function sessionMoveMonitorsCancelled(response: SessionMovePreflightResponse): number {
  return response.monitors.filter(monitor => !monitor.recreate_on_target).length;
}

/** A pull request watch the target recreates, as the note names it. */
export function sessionMovePullRequestLabel(response: SessionMovePreflightResponse): string | null {
  return response.monitors.some(
    monitor => monitor.kind === "pull_request" && monitor.recreate_on_target
  )
    ? "The pull request"
    : null;
}

/** The session-level refusal codes that open the Pro or link prompt instead (`_uiux.md` S11). */
export type SessionMoveAccessReason = "upgrade" | "link";

export function sessionMoveAccessReason(
  code: string | null | undefined
): SessionMoveAccessReason | null {
  if (code === "move_requires_pro") return "upgrade";
  if (code === "move_requires_linked_computer") return "link";
  return null;
}
