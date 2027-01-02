import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Presentation model for one row of an automation's run accordion, for jobs
 * and triggers alike.
 *
 * Pure derivation from the persisted run + owning automation: the shared
 * formatter word and `StateGlyph`, the row's meta (what it produced or why it
 * stopped, always neutral), a client-side duration, the drawer lines (danger
 * only for a failure's cause), and the open link — present only when the
 * daemon recorded the id it points at.
 */

import type { StateGlyphState } from "@compozy/ui";
import {
  unknownProjectIdentity,
  workspaceBadgeIdentity,
  type WorkspaceBadgeIdentity,
} from "@/systems/workspace";

import {
  automationLastRunLabel,
  automationRunSkipReason,
  automationRunStateGlyph,
  checkSkipTextForLocale,
  formatRunDuration,
  type AutomationSkipReason,
} from "./automation-formatters";
import { isAutomationTrigger, type AutomationEntity } from "./automation-entity";
import { linkedActionRunText } from "./automation-linked-action";
import { isRetiredAutomationTarget } from "./automation-sentence";
import { projectAutomationTarget } from "./automation-target";
import type { AutomationRun } from "../types";

export type AutomationRunIcon = "agent" | "session" | "loop" | "task" | "manual" | "skip" | "clock";

export interface AutomationRunMeta {
  text: string;
  /** Mono identifier rendered after the text (session / loop-run / task id). */
  monoId: string | null;
}

export interface AutomationRunLink {
  kind: "session" | "loop-run";
  id: string;
  label: string;
  workspaceId?: string;
}

export interface AutomationRunDrawerLine {
  id:
    | `action-${number}`
    | "linked-action"
    | "summary"
    | "error"
    | "delivery-error"
    | "attempt"
    | "retries";
  text: string;
  tone: "default" | "destructive";
}

/** The count and the first time of the checks in a row that found nothing to start. */
export interface AutomationQuietChecks {
  count: number;
  since: string | null;
}

export interface AutomationRunView {
  id: string;
  statusLabel: string;
  glyph: StateGlyphState;
  icon: AutomationRunIcon;
  meta: AutomationRunMeta;
  /** Client-side duration; `—` until both `started_at` and `ended_at` exist. */
  duration: string;
  /** Start time, or the scheduled time for a reservation that has not begun. */
  at: string | null;
  drawerLines: AutomationRunDrawerLine[];
  link: AutomationRunLink | null;
  /** A failed run of an automation with no retries offers the fix in its drawer. */
  offerRetries: boolean;
  /** One line for a check that found nothing, with all the checks in a row that it stands for. */
  quiet?: AutomationQuietChecks;
  /** Under All projects: the project the run is attributed to. */
  project?: WorkspaceBadgeIdentity;
}

/**
 * The project a run is attributed to (its source definition's project at
 * reservation): a project, User (`""`), or Unknown project when the daemon
 * could not establish it — never coerced to User.
 */
export function automationRunProject(
  run: Pick<AutomationRun, "attribution" | "workspace_id">,
  names: ReadonlyMap<string, string>,
  locale = getLocale()
): WorkspaceBadgeIdentity {
  if (run.attribution === "unknown" || run.workspace_id == null)
    return unknownProjectIdentity(locale);
  return workspaceBadgeIdentity(run.workspace_id, names, locale);
}

const skipTextForLocale = (locale = getLocale()) =>
  ({
    concurrency_limit: m.automation_event_queue_full_detail({}, { locale }),
    fire_limit: m.automation_event_fire_limit_detail({}, { locale }),
    sign_in_required: m.automation_event_sign_in_detail({}, { locale }),
    self_overlap: m.automation_the_previous_run_was_still_going({}, { locale }),
    misfire_grace_exceeded: m.automation_compozyos_was_off_at_the_start_time({}, { locale }),
    "no inputs": m.automation_the_input_command_found_no_work({}, { locale }),
    ...checkSkipTextForLocale(locale),
  }) as const satisfies Record<AutomationSkipReason, string>;

function firstLine(text: string): string {
  return text.split("\n", 1)[0].trim();
}

/**
 * A Run now run is a job run the scheduler never reserved: manual dispatch
 * records neither a fire id nor a scheduled time (`DispatchKindManual`).
 */
function isManualRun(run: AutomationRun): boolean {
  return Boolean(run.job_id) && !run.fire_id && !run.scheduled_at;
}

function targetName(entity: AutomationEntity, locale = getLocale()): string {
  if (isRetiredAutomationTarget(entity))
    return m.automation_the_retired_task_target({}, { locale });
  const target = projectAutomationTarget(entity);
  return target.kind === "loop" ? target.loopName : target.agentName;
}

function produced(
  run: AutomationRun,
  locale = getLocale()
): AutomationRunMeta & { icon: AutomationRunIcon } {
  if (run.loop_run_id)
    return { icon: "loop", text: m.automation_loop_run({}, { locale }), monoId: run.loop_run_id };
  if (run.task_id)
    return { icon: "task", text: m.automation_archived_task({}, { locale }), monoId: run.task_id };
  if (run.session_id)
    return { icon: "session", text: m.automation_session({}, { locale }), monoId: run.session_id };
  return {
    icon: "clock",
    text: m.automation_accepted_not_started_yet({}, { locale }),
    monoId: null,
  };
}

function rowMeta(
  run: AutomationRun,
  skip: AutomationSkipReason | null,
  locale = getLocale()
): AutomationRunMeta & { icon: AutomationRunIcon } {
  if (skip) return { icon: "skip", text: skipTextForLocale(locale)[skip], monoId: null };
  if (run.status === "failed") {
    const cause = [run.error, run.delivery_error].find(value => value?.trim());
    if (cause) return { icon: "agent", text: firstLine(cause), monoId: null };
  }
  if (run.status === "canceled")
    return {
      icon: "skip",
      text: m.automation_this_run_was_canceled_2({}, { locale }),
      monoId: null,
    };
  const output = produced(run, locale);
  if (isManualRun(run) && output.monoId) {
    return {
      ...output,
      icon: "manual",
      text: m.automation_run_now_text({ text: output.text }, { locale }),
    };
  }
  return output;
}

/** Opens what the run produced, once the daemon recorded it. */
export function automationRunLink(
  run: AutomationRun,
  loopWorkspaceId: string | undefined,
  locale = getLocale()
): AutomationRunLink | null {
  if (run.loop_run_id) {
    return {
      kind: "loop-run",
      id: run.loop_run_id,
      label: m.automation_open_loop_run({}, { locale }),
      ...(loopWorkspaceId ? { workspaceId: loopWorkspaceId } : {}),
    };
  }
  if (run.session_id)
    return {
      kind: "session",
      id: run.session_id,
      label: m.automation_open_session({}, { locale }),
    };
  return null;
}

function failedLines(
  run: AutomationRun,
  noRetries: boolean,
  locale = getLocale()
): AutomationRunDrawerLine[] {
  const lines: AutomationRunDrawerLine[] = [];
  if (run.error?.trim()) lines.push({ id: "error", text: run.error, tone: "destructive" });
  if (run.delivery_error?.trim()) {
    lines.push({
      id: "delivery-error",
      text: m.automation_delivery_delivery_error(
        { delivery_error: run.delivery_error },
        { locale }
      ),
      tone: "destructive",
    });
  }
  if (lines.length === 0) {
    lines.push({
      id: "error",
      text: m.automation_the_run_failed_before_any_detail_was_recorded({}, { locale }),
      tone: "destructive",
    });
  }
  if (run.attempt > 1) {
    lines.push({
      id: "attempt",
      text: m.automation_attempt_attempt({ attempt: run.attempt }, { locale }),
      tone: "default",
    });
  }
  if (noRetries) {
    lines.push({
      id: "retries",
      text: m.automation_no_retries_are_set_so_it_stopped_here({}, { locale }),
      tone: "default",
    });
  }
  return lines;
}

function summary(text: string): AutomationRunDrawerLine[] {
  return [{ id: "summary", text, tone: "default" }];
}

function linkedActionLines(run: AutomationRun, locale = getLocale()): AutomationRunDrawerLine[] {
  const text = linkedActionRunText(run.metadata, locale);
  return text ? [{ id: "linked-action", text, tone: "default" }] : [];
}

function actionLines(actions: unknown, locale = getLocale()): AutomationRunDrawerLine[] {
  if (!Array.isArray(actions)) return [];
  const lines: AutomationRunDrawerLine[] = [];
  for (const entry of actions as unknown[]) {
    if (
      !entry ||
      typeof entry !== "object" ||
      !("tool_id" in entry) ||
      typeof entry.tool_id !== "string" ||
      !entry.tool_id.trim()
    )
      continue;
    const outcome = "outcome" in entry ? entry.outcome : undefined;
    const held =
      outcome === "awaiting_approval" || ("decision" in entry && entry.decision === "held");
    const reason =
      ("deny_reason" in entry && entry.deny_reason) || ("error_code" in entry && entry.error_code);
    const describe = held ? m.automation_run_action_wait : actionOutcome(outcome);
    const text = describe({ tool: entry.tool_id }, { locale });
    lines.push({
      id: `action-${lines.length}`,
      text: typeof reason === "string" && reason ? text + " (" + reason + ")" : text,
      tone: outcome === "error" ? "destructive" : "default",
    });
  }
  return lines;
}

function actionOutcome(outcome: unknown) {
  switch (outcome) {
    case "denied":
      return m.automation_run_action_denied;
    case "ok":
      return m.automation_run_action_done;
    case "cancelled":
      return m.automation_run_action_cancelled;
    case "error":
      return m.automation_run_action_failed;
    default:
      return m.automation_run_action_unknown;
  }
}

function drawerLines(
  run: AutomationRun,
  entity: AutomationEntity,
  skip: AutomationSkipReason | null,
  locale = getLocale()
): AutomationRunDrawerLine[] {
  const name = targetName(entity, locale);
  const noun = isAutomationTrigger(entity)
    ? entity.event === "webhook"
      ? m.automation_request({}, { locale })
      : m.automation_event({}, { locale })
    : m.automation_run({}, { locale });
  const byHand = isManualRun(run) ? m.automation_started_by_hand_with_run_now({}, { locale }) : "";
  switch (run.status) {
    case "completed":
      return summary(
        run.loop_run_id
          ? m.automation_byhand_name_finished_open_the_loop_run_for({ byHand, name }, { locale })
          : run.task_id || isRetiredAutomationTarget(entity)
            ? m.automation_byhand_finished_a_historical_task_run_past_run({ byHand }, { locale })
            : m.automation_byhand_name_finished_open_the_session_to_read(
                { byHand, name },
                { locale }
              )
      );
    case "delegated":
      return summary(
        run.task_id || isRetiredAutomationTarget(entity)
          ? m.automation_byhand_created_a_historical_task_record_past_run({ byHand }, { locale })
          : m.automation_byhand_handed_to_name_the_loop_owns_the({ byHand, name }, { locale })
      );
    case "running":
      return summary(
        m.automation_byhand_name_is_still_working_on_this_noun({ byHand, name, noun }, { locale })
      );
    case "failed":
      return failedLines(run, entity.retry.strategy === "none", locale);
    case "scheduled":
      return summary(
        m.automation_the_noun_was_accepted_the_open_link_appears({ noun }, { locale })
      );
    case "canceled":
      return summary(
        skip
          ? `${skipTextForLocale(locale)[skip]}.`
          : m.automation_this_run_was_canceled({}, { locale })
      );
  }
}

function quietChecks(run: AutomationRun): AutomationQuietChecks | null {
  const count = run.quiet_count ?? 0;
  return count > 0 ? { count, since: run.quiet_since ?? run.started_at ?? null } : null;
}

export function buildAutomationRunView(
  run: AutomationRun,
  entity: AutomationEntity,
  projectOf?: (run: AutomationRun) => WorkspaceBadgeIdentity,
  locale = getLocale()
): AutomationRunView {
  const project = projectOf?.(run);
  const target = projectAutomationTarget(entity);
  const skip = automationRunSkipReason(run);
  const meta = rowMeta(run, skip, locale);
  const quiet = quietChecks(run);
  const hasBothTimestamps = Boolean(run.started_at) && Boolean(run.ended_at);
  return {
    id: run.id,
    statusLabel: automationLastRunLabel(
      {
        status: run.status,
        ...(skip ? { skipReason: skip } : {}),
      },
      locale
    ),
    glyph: quiet ? "idle" : automationRunStateGlyph(run.status),
    icon: meta.icon,
    meta: { text: meta.text, monoId: meta.monoId },
    duration: hasBothTimestamps ? formatRunDuration(run, locale) : "—",
    at: run.started_at ?? run.scheduled_at ?? null,
    drawerLines: [
      ...drawerLines(run, entity, skip, locale),
      ...linkedActionLines(run, locale),
      ...actionLines(run.metadata?.actions, locale),
    ],
    link: automationRunLink(run, target.kind === "loop" ? target.workspaceId : undefined, locale),
    offerRetries: run.status === "failed" && entity.retry.strategy === "none",
    ...(quiet ? { quiet } : {}),
    ...(project ? { project } : {}),
  };
}
