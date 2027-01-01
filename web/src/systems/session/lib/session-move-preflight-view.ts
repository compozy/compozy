import type { SessionMoveCapture } from "@compozy/client-core/transcript";
import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_management";
/**
 * Maps the controller's preflight (`POST /api/session-moves/preflight`) to the move dialog's view
 * models (`_uiux.md` S2). Pure: the container passes the computer registry lookup in, so rows get
 * the computer's mark without this module reading the registry.
 */
import { apiErrorMessage } from "@/lib/api-client";
import type { ComputerIconKind, ComputerPlatform, ComputerStatus } from "@/systems/computers/types";

import type {
  SessionMovePreflightResponse,
  SessionMovePreflightTarget,
} from "../adapters/session-move-api";
import type { SessionReleaseCheckoutPreview } from "../adapters/session-release-checkout-api";
import type { ComputerMoveWriterPayload } from "../types";
import type {
  SessionMoveIgnoredFacts,
  SessionMoveProfileChoice,
  SessionMoveProfileOption,
  SessionMoveReleaseHold,
  SessionMoveRequestStatus,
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
export function sessionMoveSizeLabel(bytes: number, locale: Locale): string {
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
  return `${rounded.toLocaleString(locale, { maximumFractionDigits: 1, useGrouping: false })} ${unit}`;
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
  sessionModel: string,
  locale: Locale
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
      ? {
          model: sessionModel || m.session_management_this_sessions_model({}, { locale }),
          // An agent without a pinned model runs its provider's default on the target.
          fallback:
            target.runtime.model || m.session_management_agent_model_fallback({}, { locale }),
        }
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
    refusal: refused
      ? (apiErrorMessage(target.refusal) ??
        m.session_management_computer_name_cant_take_it(
          { computer_name: target.computer_name },
          { locale }
        ))
      : null,
    permissionWarnings: (target.warnings ?? []).map(warning => ({
      code: warning.code,
      path: warning.path,
    })),
    // The refusal names no clone path: the target clones into its projects folder.
    clone: clone
      ? {
          originUrl: clone.originUrl,
          path: m.session_management_the_projects_folder({}, { locale }),
        }
      : null,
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
  sessionModel = "",
  locale: Locale = getLocale()
): SessionMoveTargetRow[] {
  const rows = response.targets.map(target => targetRow(target, mark, sessionModel, locale));
  return [...rows.filter(row => row.refusal === null), ...rows.filter(row => row.refusal !== null)];
}

/** What moves, from the preflight capture. The preflight counts files, not lines. */
export function sessionMoveCaptureView(
  capture: SessionMovePreflightResponse["capture"],
  locale: Locale
): SessionMoveCapture | null {
  if (!capture) return null;
  return {
    branch: capture.branch,
    unpushedCommits: capture.unpushed_commits,
    changedFiles: capture.staged_files + capture.unstaged_files,
    sizeLabel: sessionMoveSizeLabel(capture.estimated_bytes, locale),
  };
}

/** The ignored-files facts for the Q19 warning (UT-066). */
export function sessionMoveIgnoredFacts(
  capture: SessionMovePreflightResponse["capture"],
  locale: Locale
): SessionMoveIgnoredFacts | null {
  if (!capture) return null;
  return {
    runsInWorkspaceRoot: capture.runs_in_workspace_root,
    entries: capture.ignored_entries,
    sizeLabel: sessionMoveSizeLabel(capture.ignored_bytes, locale),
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
export function sessionMovePullRequestLabel(
  response: SessionMovePreflightResponse,
  locale: Locale
): string | null {
  return response.monitors.some(
    monitor => monitor.kind === "pull_request" && monitor.recreate_on_target
  )
    ? m.session_management_the_pull_request({}, { locale })
    : null;
}

/** The refusal that blocks the whole dialog, with its sentence in the language of the user. */
export function sessionMoveSessionRefusal(
  response: SessionMovePreflightResponse | undefined
): NonNullable<SessionMovePreflightResponse["refusal"]> | null {
  const refusal = response?.refusal;
  return refusal ? { ...refusal, message: apiErrorMessage(refusal) ?? refusal.message } : null;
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

const ACCESS_ACTION = (locale: Locale) =>
  ({
    upgrade: {
      get error() {
        return m.session_management_moving_sessions_needs_compozy_pro({}, { locale });
      },
      get label() {
        return m.session_management_upgrade({}, { locale });
      },
    },
    link: {
      get error() {
        return m.session_management_link_this_computer_to_your_account_to_move({}, { locale });
      },
      get label() {
        return m.session_management_link_this_computer({}, { locale });
      },
    },
  }) as const;

export function sessionMoveRequestFeedback(
  live: SessionMoveRequestStatus,
  confirming: boolean,
  feedback: {
    accessReason: SessionMoveAccessReason | null;
    sessionRefusal: SessionMovePreflightResponse["refusal"];
    preflightError: string | null;
    retryPreflight: (() => void) | undefined;
    error: string | null;
  },
  onAccess: Record<SessionMoveAccessReason, () => void>,
  locale: Locale
) {
  const { accessReason, sessionRefusal, preflightError, retryPreflight, error } = feedback;
  let status = live;
  if (accessReason || sessionRefusal || (live === "proposed" && preflightError)) {
    status = "refused";
  } else if (live === "proposed" && confirming) {
    status = "confirming";
  }
  return {
    status,
    error:
      preflightError ??
      (accessReason ? ACCESS_ACTION(locale)[accessReason].error : null) ??
      sessionRefusal?.message ??
      error,
    errorTone: accessReason ? ("brand" as const) : ("destructive" as const),
    errorAction: accessReason
      ? { label: ACCESS_ACTION(locale)[accessReason].label, onAction: onAccess[accessReason] }
      : retryPreflight
        ? { label: m.session_management_try_again({}, { locale }), onAction: retryPreflight }
        : null,
  };
}

/** The profile the reviewed preflight resolved for a target (`target.profile`), or null (C3). */
export function preflightTargetProfile(
  response: SessionMovePreflightResponse | undefined,
  targetId: string | null
): SessionMoveProfileOption | null {
  const profile = response?.targets.find(target => target.computer_id === targetId)?.profile;
  const id = profile?.id?.trim() ?? "";
  return id === "" ? null : { id, name: profile?.name?.trim() || id };
}

// inspectTarget puts destination failures on a row. A missing or identical destination
// can also fail during resolution, before the controller builds that row.
function profileSourceRefusal(targeted: SessionMovePreflightResponse, targetId: string) {
  const refusal = targeted.refusal;
  if (!refusal || targeted.targets.length > 0 || refusal.computer === targetId) return null;
  if (refusal.code === "move_same_computer" || refusal.code === "computer_not_found") return null;
  return refusal;
}

/**
 * Keep the session-wide facts and replace only the reviewed profile's row (C3).
 * A source refusal blocks the whole dialog and must also clear the old profile's facts.
 */
export function withTargetPreflight(
  response: SessionMovePreflightResponse | undefined,
  targeted: SessionMovePreflightResponse | undefined,
  targetId: string | null,
  locale: Locale = getLocale()
): SessionMovePreflightResponse | undefined {
  if (!response || !targeted || targetId === null) return response;
  const fresh = targeted.targets.find(target => target.computer_id === targetId);
  const refusal = response.refusal ?? profileSourceRefusal(targeted, targetId);
  const targets = response.targets.map(target => {
    if (target.computer_id !== targetId) return target;
    if (fresh) return fresh;
    return {
      computer_id: target.computer_id,
      computer_name: target.computer_name,
      status: target.status,
      eligible: false,
      refusal: targeted.refusal ?? {
        code: "move_preflight_refused",
        message: m.session_management_couldnt_check_computer_id_for_this_profile(
          {
            computer_id: target.computer_name || target.computer_id,
          },
          { locale }
        ),
      },
    };
  });
  return {
    ...response,
    targets,
    refusal,
    eligible: !refusal && targets.some(target => target.eligible),
  };
}

/**
 * The targeted read answers for the chosen computer and the chosen profile: only then may the
 * start request use it (C3).
 */
export function targetPreflightMatches(
  targeted: SessionMovePreflightResponse | undefined,
  targetId: string | null,
  profileId: string
): boolean {
  const fresh = targeted?.targets.find(target => target.computer_id === targetId);
  return fresh !== undefined && fresh.profile?.id?.trim() === profileId;
}

/**
 * The profile line for the chosen target (C3): the target's profiles, with the profile the reviewed
 * preflight resolved selected. That profile stays listed while the target's list loads.
 */
export function sessionMoveProfileChoice(
  resolved: SessionMoveProfileOption | null,
  profiles: readonly SessionMoveProfileOption[] | undefined,
  onChange: (profileId: string) => void
): SessionMoveProfileChoice | null {
  if (!resolved) return null;
  const listed = profiles ?? [];
  const options = listed.some(profile => profile.id === resolved.id)
    ? listed
    : [resolved, ...listed];
  return { value: resolved.id, options, onChange };
}

/** The start request's target: the computer and the profile id the reviewed preflight resolved. */
export function sessionMoveStartTarget(
  response: SessionMovePreflightResponse | undefined,
  targetId: string
): { computer: string; profile: string } {
  return { computer: targetId, profile: preflightTargetProfile(response, targetId)?.id ?? "" };
}
