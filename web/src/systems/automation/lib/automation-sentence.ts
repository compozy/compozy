import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * One sentence grammar for every automation surface (row, card, detail head,
 * editor sentence bar, palette subtitle, preview summary).
 *
 * Schedules: `<schedule phrase>, <does phrase>.`
 * Events:    `When <event phrase> in <project>[ with <conditions>], <does phrase>.`
 * Links:     `When another app calls the <slug> link[ with <conditions>], <does phrase>.`
 *
 * Pure derivation over a persisted job, a persisted trigger, or an editor draft.
 * Missing draft parts render as `missing` placeholder segments.
 */

import { formatOnceAt, zoneLabel } from "./automation-schedule-time";
import { humanCron } from "./cron-engine-presentation";
import {
  AGENT_INSTANCE_TARGET_KIND,
  LOOP_TARGET_KIND,
  RETIRED_TARGET_KIND,
} from "./automation-drafts";
import { isAutomationTrigger } from "./automation-entity";
import { humanizeFireWindow } from "./automation-formatters";
import {
  conditionSegments,
  eventSegments,
  missing,
  plain,
  projectClause,
  strong,
  webhookSegments,
  type AutomationSentence,
  type AutomationSentenceSegment,
  type SentenceContext,
  type SentenceEvent,
} from "./automation-sentence-segments";
import type {
  AutomationFilterRule,
  AutomationJob,
  AutomationSchedule,
  AutomationTrigger,
} from "../types";

export type AutomationStart = "schedule" | "event" | "webhook";
export type AutomationDoes = "agent" | "always-on" | "loop" | "retired";
/** Target kinds offered when creating or editing an automation. */
export type AutomationFormDoes = Exclude<AutomationDoes, "retired">;
/** The list's server-side `target` filter; always-on triggers have no filter value yet. */
export type AutomationListTarget = "agent" | "loop";

export type { AutomationSentence, AutomationSentenceSegment, SentenceContext };

/** Minimal editor-side shape `describeAutomation` reads; the editor produces it. */
export interface AutomationDraft {
  start: AutomationStart | null;
  schedule?: {
    mode: AutomationSchedule["mode"];
    expr?: string;
    interval?: string;
    time?: string;
    timezone?: string;
    /** Builder day selection (0 = Sunday); an empty selection reads "on some days". */
    days?: readonly number[];
  };
  /** Runtime event id for event starts (`session.stopped`, `hook.<name>.completed`, …). */
  event?: string;
  /** The source of a ready trigger, when the event is `source.changed`. */
  template?: Omit<SentenceEvent, "event">;
  /** Exact-match conditions (`data.stop_reason` → `error`). */
  filter?: Readonly<Record<string, string>>;
  /** Typed conditions. A ready trigger says only its source. */
  filter_rules?: readonly AutomationFilterRule[];
  webhook?: { slug?: string; webhookId?: string };
  target: {
    kind: AutomationDoes | null;
    agentName?: string;
    deliveryMode?: string;
    prompt?: string;
    loopName?: string;
    loopInputs?: Readonly<Record<string, unknown>>;
    taskTitle?: string;
    taskOwner?: string;
  };
  workspaceId?: string;
}

const PROMPT_CLAUSE_MAX = 60;

export function capitalize(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** Splits a schedule phrase so its clock or interval carries the emphasis. */
function emphasizeTime(phrase: string): AutomationSentenceSegment[] {
  const match =
    /(\d{2}:\d{2}(?: [A-Za-z_/+-]+)?|(?:midnight|meia-noite)(?: [A-Za-z_/+-]+)?|\d+ \w+s\b)/.exec(
      phrase
    );
  if (!match || match.index === undefined) return [plain(phrase)];
  const before = phrase.slice(0, match.index);
  const after = phrase.slice(match.index + match[0].length);
  return [...(before ? [plain(before)] : []), strong(match[0]), ...(after ? [plain(after)] : [])];
}

/**
 * Plain-language cadence: `Every weekday at 09:00 UTC`, `Every 30 minutes`,
 * `Once on Thu Oct 8 at 09:00 UTC`.
 */
export function describeSchedule(
  schedule?: AutomationDraft["schedule"] | AutomationSchedule | null,
  ctx: SentenceContext = {},
  locale = getLocale()
): string {
  return scheduleSegments(schedule, ctx, locale)
    .map(segment => segment.text)
    .join("");
}

function scheduleSegments(
  schedule: AutomationDraft["schedule"] | AutomationSchedule | null | undefined,
  ctx: SentenceContext,
  locale = getLocale()
): AutomationSentenceSegment[] {
  if (!schedule) return [plain(m.automation_manual({}, { locale }))];
  const effectiveCtx = schedule.timezone?.trim()
    ? { ...ctx, timeZone: schedule.timezone.trim() }
    : ctx;
  const days = "days" in schedule ? schedule.days : undefined;
  if (days !== undefined && days.length === 0) {
    return [
      plain(m.automation_every_week({}, { locale })),
      missing(m.automation_on_some_days({}, { locale })),
    ];
  }
  switch (schedule.mode) {
    case "cron": {
      const human = schedule.expr ? humanCron(schedule.expr, locale) : null;
      if (!human) return [plain(m.automation_on_a_custom_schedule({}, { locale }))];
      const hasClock = /\d{2}:\d{2}|midnight|meia-noite/.test(human);
      return emphasizeTime(`${capitalize(human)}${hasClock ? ` ${zoneLabel(effectiveCtx)}` : ""}`);
    }
    case "every":
      return schedule.interval
        ? emphasizeTime(
            m.automation_every_value_2(
              { value: humanizeFireWindow(schedule.interval, locale) },
              { locale }
            )
          )
        : [
            plain(m.automation_every({}, { locale })),
            missing(m.automation_some_interval({}, { locale })),
          ];
    case "at":
      return schedule.time
        ? [
            plain(m.automation_once_on({}, { locale })),
            strong(formatOnceAt(schedule.time, effectiveCtx, locale)),
          ]
        : [
            plain(m.automation_once({}, { locale })),
            missing(m.automation_at_some_time({}, { locale })),
          ];
    default:
      return [plain(m.automation_manual({}, { locale }))];
  }
}

/** Keeps a short single-line prompt as the "to …" clause; long or templated prompts drop it. */
function promptClause(prompt: string | undefined): string | null {
  const text = prompt?.trim() ?? "";
  if (text === "" || text.includes("\n") || text.includes("{{")) return null;
  if (text.length > PROMPT_CLAUSE_MAX) return null;
  const body = text.replace(/[.!]+$/, "");
  if (body === "") return null;
  const lowerFirst = /^[A-Z][a-z]/.test(body) ? body.charAt(0).toLowerCase() + body.slice(1) : body;
  return lowerFirst;
}

function loopBranch(inputs: Readonly<Record<string, unknown>> | undefined): string | null {
  const branch = inputs?.target_branch ?? inputs?.branch;
  return typeof branch === "string" && branch.trim() !== "" ? branch.trim() : null;
}

function doesSegments(
  target: AutomationDraft["target"],
  ctx: SentenceContext,
  locale = getLocale()
): AutomationSentenceSegment[] {
  switch (target.kind) {
    case "loop": {
      const name = target.loopName?.trim();
      if (!name)
        return [
          plain(m.automation_start_the_loop({}, { locale })),
          missing(m.automation_a_loop({}, { locale })),
        ];
      const branch = loopBranch(target.loopInputs);
      return [
        plain(m.automation_start_the_loop({}, { locale })),
        strong(name),
        ...(branch ? [plain(m.automation_on({}, { locale })), strong(branch)] : []),
      ];
    }
    case "retired": {
      const title = target.taskTitle?.trim();
      return [
        plain(m.automation_used_to_create_a_task({}, { locale })),
        ...(title ? [plain(" "), strong(title)] : []),
      ];
    }
    case "always-on": {
      const agent = target.agentName?.trim();
      if (!agent) return [missing(m.automation_tell_an_always_on_agent({}, { locale }))];
      if (target.deliveryMode) {
        const clause = target.deliveryMode === "act" ? promptClause(target.prompt) : "";
        return [
          plain(m.automation_ask({}, { locale })),
          strong(ctx.agentLabel?.(agent) ?? agent),
          plain(
            clause
              ? m.automation_to_clause({ clause }, { locale })
              : target.deliveryMode === "report_always"
                ? m.automation_jobs_to_report({}, { locale })
                : target.deliveryMode === "act"
                  ? m.automation_jobs_to_act({}, { locale })
                  : m.automation_jobs_to_check({}, { locale })
          ),
        ];
      }
      return [
        plain(m.automation_tell({}, { locale })),
        strong(ctx.agentLabel?.(agent) ?? agent),
        plain(m.automation_at_its_next_check({}, { locale })),
      ];
    }
    case "agent": {
      const agent = target.agentName?.trim();
      if (!agent) return [missing(m.automation_ask_an_agent({}, { locale }))];
      const clause = promptClause(target.prompt);
      return [
        plain(m.automation_ask({}, { locale })),
        strong(ctx.agentLabel?.(agent) ?? agent),
        ...(clause ? [plain(m.automation_to_clause({ clause }, { locale }))] : []),
      ];
    }
    default:
      return [missing(m.automation_do_something({}, { locale }))];
  }
}

interface SentenceSource {
  start: AutomationStart | null;
  schedule?: AutomationDraft["schedule"] | AutomationSchedule | null;
  event?: SentenceEvent;
  filter?: Readonly<Record<string, string>> | null;
  rules?: readonly AutomationFilterRule[] | null;
  slug?: string;
  scope?: "global" | "workspace";
  workspaceId?: string;
  target: AutomationDraft["target"];
}

function isDraft(
  input: AutomationJob | AutomationTrigger | AutomationDraft
): input is AutomationDraft {
  return "target" in input && "start" in input;
}

/** True when a persisted automation targets the retired `job.task` surface. */
export function isRetiredAutomationTarget(input: AutomationJob | AutomationTrigger): boolean {
  if (input.target_kind === RETIRED_TARGET_KIND || input.target_kind === "task") return true;
  return !isAutomationTrigger(input) && Boolean(input.task);
}

function entityTarget(input: AutomationJob | AutomationTrigger): AutomationDraft["target"] {
  const job = isAutomationTrigger(input) ? null : input;
  if (isRetiredAutomationTarget(input)) {
    return {
      kind: "retired",
      taskTitle: job?.task?.title?.trim() ? job.task.title : input.name,
      taskOwner: job?.task?.owner?.ref,
    };
  }
  if (input.target_kind === LOOP_TARGET_KIND) {
    return {
      kind: "loop",
      loopName: input.loop_target?.loop_name,
      loopInputs: input.loop_target?.inputs,
    };
  }
  const target = { agentName: input.agent_name, prompt: input.prompt };
  if (input.target_kind !== AGENT_INSTANCE_TARGET_KIND) return { kind: "agent", ...target };
  const deliveryMode = job ? job.delivery_mode || "check" : undefined;
  return { kind: "always-on", ...target, deliveryMode };
}

/** Start kind of a persisted job or trigger. */
export function automationStartOf(input: AutomationJob | AutomationTrigger): AutomationStart {
  if (!isAutomationTrigger(input)) return "schedule";
  return input.event.trim() === "webhook" ? "webhook" : "event";
}

/** Target kind of a persisted job or trigger (`retired` = preserved legacy `job.task`). */
export function automationDoesOf(input: AutomationJob | AutomationTrigger): AutomationDoes {
  const kind = entityTarget(input).kind;
  return kind ?? "agent";
}

function toSource(input: AutomationJob | AutomationTrigger | AutomationDraft): SentenceSource {
  if (isDraft(input)) {
    return {
      start: input.start,
      schedule: input.schedule,
      event: { event: input.event, ...input.template },
      filter: input.filter,
      rules: input.filter_rules,
      slug: input.webhook?.slug,
      scope: input.start === "webhook" ? "global" : "workspace",
      workspaceId: input.workspaceId,
      target: input.target,
    };
  }
  if (isAutomationTrigger(input)) {
    return {
      start: automationStartOf(input),
      event: input,
      filter: input.filter,
      rules: input.template_id ? null : input.filter_rules,
      slug: input.endpoint_slug,
      scope: input.scope,
      workspaceId: input.workspace_id,
      target: entityTarget(input),
    };
  }
  return {
    start: "schedule",
    schedule: input.schedule,
    scope: input.scope,
    workspaceId: input.workspace_id,
    target: entityTarget(input),
  };
}

/** The automation as one sentence of segments. */
export function describeAutomation(
  input: AutomationJob | AutomationTrigger | AutomationDraft,
  ctx: SentenceContext = {},
  locale = getLocale()
): AutomationSentence {
  const source = toSource(input);
  const does = doesSegments(source.target, ctx, locale);
  switch (source.start) {
    case "schedule":
      return [...scheduleSegments(source.schedule, ctx, locale), plain(", "), ...does, plain(".")];
    case "event":
      return [
        plain(m.automation_when({}, { locale })),
        ...eventSegments(source.event ?? {}, locale),
        ...projectClause(source.scope, source.workspaceId, ctx, locale),
        ...conditionSegments(source.filter, source.rules, locale),
        plain(", "),
        ...does,
        plain("."),
      ];
    case "webhook":
      return [
        ...webhookSegments(source.slug, locale),
        ...conditionSegments(source.filter, source.rules, locale),
        plain(", "),
        ...does,
        plain("."),
      ];
    default:
      return [
        plain(m.automation_when({}, { locale })),
        missing(m.automation_it_starts({}, { locale })),
        plain(", "),
        ...does,
        plain("."),
      ];
  }
}

/** Plain text of a sentence, for search, aria labels and palette subtitles. */
export function automationSentenceText(sentence: AutomationSentence): string {
  return sentence.map(segment => segment.text).join("");
}

/** True when any part of the sentence is still a placeholder. */
export function automationSentenceIsIncomplete(sentence: AutomationSentence): boolean {
  return sentence.some(segment => segment.missing === true);
}

export { formatAbsoluteInZone, formatOnceAt, zoneLabel } from "./automation-schedule-time";
