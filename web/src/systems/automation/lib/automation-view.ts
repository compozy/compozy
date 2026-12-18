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

export type AutomationSkipReasonCode = "self_overlap" | "misfire_grace_exceeded" | "no inputs";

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

function toLastRun(entity: AutomationEntity): AutomationLastRun | undefined {
  const run = entity.last_run;
  if (!run) return undefined;
  const reason = run.skip_reason;
  const skipReason =
    reason === "self_overlap" || reason === "misfire_grace_exceeded" || reason === "no inputs"
      ? reason
      : undefined;
  return {
    id: run.id,
    status: run.status,
    ...(run.started_at ? { startedAt: run.started_at } : {}),
    ...(run.ended_at ? { endedAt: run.ended_at } : {}),
    ...(skipReason ? { skipReason } : {}),
  };
}

function detailPathOf(kind: AutomationEntityKind, id: string): AutomationDetailPath {
  const segment = encodeURIComponent(id);
  return kind === "job" ? `/automations/jobs/${segment}` : `/automations/triggers/${segment}`;
}

const RETIRED_TARGET_NOTES = {
  dynamic: "Retired task target — no longer runs. Switch to an agent or Loop target.",
  config: "Retired task target — no longer runs. Switch to an agent or Loop target in config.toml.",
  package: "Retired task target — no longer runs. Provided by an installed package.",
} as const satisfies Record<AutomationView["source"], string>;

export function automationRetiredNote(entity: AutomationEntity): string {
  return RETIRED_TARGET_NOTES[entity.source];
}

export function toAutomationView(
  entity: AutomationEntity,
  ctx: AutomationViewContext = {}
): AutomationView {
  const kind: AutomationEntityKind = isAutomationTrigger(entity) ? "trigger" : "job";
  const retired = isRetiredAutomationTarget(entity);
  const owner = ctx.ownerOf?.(entity);
  const project = ctx.projectOf?.(entity);
  const computer = ctx.computerOf?.(entity);
  const workspaceName = entity.workspace_id
    ? (ctx.workspaceName?.(entity.workspace_id) ?? undefined)
    : undefined;
  const lastRun = toLastRun(entity);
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
    sentence: describeAutomation(entity, ctx),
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
    ...(!isAutomationTrigger(entity) && entity.last_read_status
      ? { lastReadStatus: entity.last_read_status }
      : {}),
    ...(isAutomationTrigger(entity) && entity.event === "webhook"
      ? { publicLinkLive: ingress?.reachability === "live" }
      : {}),
    ...(publicUrl ? { publicUrl } : {}),
    canRunNow: !retired && kind === "job",
    canEdit: !retired && entity.source === "dynamic",
    detailPath: detailPathOf(kind, entity.id),
    ...(retired ? { retiredNote: automationRetiredNote(entity) } : {}),
  };
}

/** Listing order: name (case-insensitive), schedules before events on ties. */
export function compareAutomationViews(left: AutomationView, right: AutomationView): number {
  const byName = left.name.localeCompare(right.name, "en", { sensitivity: "base" });
  if (byName !== 0) return byName;
  if (left.kind === right.kind) return 0;
  return left.kind === "job" ? -1 : 1;
}

export interface AutomationTimeStat {
  /** `In 14h` (schedules) or `2h ago` (events); null renders a faint `—`. */
  value: string | null;
  label: "next run" | "last ran";
  /** Events: the last-run instant, the same one the last-run truth line is dated by. */
  at?: string;
}

/** `In 14h` / `next run` for schedules, `2h ago` / `last ran` for events. */
export function automationTimeStat(view: AutomationView): AutomationTimeStat {
  if (view.kind === "job") {
    return {
      value: view.enabled && view.nextRunAt ? formatRelativeTime(view.nextRunAt) : null,
      label: "next run",
    };
  }
  const at = automationLastRunAt(view.lastRun);
  return at
    ? { value: formatRelativeTime(at), label: "last ran", at }
    : { value: null, label: "last ran" };
}

/** Card foot: `Next run in 14h` / `Last ran` (the caller renders the instant) / `—`. */
export function automationCardFootLead(stat: AutomationTimeStat): string | null {
  if (stat.value === null) return null;
  if (stat.label === "last ran") return "Last ran";
  return `Next run ${stat.value.charAt(0).toLowerCase()}${stat.value.slice(1)}`;
}

/** Location label: `Project checkout-api` or `User` (no project). */
export function automationLocationLabel(
  view: Pick<AutomationView, "scope" | "workspaceId" | "workspaceName">
): string {
  const { lead, name } = automationLocationSegments(view);
  return name ? `${lead} ${name}` : lead;
}

/** Segment form of the location label, so surfaces can emphasize the project name. */
export function automationLocationSegments(
  view: Pick<AutomationView, "scope" | "workspaceId" | "workspaceName">
): { lead: string; name?: string } {
  const name = view.scope === "workspace" ? (view.workspaceName ?? view.workspaceId) : undefined;
  return name ? { lead: "Project", name } : { lead: automationScopeLabel(view.scope) };
}
