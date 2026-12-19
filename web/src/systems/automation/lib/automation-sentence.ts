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

import { humanCron } from "./cron-engine-presentation";
import { parseEventSelection } from "./trigger-event-id";
import {
  AGENT_INSTANCE_TARGET_KIND,
  LOOP_TARGET_KIND,
  RETIRED_TARGET_KIND,
} from "./automation-drafts";
import { isAutomationTrigger } from "./automation-entity";
import { humanizeFilterKey } from "./trigger-filter";
import { humanizeFireWindow } from "./automation-formatters";
import type { AutomationJob, AutomationSchedule, AutomationTrigger } from "../types";

export type AutomationStart = "schedule" | "event" | "webhook";
export type AutomationDoes = "agent" | "always-on" | "loop" | "retired";
/** Target kinds offered when creating or editing an automation. */
export type AutomationFormDoes = Exclude<AutomationDoes, "retired">;
/** The list's server-side `target` filter; always-on triggers have no filter value yet. */
export type AutomationListTarget = "agent" | "loop";

export interface AutomationSentenceSegment {
  text: string;
  /** Varying part (time, agent, Loop); rendered one step stronger than the glue. */
  emphasis: boolean;
  /** Draft part still to fill; rendered dashed and makes the draft "Needs a fix". */
  missing?: boolean;
}

export type AutomationSentence = readonly AutomationSentenceSegment[];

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
  /** Exact-match conditions (`data.stop_reason` → `error`). */
  filter?: Readonly<Record<string, string>>;
  webhook?: { slug?: string; webhookId?: string };
  target: {
    kind: AutomationDoes | null;
    agentName?: string;
    prompt?: string;
    loopName?: string;
    loopInputs?: Readonly<Record<string, unknown>>;
    taskTitle?: string;
    taskOwner?: string;
  };
  workspaceId?: string;
}

export interface SentenceContext {
  /** The global `automation.timezone`; defaults to UTC. */
  timeZone?: string;
  /** Resolves a workspace id to its project name; falls back to the id. */
  workspaceName?: (workspaceId: string) => string | null | undefined;
  /** Resolves an agent slug to its label; falls back to the slug. */
  agentLabel?: (name: string) => string;
}

const PROMPT_CLAUSE_MAX = 60;

function plain(text: string): AutomationSentenceSegment {
  return { text, emphasis: false };
}

function strong(text: string): AutomationSentenceSegment {
  return { text, emphasis: true };
}

function missing(text: string): AutomationSentenceSegment {
  return { text, emphasis: true, missing: true };
}

export function capitalize(text: string): string {
  return text.charAt(0).toUpperCase() + text.slice(1);
}

/** The automation time zone label; the daemon default is UTC. */
export function zoneLabel(ctx: SentenceContext): string {
  return ctx.timeZone?.trim() || "UTC";
}

const ONCE_AT_FORMATTERS = new Map<string, Intl.DateTimeFormat>();

function onceAtFormatter(timeZone: string, locale = getLocale()): Intl.DateTimeFormat {
  const cacheKey = locale + ":" + timeZone;
  let formatter = ONCE_AT_FORMATTERS.get(cacheKey);
  if (!formatter) {
    formatter = new Intl.DateTimeFormat(locale, {
      weekday: "short",
      month: "short",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
      hourCycle: "h23",
      timeZone,
    });
    ONCE_AT_FORMATTERS.set(cacheKey, formatter);
  }
  return formatter;
}

function zonedParts(
  date: Date,
  timeZone: string,
  locale = getLocale()
): Record<string, string> | null {
  let parts: Intl.DateTimeFormatPart[];
  try {
    parts = onceAtFormatter(timeZone, locale).formatToParts(date);
  } catch {
    return null;
  }
  return Object.fromEntries(parts.map(part => [part.type, part.value]));
}

/** `Thu Oct 8, 09:00` in the automation time zone (zone label not included). */
export function formatAbsoluteInZone(
  date: Date,
  ctx: SentenceContext = {},
  locale = getLocale()
): string {
  const part = zonedParts(date, zoneLabel(ctx), locale);
  if (!part) return date.toISOString();
  return m.automation_weekday_month_day_hour_minute(
    {
      weekday: part.weekday,
      month: part.month,
      day: part.day,
      hour: part.hour,
      minute: part.minute,
    },
    { locale }
  );
}

/** `Thu Oct 8 at 09:00 UTC` in the automation time zone. */
export function formatOnceAt(iso: string, ctx: SentenceContext = {}, locale = getLocale()): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  const timeZone = zoneLabel(ctx);
  const part = zonedParts(date, timeZone, locale);
  if (!part) return iso;
  return m.automation_weekday_month_day_at_hour_minute_timezone(
    {
      weekday: part.weekday,
      month: part.month,
      day: part.day,
      hour: part.hour,
      minute: part.minute,
      timeZone,
    },
    { locale }
  );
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

/** `with an error`, `with action deploy on main`, `with stop reason timeout and kind x`. */
function conditionSegments(
  filter: Readonly<Record<string, string>> | null | undefined,
  locale = getLocale()
): AutomationSentenceSegment[] {
  let branch: string | null = null;
  const clauses: AutomationSentenceSegment[][] = [];
  for (const [rawKey, rawValue] of Object.entries(filter ?? {})) {
    const key = rawKey.trim();
    const value = rawValue.trim();
    if (key === "" || value === "") continue;
    const prose = humanizeFilterKey(key, locale);
    if ((key === "branch" || key === "data.branch") && branch === null) branch = value;
    else if ((key === "stop_reason" || key === "data.stop_reason") && value === "error")
      clauses.push([plain(m.automation_an_error({}, { locale }))]);
    else clauses.push([plain(`${prose} `), strong(value)]);
  }
  if (clauses.length === 0 && branch === null) return [];
  const segments: AutomationSentenceSegment[] = [plain(m.automation_with({}, { locale }))];
  clauses.forEach((clause, index) => {
    if (index > 0) segments.push(plain(m.automation_and({}, { locale })));
    segments.push(...clause);
  });
  if (branch !== null) {
    if (clauses.length === 0)
      segments.push(plain(m.automation_branch({}, { locale })), strong(branch));
    else segments.push(plain(m.automation_on({}, { locale })), strong(branch));
  }
  return segments;
}

function eventSegments(
  event: string | undefined,
  locale = getLocale()
): AutomationSentenceSegment[] {
  const id = event?.trim() ?? "";
  if (id === "") return [missing(m.automation_something_happens({}, { locale }))];
  const selection = parseEventSelection(id, locale);
  switch (selection.catalogId) {
    case "session.created":
      return [plain(m.automation_a_session_starts({}, { locale }))];
    case "session.stopped":
      return [plain(m.automation_a_session_stops({}, { locale }))];
    case "hook.completed":
      return selection.hookName
        ? [
            plain(m.automation_the({}, { locale })),
            strong(selection.hookName),
            plain(m.automation_hook_completes({}, { locale })),
          ]
        : [
            missing(m.automation_a_hook({}, { locale })),
            plain(m.automation_completes({}, { locale })),
          ];
    case "ext":
      // An editor draft may still miss the extension or its event name.
      return selection.extExt.trim() && selection.extEvent.trim()
        ? [strong(id), plain(m.automation_fires({}, { locale }))]
        : [
            missing(m.automation_an_extension_event({}, { locale })),
            plain(m.automation_fires({}, { locale })),
          ];
    default:
      return [strong(id), plain(m.automation_fires({}, { locale }))];
  }
}

function projectClause(
  scope: "global" | "workspace" | undefined,
  workspaceId: string | undefined,
  ctx: SentenceContext,
  locale = getLocale()
): AutomationSentenceSegment[] {
  const id = workspaceId?.trim() ?? "";
  if (scope === "global" || id === "") return [plain(m.automation_in_any_project({}, { locale }))];
  const name = ctx.workspaceName?.(id) ?? id;
  return [plain(m.automation_in({}, { locale })), strong(name)];
}

function webhookSegments(
  slug: string | undefined,
  locale = getLocale()
): AutomationSentenceSegment[] {
  const value = slug?.trim();
  return value
    ? [
        plain(m.automation_when_another_app_calls_the({}, { locale })),
        strong(value),
        ...(locale === "en" ? [plain(" link")] : []),
      ]
    : [
        plain(m.automation_when_another_app_calls({}, { locale })),
        missing(m.automation_a_link({}, { locale })),
      ];
}

interface SentenceSource {
  start: AutomationStart | null;
  schedule?: AutomationDraft["schedule"] | AutomationSchedule | null;
  event?: string;
  filter?: Readonly<Record<string, string>> | null;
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
  if (input.target_kind === AGENT_INSTANCE_TARGET_KIND) {
    return { kind: "always-on", agentName: input.agent_name, prompt: input.prompt };
  }
  return { kind: "agent", agentName: input.agent_name, prompt: input.prompt };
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
      event: input.event,
      filter: input.filter,
      slug: input.webhook?.slug,
      scope: input.start === "webhook" ? "global" : "workspace",
      workspaceId: input.workspaceId,
      target: input.target,
    };
  }
  if (isAutomationTrigger(input)) {
    return {
      start: automationStartOf(input),
      event: input.event,
      filter: input.filter,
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
        ...eventSegments(source.event, locale),
        ...projectClause(source.scope, source.workspaceId, ctx, locale),
        ...conditionSegments(source.filter, locale),
        plain(", "),
        ...does,
        plain("."),
      ];
    case "webhook":
      return [
        ...webhookSegments(source.slug, locale),
        ...conditionSegments(source.filter, locale),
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
