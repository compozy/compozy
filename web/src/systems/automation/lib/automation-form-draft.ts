import { getLocale, type Locale } from "@compozy/i18n";
/**
 * One editor draft for every automation. The Starts choice decides the daemon
 * entity out of sight: a schedule saves a job, an event or a link saves a
 * trigger. The draft carries the shared fields once plus each entity's own
 * fields, and projects onto the exact job or trigger request at save time.
 */

import { LOCAL_COMPUTER_ID, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type {
  AutomationJob,
  AutomationPrecheck,
  AutomationTrigger,
  CreateAutomationJobRequest,
  CreateAutomationTriggerRequest,
  UpdateAutomationJobRequest,
  UpdateAutomationTriggerRequest,
} from "../types";
import {
  automationJobToDraft,
  scheduleDeliveryMode,
  automationTargetMode,
  automationTriggerToDraft,
  automationTriggerUpdateFromDraft,
  createAutomationJobDraft,
  emptyLoopTarget,
  AGENT_INSTANCE_TARGET_KIND,
  LOOP_TARGET_KIND,
} from "./automation-drafts";
import {
  buildAutomationJobRequest,
  buildAutomationJobUpdateRequest,
  buildAutomationTriggerRequest,
  projectAutomationJobRequest,
  projectAutomationTriggerRequest,
  type AutomationEditorMode,
  type AutomationRequestProjection,
} from "./automation-requests";
import { linkedActionRequest, unconfirmedActionOf } from "./automation-linked-action";
import { filterRuleRows, filterRulesRequest, type FilterRuleRow } from "./automation-filter-rules";
import type { AutomationDraft, AutomationFormDoes, AutomationStart } from "./automation-sentence";
import {
  READY_TRIGGER_SOURCES,
  SOURCE_CHANGED,
  readyTriggerOf,
  templateConfig,
  triggerEventDef,
  type ReadyTriggerId,
} from "./automation-trigger-templates";
import {
  automationCondition,
  automationConditionsFilter,
  automationFormRules,
  retainValidConditions,
  retainValidRules,
  type AutomationCondition,
} from "./automation-form-conditions";
import type { AutomationCheckChoice } from "./automation-precheck";
import type { EventDef } from "./trigger-catalog";
import { localInputToDate, toRfc3339 } from "./cron-engine";

export { automationCondition, automationConditionsFilter, type AutomationCondition };

/** The editor section a deep link can open at. */
export type AutomationEditorSection = "options";

/** The event a new event automation listens for until the operator picks one. */
export const DEFAULT_EVENT = "session.stopped";
const WEBHOOK_EVENT = "webhook";

type TriggerOnlyFields = Pick<
  CreateAutomationTriggerRequest,
  | "endpoint_slug"
  | "webhook_id"
  | "webhook_secret_value"
  | "target_instance_scope"
  | "template_id"
  | "template_config"
>;

/**
 * Shared fields once (name, target, location, reliability), the job's
 * `schedule`, and the trigger's event, conditions and link identity.
 * `event` is the event start's runtime id and is never `webhook`; a link start
 * is its own Starts choice. `scope`/`workspace_id` keep the home location even
 * while a link start forces User, so switching back restores it.
 */
export type AutomationFormDraft = CreateAutomationJobRequest &
  TriggerOnlyFields & {
    start: AutomationStart;
    event: string;
    conditions: AutomationCondition[];
    /** Typed rules. Absent until a ready trigger or a saved trigger has them. */
    rules?: FilterRuleRow[];
    /** The saved action, when an agent, a package or a file linked it. A person gave no consent. */
    unconfirmedAction?: string;
    /** Target computer that owns and runs a scheduled job (`_uiux.md` U4, UT-094). */
    computerId?: ComputerId;
    /** The check of each kind that the person left. The save does not send it. */
    keptChecks?: Partial<Record<AutomationCheckChoice, AutomationPrecheck>>;
    /** The kinds that lost a secret or a confirmation with a change of the computer. */
    clearedChecks?: readonly AutomationCheckChoice[];
  };

export interface CreateAutomationFormDraftOptions {
  start?: AutomationStart;
  /** Preselects Does = Start a Loop with this Loop (Loop page "Automate"). */
  loop?: string;
  /** Preselects the computer a scheduled job will live on (defaults to local). */
  computerId?: ComputerId;
}

/** A new automation in the active project, schedule-first unless a start is preselected. */
export function createAutomationFormDraft(
  activeWorkspaceId?: string | null,
  {
    start = "schedule",
    loop,
    computerId = LOCAL_COMPUTER_ID,
  }: CreateAutomationFormDraftOptions = {},
  locale = getLocale()
): AutomationFormDraft {
  const job = createAutomationJobDraft(activeWorkspaceId);
  const draft: AutomationFormDraft = {
    ...job,
    start: "schedule",
    event: DEFAULT_EVENT,
    conditions: [],
    computerId: normalizeComputerId(computerId),
  };
  const seeded = loop
    ? {
        ...draft,
        scope: "workspace" as const,
        workspace_id: activeWorkspaceId ?? undefined,
        target_kind: LOOP_TARGET_KIND,
        loop_target: emptyLoopTarget(activeWorkspaceId, loop),
      }
    : draft;
  return setAutomationFormStart(seeded, start, locale);
}

/** Edit draft for a persisted job. */
export function automationJobToFormDraft(
  job: AutomationJob,
  computerId: ComputerId = LOCAL_COMPUTER_ID
): AutomationFormDraft {
  return {
    ...automationJobToDraft(job),
    unconfirmedAction: unconfirmedActionOf(job),
    start: "schedule",
    event: DEFAULT_EVENT,
    conditions: [],
    computerId: normalizeComputerId(computerId),
  };
}

/** Edit draft for a persisted trigger; a webhook trigger is a link start. */
export function automationTriggerToFormDraft(trigger: AutomationTrigger): AutomationFormDraft {
  const {
    event = "",
    filter,
    filter_rules,
    endpoint_slug,
    webhook_id,
    ...shared
  } = automationTriggerToDraft(trigger);
  const isWebhook = event.trim() === WEBHOOK_EVENT;
  return {
    ...shared,
    prompt: shared.prompt ?? "",
    schedule: createAutomationJobDraft().schedule,
    start: isWebhook ? "webhook" : "event",
    event: isWebhook ? DEFAULT_EVENT : event,
    conditions: Object.entries(filter ?? {}).map(([key, value]) => automationCondition(key, value)),
    ...(filter_rules || shared.template_id ? { rules: filterRuleRows(filter_rules) } : {}),
    endpoint_slug,
    webhook_id,
  };
}

/** The daemon entity a draft saves as. */
export function automationFormEntity(draft: Pick<AutomationFormDraft, "start">): "job" | "trigger" {
  return draft.start === "schedule" ? "job" : "trigger";
}

/** What the automation does: always-on, Loop, or ask an agent. */
export function automationFormDoes(
  draft: Pick<AutomationFormDraft, "target_kind">
): AutomationFormDoes {
  if (draft.target_kind === AGENT_INSTANCE_TARGET_KIND) return "always-on";
  return automationTargetMode(draft) === "loop" ? "loop" : "agent";
}

/** The trigger event a draft would save: `webhook` for a link start. */
export function automationFormEvent(draft: Pick<AutomationFormDraft, "start" | "event">): string {
  return draft.start === "webhook" ? WEBHOOK_EVENT : draft.event;
}

/**
 * Switches Starts. Conditions that no longer fit the new event are dropped, as
 * the trigger form always did. Check and report settings survive a switch.
 * Only a schedule can request Act mode.
 */
export function setAutomationFormStart(
  draft: AutomationFormDraft,
  start: AutomationStart,
  locale = getLocale()
): AutomationFormDraft {
  const next: AutomationFormDraft = { ...draft, start };
  if (draft.target_kind === AGENT_INSTANCE_TARGET_KIND) {
    if (start === "schedule") next.delivery_mode = scheduleDeliveryMode(draft.delivery_mode);
    else if (draft.delivery_mode === "act") delete next.delivery_mode;
  }
  return start === "schedule" ? next : retainFormConditions(next, locale);
}

/** Drops each condition that does not fit the event. The rules of a ready trigger stay with it. */
function retainFormConditions(draft: AutomationFormDraft, locale: Locale): AutomationFormDraft {
  const def = automationFormEventDef(draft, locale);
  return {
    ...draft,
    conditions: retainValidConditions(draft.conditions, def),
    ...(draft.rules && !draft.template_id ? { rules: retainValidRules(draft.rules, def) } : {}),
  };
}

/** The event behind a draft: the link, a ready trigger, or an event of the catalog. */
export function automationFormEventDef(
  draft: Pick<AutomationFormDraft, "start" | "event" | "template_id">,
  locale = getLocale()
): EventDef | undefined {
  return triggerEventDef({ ...draft, event: automationFormEvent(draft) }, locale);
}

/** Switches the event. Conditions that do not fit it and the source of a ready trigger go. */
export function setAutomationFormEvent(
  draft: AutomationFormDraft,
  event: string,
  locale = getLocale()
): AutomationFormDraft {
  const { template_id: _template, template_config: _config, rules: _rules, ...rest } = draft;
  const next: AutomationFormDraft = { ...(draft.template_id ? rest : draft), event };
  return { ...retainFormConditions({ ...next, start: "event" }, locale), start: draft.start };
}

/** Switches to a ready trigger. Another source has other fields, so its rules start empty. */
export function setAutomationFormTemplate(
  draft: AutomationFormDraft,
  id: ReadyTriggerId,
  locale = getLocale()
): AutomationFormDraft {
  if (readyTriggerOf(draft) === id) return draft;
  const { param, defaultEvery } = READY_TRIGGER_SOURCES[id];
  const next: AutomationFormDraft = {
    ...draft,
    event: SOURCE_CHANGED,
    template_id: id,
    template_config: { [param]: "", every: defaultEvery },
    rules: [],
  };
  return retainFormConditions(next, locale);
}

/** Changes the source of a ready trigger and keeps each value that the editor does not show. */
export function patchAutomationFormTemplate(
  draft: AutomationFormDraft,
  patch: Readonly<Record<string, unknown>>
): AutomationFormDraft {
  return { ...draft, template_config: { ...templateConfig(draft), ...patch } };
}

/** Switches Does between asking an agent, telling an always-on agent, and starting a Loop. */
export function setAutomationFormDoes(
  draft: AutomationFormDraft,
  does: AutomationFormDoes,
  loopWorkspaceId: string
): AutomationFormDraft {
  if (does === "loop") {
    return {
      ...draft,
      target_kind: LOOP_TARGET_KIND,
      loop_target: draft.loop_target ?? emptyLoopTarget(loopWorkspaceId),
    };
  }
  if (does === "always-on") {
    return {
      ...draft,
      target_kind: AGENT_INSTANCE_TARGET_KIND,
      target_instance_scope: draft.target_instance_scope ?? "",
      delivery_mode:
        draft.start === "schedule"
          ? scheduleDeliveryMode(draft.delivery_mode)
          : draft.delivery_mode,
      respect_quiet_window: draft.respect_quiet_window ?? true,
      required_reads: draft.required_reads ?? [],
      loop_target: undefined,
    };
  }
  return {
    ...draft,
    target_kind: "agent",
    target_instance_scope: undefined,
    loop_target: undefined,
  };
}

/** The job create draft, only meaningful for schedule starts. */
export function automationFormJobDraft(draft: AutomationFormDraft): CreateAutomationJobRequest {
  const isAgentInstance = draft.target_kind === AGENT_INSTANCE_TARGET_KIND;
  return {
    name: draft.name,
    agent_name: draft.agent_name,
    prompt: draft.prompt,
    schedule: draft.schedule,
    scope: draft.scope,
    target_kind: draft.target_kind,
    loop_target: draft.loop_target,
    workspace_id: draft.workspace_id,
    enabled: draft.enabled,
    retry: draft.retry,
    fire_limit: draft.fire_limit,
    failure_limit: draft.failure_limit,
    ...(draft.precheck !== undefined ? { precheck: draft.precheck } : {}),
    ...(draft.expires_at !== undefined ? { expires_at: draft.expires_at } : {}),
    ...(isAgentInstance
      ? {
          target_instance_scope: draft.target_instance_scope ?? "",
          delivery_mode: scheduleDeliveryMode(draft.delivery_mode),
          respect_quiet_window: draft.respect_quiet_window ?? true,
          required_reads: draft.required_reads,
          ...linkedActionRequest(draft),
        }
      : {}),
  };
}

/**
 * Whether a link start keeps the automation's project. Links live in User, except when they tell a
 * always-on agent: the daemon resolves that instance in the trigger's own scope, and accepts
 * project links at `/api/webhooks/workspaces/{workspace_id}/…`.
 */
export function automationLinkKeepsScope(
  draft: Pick<AutomationFormDraft, "start" | "target_kind">
): boolean {
  return draft.start === "webhook" && draft.target_kind === AGENT_INSTANCE_TARGET_KIND;
}

/** Where the automation saves: a plain link start is always in User. */
export function automationFormScope(
  draft: Pick<AutomationFormDraft, "start" | "target_kind" | "scope">
): AutomationFormDraft["scope"] {
  return draft.start === "webhook" && !automationLinkKeepsScope(draft) ? "global" : draft.scope;
}

/** The source and the rules of a trigger. A link never takes those of a ready trigger. */
function automationFormSource(
  draft: AutomationFormDraft
): Pick<CreateAutomationTriggerRequest, "template_id" | "template_config" | "filter_rules"> {
  if (draft.template_id && draft.start !== "event") return {};
  return {
    ...(draft.template_id
      ? { template_id: draft.template_id, template_config: draft.template_config }
      : {}),
    ...(draft.rules ? { filter_rules: filterRulesRequest(draft.rules) } : {}),
  };
}

/** The trigger create draft; a link start carries its identity and lives in User unless it keeps its project. */
export function automationFormTriggerDraft(
  draft: AutomationFormDraft
): CreateAutomationTriggerRequest {
  const isWebhook = draft.start === "webhook";
  const scope = automationFormScope(draft);
  return {
    name: draft.name,
    agent_name: draft.agent_name,
    prompt: draft.prompt,
    event: automationFormEvent(draft),
    filter: automationConditionsFilter(draft.conditions),
    ...automationFormSource(draft),
    scope,
    target_kind: draft.target_kind,
    loop_target: draft.loop_target,
    workspace_id: scope === "global" ? undefined : draft.workspace_id,
    enabled: draft.enabled,
    retry: draft.retry,
    fire_limit: draft.fire_limit,
    ...(draft.target_kind === AGENT_INSTANCE_TARGET_KIND
      ? { target_instance_scope: draft.target_instance_scope ?? "" }
      : {}),
    ...(isWebhook
      ? {
          endpoint_slug: draft.endpoint_slug,
          webhook_id: draft.webhook_id,
          webhook_secret_value: draft.webhook_secret_value,
        }
      : {}),
  };
}

export type AutomationFormRequest =
  | { entity: "job"; create: CreateAutomationJobRequest; update: UpdateAutomationJobRequest }
  | {
      entity: "trigger";
      create: CreateAutomationTriggerRequest;
      update: UpdateAutomationTriggerRequest;
    };

/** The exact request the save sends, normalized by the shared request builders. */
export function buildAutomationFormRequest(draft: AutomationFormDraft): AutomationFormRequest {
  if (automationFormEntity(draft) === "job") {
    const jobDraft = automationFormJobDraft(draft);
    const create = buildAutomationJobRequest(jobDraft);
    const update = buildAutomationJobUpdateRequest(jobDraft);
    return { entity: "job", create, update };
  }
  const create = buildAutomationTriggerRequest(automationFormTriggerDraft(draft));
  return { entity: "trigger", create, update: automationTriggerUpdateFromDraft(create) };
}

/** The displayed request (route + redacted-at-render payload) for the preview. */
export function projectAutomationFormRequest(
  draft: AutomationFormDraft,
  mode: AutomationEditorMode,
  suggestionID?: string
): AutomationRequestProjection<unknown> {
  if (suggestionID && draft.workspace_id) {
    return {
      method: "POST",
      path: `/api/workspaces/${encodeURIComponent(draft.workspace_id)}/automation/suggestions/${encodeURIComponent(suggestionID)}/accept`,
      payload: { job: buildAutomationJobRequest(automationFormJobDraft(draft)) },
    };
  }
  return automationFormEntity(draft) === "job"
    ? projectAutomationJobRequest(automationFormJobDraft(draft), mode)
    : projectAutomationTriggerRequest(automationFormTriggerDraft(draft), mode);
}

/**
 * The builder's `at` value is a UTC wall-clock `datetime-local` string; the
 * sentence reads an instant, so it gets the RFC 3339 form.
 */
function sentenceSchedule(
  schedule: AutomationFormDraft["schedule"],
  daysCleared: boolean
): NonNullable<AutomationDraft["schedule"]> {
  const time =
    schedule.mode === "at" && schedule.time
      ? toRfc3339(localInputToDate(schedule.time)) || schedule.time
      : schedule.time;
  return { ...schedule, time, ...(daysCleared ? { days: [] } : {}) };
}

/** The draft shape `describeAutomation` reads; `days: []` marks a cleared day picker. */
export function automationFormSentenceDraft(
  draft: AutomationFormDraft,
  { daysCleared = false }: { daysCleared?: boolean } = {}
): AutomationDraft {
  const does = automationFormDoes(draft);
  return {
    start: draft.start,
    schedule:
      draft.start === "schedule" ? sentenceSchedule(draft.schedule, daysCleared) : undefined,
    event: draft.start === "event" ? draft.event : undefined,
    ...(draft.start === "event" && draft.template_id
      ? { template: { template_id: draft.template_id, template_config: draft.template_config } }
      : {}),
    filter: automationConditionsFilter(draft.conditions),
    ...(draft.template_id ? {} : { filter_rules: filterRulesRequest(automationFormRules(draft)) }),
    webhook: { slug: draft.endpoint_slug, webhookId: draft.webhook_id },
    target: {
      kind: does,
      deliveryMode:
        does === "always-on" && draft.start === "schedule"
          ? scheduleDeliveryMode(draft.delivery_mode)
          : undefined,
      agentName: draft.agent_name,
      prompt: draft.prompt,
      loopName: draft.loop_target?.loop_name,
      loopInputs: draft.loop_target?.inputs,
    },
    workspaceId: draft.scope === "workspace" ? draft.workspace_id : undefined,
  };
}
