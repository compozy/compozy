import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/** The event, project, link and condition parts of the automation sentence. */

import type { AutomationFilterRule } from "../types";
import { ruleOperatorLabel } from "./automation-filter-operators";
import { SOURCE_CHANGED, readyTriggerOf, readyTriggerTarget } from "./automation-trigger-templates";
import { parseEventSelection } from "./trigger-event-id";
import { humanizeFilterKey } from "./trigger-filter";

export interface AutomationSentenceSegment {
  text: string;
  /** Varying part (time, agent, Loop); rendered one step stronger than the glue. */
  emphasis: boolean;
  /** Draft part still to fill; rendered dashed and makes the draft "Needs a fix". */
  missing?: boolean;
}

export type AutomationSentence = readonly AutomationSentenceSegment[];

export interface SentenceContext {
  /** The global `automation.timezone`; defaults to UTC. */
  timeZone?: string;
  /** Resolves a workspace id to its project name; falls back to the id. */
  workspaceName?: (workspaceId: string) => string | null | undefined;
  /** Resolves an agent slug to its label; falls back to the slug. */
  agentLabel?: (name: string) => string;
}

export function plain(text: string): AutomationSentenceSegment {
  return { text, emphasis: false };
}

export function strong(text: string): AutomationSentenceSegment {
  return { text, emphasis: true };
}

export function missing(text: string): AutomationSentenceSegment {
  return { text, emphasis: true, missing: true };
}

interface SentenceCondition {
  key: string;
  op: string;
  value: string;
}

/** Both kinds of condition in one list. A blank one says nothing yet. */
function sentenceConditions(
  filter: Readonly<Record<string, string>> | null | undefined,
  rules: readonly AutomationFilterRule[] | null | undefined
): SentenceCondition[] {
  const conditions: SentenceCondition[] = [];
  const add = (field: string, op: string, text: string) => {
    const key = field.trim();
    const value = text.trim();
    if (key !== "" && value !== "") conditions.push({ key, op, value });
  };
  for (const [key, value] of Object.entries(filter ?? {})) add(key, "equals", value);
  for (const rule of rules ?? []) add(rule.field, rule.op, (rule.value ?? []).join(", "));
  return conditions;
}

function conditionClause(
  { key, op, value }: SentenceCondition,
  locale: Locale
): AutomationSentenceSegment[] {
  const prose = humanizeFilterKey(key, locale);
  if (op === "exists") {
    return [
      plain(
        value.toLowerCase() === "true"
          ? m.automation_rule_present({ field: prose }, { locale })
          : m.automation_rule_absent({ field: prose }, { locale })
      ),
    ];
  }
  if (op !== "equals") return [plain(`${prose} ${ruleOperatorLabel(op, locale)} `), strong(value)];
  return (key === "stop_reason" || key === "data.stop_reason") && value === "error"
    ? [plain(m.automation_an_error({}, { locale }))]
    : [plain(`${prose} `), strong(value)];
}

/** `with an error`, `with action deploy on main`, `with stop reason timeout and kind x`. */
export function conditionSegments(
  filter: Readonly<Record<string, string>> | null | undefined,
  rules: readonly AutomationFilterRule[] | null | undefined,
  locale = getLocale()
): AutomationSentenceSegment[] {
  const conditions = sentenceConditions(filter, rules);
  const branch = conditions.find(
    ({ key, op }) => op === "equals" && (key === "branch" || key === "data.branch")
  );
  const clauses = conditions.flatMap(condition =>
    condition === branch ? [] : [conditionClause(condition, locale)]
  );
  if (conditions.length === 0) return [];
  const segments: AutomationSentenceSegment[] = [plain(m.automation_with({}, { locale }))];
  clauses.forEach((clause, index) => {
    if (index > 0) segments.push(plain(m.automation_and({}, { locale })));
    segments.push(...clause);
  });
  if (branch) {
    const glue = clauses.length === 0 ? m.automation_branch : m.automation_on;
    segments.push(plain(glue({}, { locale })), strong(branch.value));
  }
  return segments;
}

/** The event of a trigger, with the template of a source. */
export interface SentenceEvent {
  event?: string;
  template_id?: string | null;
  template_config?: unknown;
}

/** A ready trigger in words. The phrase is missing until the trigger names its source. */
function templateSegments(
  source: SentenceEvent,
  locale = getLocale()
): AutomationSentenceSegment[] {
  const ready = readyTriggerOf(source);
  if (!ready) {
    const id = source.template_id?.trim() || SOURCE_CHANGED;
    return [strong(id), plain(m.automation_fires({}, { locale }))];
  }
  const phrase =
    ready === "file.changed"
      ? m.automation_a_file_changes({}, { locale })
      : m.automation_a_new_github_issue_opens({}, { locale });
  return [readyTriggerTarget(source) === "" ? missing(phrase) : plain(phrase)];
}

export function eventSegments(
  source: SentenceEvent,
  locale = getLocale()
): AutomationSentenceSegment[] {
  const id = source.event?.trim() ?? "";
  if (id === "") return [missing(m.automation_something_happens({}, { locale }))];
  if (id === SOURCE_CHANGED) return templateSegments(source, locale);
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

export function projectClause(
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

export function webhookSegments(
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
