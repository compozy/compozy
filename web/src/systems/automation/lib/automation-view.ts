import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * One view model for every automation. Projects a persisted job or trigger
 * into the shape rows, cards, the palette and the detail page render, so no
 * surface branches on the daemon entity beyond routes and API calls.
 */

import type { ProfileOwner } from "@/systems/profiles";
import type { WorkspaceBadgeIdentity } from "@/systems/workspace";

import {
  automationDoesOf,
  automationStartOf,
  describeAutomation,
  isRetiredAutomationTarget,
  type AutomationDoes,
  type AutomationSentence,
  type AutomationStart,
  type SentenceContext,
} from "./automation-sentence";
import { isAutomationTrigger, type AutomationEntity } from "./automation-entity";
import {
  automationLastRunAt,
  automationLastRunMeta,
  parseAutomationSkipReason,
  type AutomationSkipReason,
  automationScopeLabel,
  formatRelativeTime,
} from "./automation-formatters";
import type { AutomationJob, AutomationRunStatus, AutomationTrigger } from "../types";

export type {
  AutomationDoes,
  AutomationFormDoes,
  AutomationListTarget,
  AutomationSentence,
  AutomationStart,
} from "./automation-sentence";

export type AutomationSkipReasonCode = AutomationSkipReason;

export interface AutomationLastRun {
  id: string;
  status: AutomationRunStatus;
  startedAt?: string;
  endedAt?: string;
  skipReason?: AutomationSkipReasonCode;
}

export type AutomationEntityKind = "job" | "trigger";

export type AutomationDetailPath =
  | `/automations/jobs/${string}`
  | `/automations/triggers/${string}`;

export interface AutomationView {
  /** Daemon entity; routes and API calls branch on it. */
  kind: AutomationEntityKind;
  id: string;
  name: string;
  start: AutomationStart;
  does: AutomationDoes;
  sentence: AutomationSentence;
  enabled: boolean;
  source: "dynamic" | "config" | "package";
  scope: "workspace" | "global";
  workspaceId?: string;
  /** Project name for `workspaceId`, when the workspace list knows it. */
  workspaceName?: string;
  /** The owning profile; set only in aggregate (all-profiles) mode. */
  owner?: ProfileOwner;
  /** The project badge; set only under All projects, where rows of every project mix. */
  project?: WorkspaceBadgeIdentity;
  /** Remote computer that owns and runs this job; omitted for local jobs (`_uiux.md` U5). */
  computer?: { id: string; name: string; offline: boolean };
  /** The profile name mutations route to. */
  profileName: string;
  /** Jobs: `scheduler.next_run_at ?? next_run`. */
  nextRunAt?: string;
  lastRun?: AutomationLastRun;
  /** Failed runs in a row that paused this job; absent once it is on again. */
  pausedAfterFailures?: number;
  /** Durable per-job verification status for scheduled `agent_instance` jobs. */
  lastReadStatus?: AutomationJob["last_read_status"];
  /** Webhooks only: the public link is published and reachable. */
  publicLinkLive?: boolean;
  /** The published public link, only while it is live: what Copy link hands out. */
  publicUrl?: string;
  canRunNow: boolean;
  canEdit: boolean;
  detailPath: AutomationDetailPath;
  /** Present when the automation targets the retired task surface and can no longer run. */
  retiredNote?: string;
}

export interface AutomationViewContext extends SentenceContext {
  /** Resolves the owner tag; supplied only in aggregate mode. */
  ownerOf?: (entity: AutomationJob | AutomationTrigger) => ProfileOwner | undefined;
  /** Resolves the project badge; supplied only under All projects. */
  projectOf?: (entity: AutomationJob | AutomationTrigger) => WorkspaceBadgeIdentity;
  /** Resolves remote-computer provenance for a merged job row. */
  computerOf?: (
    entity: AutomationJob | AutomationTrigger
  ) => { id: string; name: string; offline: boolean } | undefined;
}

function nonEmpty(value: string | null | undefined): string | undefined {
  return value ? value : undefined;
}

export function automationLastRun(entity: AutomationEntity): AutomationLastRun | undefined {
  const run = entity.last_run;
  if (!run) return undefined;
  const skipReason = parseAutomationSkipReason(run.skip_reason, run.precheck_result);
  return {
    id: run.id,
    status: run.status,
    ...(run.started_at ? { startedAt: run.started_at } : {}),
    ...(run.ended_at ? { endedAt: run.ended_at } : {}),
    ...(skipReason ? { skipReason } : {}),
  };
}

export function automationRunBadge(job: AutomationJob, locale = getLocale()) {
  const run = automationLastRunMeta(automationLastRun(job), locale);
  return {
    tone: run?.tone ?? "neutral",
    label: run?.text ?? m.automation_no_runs_yet({}, { locale }),
  } as const;
}

function pausedAfterFailures(entity: AutomationEntity): number | undefined {
  const run = entity.last_run;
  return !entity.enabled && run?.paused_job ? run.failure_streak : undefined;
}

function detailPathOf(kind: AutomationEntityKind, id: string): AutomationDetailPath {
  const segment = encodeURIComponent(id);
  return kind === "job" ? `/automations/jobs/${segment}` : `/automations/triggers/${segment}`;
}

const retiredTargetNotesForLocale = (locale = getLocale()) =>
  ({
    dynamic: m.automation_retired_task_target_no_longer_runs_switch_to_2({}, { locale }),
    config: m.automation_retired_task_target_no_longer_runs_switch_to({}, { locale }),
    package: m.automation_retired_task_target_no_longer_runs_provided_by({}, { locale }),
  }) as const satisfies Record<AutomationView["source"], string>;

export function automationRetiredNote(entity: AutomationEntity, locale = getLocale()): string {
  return retiredTargetNotesForLocale(locale)[entity.source];
}

export function toAutomationView(
  entity: AutomationEntity,
  ctx: AutomationViewContext = {},
  locale = getLocale()
): AutomationView {
  const kind: AutomationEntityKind = isAutomationTrigger(entity) ? "trigger" : "job";
  const retired = isRetiredAutomationTarget(entity);
  const owner = ctx.ownerOf?.(entity);
  const project = ctx.projectOf?.(entity);
  const computer = ctx.computerOf?.(entity);
  const workspaceName = entity.workspace_id
    ? (ctx.workspaceName?.(entity.workspace_id) ?? undefined)
    : undefined;
  const lastRun = automationLastRun(entity);
  const failedRuns = pausedAfterFailures(entity);
  const nextRunAt =
    retired || isAutomationTrigger(entity)
      ? undefined
      : nonEmpty(entity.scheduler?.next_run_at ?? entity.next_run);
  const ingress =
    isAutomationTrigger(entity) && entity.event === "webhook" ? entity.ingress : undefined;
  const publicUrl = ingress?.reachability === "live" ? nonEmpty(ingress.url?.trim()) : undefined;
  return {
    kind,
    id: entity.id,
    name: entity.name,
    start: automationStartOf(entity),
    does: automationDoesOf(entity),
    sentence: describeAutomation(entity, ctx, locale),
    enabled: retired ? false : entity.enabled,
    source: entity.source,
    scope: entity.scope,
    ...(entity.workspace_id ? { workspaceId: entity.workspace_id } : {}),
    ...(workspaceName ? { workspaceName } : {}),
    ...(owner ? { owner } : {}),
    ...(project ? { project } : {}),
    ...(computer ? { computer } : {}),
    profileName: entity.profile_name,
    ...(nextRunAt ? { nextRunAt } : {}),
    ...(lastRun ? { lastRun } : {}),
    ...(failedRuns ? { pausedAfterFailures: failedRuns } : {}),
    ...(!isAutomationTrigger(entity) && entity.delivery_mode !== "act" && entity.last_read_status
      ? { lastReadStatus: entity.last_read_status }
      : {}),
    ...(isAutomationTrigger(entity) && entity.event === "webhook"
      ? { publicLinkLive: ingress?.reachability === "live" }
      : {}),
    ...(publicUrl ? { publicUrl } : {}),
    canRunNow: !retired && kind === "job",
    canEdit: !retired && entity.source === "dynamic",
    detailPath: detailPathOf(kind, entity.id),
    ...(retired ? { retiredNote: automationRetiredNote(entity, locale) } : {}),
  };
}

/** Listing order: name (case-insensitive), schedules before events on ties. */
export function compareAutomationViews(left: AutomationView, right: AutomationView): number {
  const byName = left.name.localeCompare(right.name, getLocale(), { sensitivity: "base" });
  if (byName !== 0) return byName;
  if (left.kind === right.kind) return 0;
  return left.kind === "job" ? -1 : 1;
}

export interface AutomationTimeStat {
  /** `In 14h` (schedules) or `2h ago` (events); null renders a faint `—`. */
  value: string | null;
  label: string;
  /** Events: the last-run instant, the same one the last-run truth line is dated by. */
  at?: string;
}

/** `In 14h` / `next run` for schedules, `2h ago` / `last ran` for events. */
export function automationTimeStat(
  view: AutomationView,
  now: number,
  locale = getLocale()
): AutomationTimeStat {
  if (view.kind === "job") {
    return {
      value:
        view.enabled && view.nextRunAt ? formatRelativeTime(view.nextRunAt, now, locale) : null,
      label: m.automation_next_run({}, { locale }),
    };
  }
  const at = automationLastRunAt(view.lastRun);
  return at
    ? {
        value: formatRelativeTime(at, now, locale),
        label: m.automation_last_ran_2({}, { locale }),
        at,
      }
    : { value: null, label: m.automation_last_ran_2({}, { locale }) };
}

/** Card foot: `Next run in 14h` / `Last ran` (the caller renders the instant) / `—`. */
export function automationCardFootLead(
  stat: AutomationTimeStat,
  locale = getLocale()
): string | null {
  if (stat.value === null) return null;
  if (stat.at !== undefined) return m.automation_last_ran({}, { locale });
  return m.automation_next_run_value_value2(
    { value: stat.value.charAt(0).toLowerCase(), value2: stat.value.slice(1) },
    { locale }
  );
}

/** Location label: `Project checkout-api` or `User` (no project). */
export function automationLocationLabel(
  view: Pick<AutomationView, "scope" | "workspaceId" | "workspaceName">,
  locale = getLocale()
): string {
  const { lead, name } = automationLocationSegments(view, locale);
  return name ? `${lead} ${name}` : lead;
}

/** Segment form of the location label, so surfaces can emphasize the project name. */
export function automationLocationSegments(
  view: Pick<AutomationView, "scope" | "workspaceId" | "workspaceName">,
  locale = getLocale()
): { lead: string; name?: string } {
  const name = view.scope === "workspace" ? (view.workspaceName ?? view.workspaceId) : undefined;
  return name
    ? { lead: m.automation_project({}, { locale }), name }
    : { lead: automationScopeLabel(view.scope, locale) };
}
