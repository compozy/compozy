import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import { LOOP_WATCH_EVENT_KINDS } from "@/generated/loop-enums";

import type { LoopDefinition, LoopWatchEventSubscription, LoopWatchEventsState } from "../types";
import type { LoopNodeLifecycle } from "./loop-node-lifecycle";

export interface WaitEventOption {
  value: string;
  label: string;
}

const plainWatchEventLabelsForLocale = (locale = getLocale()): Record<string, string> => ({
  "loop.execution.completed": m.loops_when_a_step_finishes({}, { locale }),
  "loop.execution.failed": m.loops_when_a_step_fails({}, { locale }),
  "loop.node.terminal": m.loops_when_a_step_settles({}, { locale }),
  "loop.terminal": m.loops_when_a_loop_finishes({}, { locale }),
  "automation.run.completed": m.loops_when_an_automation_finishes({}, { locale }),
  "automation.run.failed": m.loops_when_an_automation_fails({}, { locale }),
  "event.post_record": m.loops_when_a_record_is_posted({}, { locale }),
});

/**
 * Plain-language picker options derived from the generated supported-watch-event list,
 * putting step completion and failure first since they replace retired task run events.
 */
export const WAIT_EVENT_OPTIONS: readonly WaitEventOption[] = [
  "loop.execution.completed",
  "loop.execution.failed",
  ...LOOP_WATCH_EVENT_KINDS.filter(
    kind => kind !== "loop.execution.completed" && kind !== "loop.execution.failed"
  ),
].map(value => ({
  value,
  label: plainWatchEventLabelsForLocale()[value] ?? value,
}));

export const RETIRED_WATCH_EVENT_REPLACEMENTS: Readonly<Record<string, string>> = {
  "task.run.completed": "loop.execution.completed",
  "task.run.failed": "loop.execution.failed",
  "task.status_changed": "",
  "task.blocked": "",
  "task.unblocked": "",
  "task.recovered": "",
  "task.needs_attention": "",
};

export const RETIRED_WATCH_FIELD_REPLACEMENTS: Readonly<Record<string, string>> = {
  "event.task_id": "event.execution_id",
  "event.payload.task_id": "event.execution_id",
  "event.payload.task_run_id": "event.execution_id",
};

const RETIRED_FIELD_KEYS = Object.keys(RETIRED_WATCH_FIELD_REPLACEMENTS);

export function plainWaitEventLabel(kind: string, locale = getLocale()): string {
  return plainWatchEventLabelsForLocale(locale)[kind] ?? kind;
}

export function isRetiredWatchEvent(kind: string): boolean {
  const trimmed = kind.trim();
  return (
    trimmed in RETIRED_WATCH_EVENT_REPLACEMENTS ||
    trimmed.startsWith("task.") ||
    trimmed.startsWith("coordinator.")
  );
}

export function findRetiredWatchField(filter: string): string | null {
  for (const field of RETIRED_FIELD_KEYS) {
    const pattern = new RegExp(`(^|[^A-Za-z0-9_.])${field.replaceAll(".", "\\.")}(?![A-Za-z0-9_])`);
    if (pattern.test(filter)) return field;
  }
  return null;
}

export interface WatchFilterPrefill {
  /** Replacement field name, e.g. `event.execution_id`. */
  field: string;
  /** Comparison operator extracted from the saved filter. */
  operator: "==" | "!=";
  /** Always cleared because an old Task ID never matches an execution ID. */
  literal: "";
}

/**
 * Prefills the replacement field for a retired filter (`event.execution_id` for `event.task_id`)
 * while clearing any compared literal so the operator supplies a real execution ID.
 */
export function prefillWatchFilter(savedFilter: string, targetField?: string): WatchFilterPrefill {
  const detected =
    (targetField && targetField in RETIRED_WATCH_FIELD_REPLACEMENTS ? targetField : null) ??
    findRetiredWatchField(savedFilter);
  const field = detected
    ? (RETIRED_WATCH_FIELD_REPLACEMENTS[detected] ?? "event.execution_id")
    : "event.execution_id";
  const operator: "==" | "!=" = savedFilter.includes("!=") ? "!=" : "==";
  return { field, operator, literal: "" };
}

export function composeWatchFilter(
  field: string,
  operator: "==" | "!=",
  literal: string,
  customFilter: string,
  useCustom: boolean
): string {
  if (useCustom) return customFilter.trim();
  const trimmed = literal.trim();
  if (trimmed === "") return "";
  return `${field} ${operator} ${JSON.stringify(trimmed)}`;
}

export interface NodeWatchContext {
  isWaitNode: boolean;
  savedKind: string;
  savedFilter: string;
  amendedKind: string | null;
  amendedFilter: string | null;
  suggestedKind: string;
  suggestedField: string;
}

function asRecord(value: unknown): Record<string, unknown> | null {
  return typeof value === "object" && value !== null && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : null;
}

function str(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

function filterContainsTarget(filter: string | undefined, target: string): boolean {
  return (filter ?? "").includes(target);
}

function findMatchingWatchSubscription(
  subscriptions: readonly LoopWatchEventSubscription[],
  reason: string,
  target: string
): LoopWatchEventSubscription | undefined {
  if (reason === "retired_watch_event" && target !== "") {
    const exactKind = subscriptions.find(sub => sub.kind === target);
    if (exactKind) return exactKind;
  }
  if (reason === "retired_watch_field" && target !== "") {
    const exactField = subscriptions.find(sub => filterContainsTarget(sub.filter, target));
    if (exactField) return exactField;
  }
  return (
    subscriptions.find(
      sub => isRetiredWatchEvent(sub.kind) || findRetiredWatchField(sub.filter ?? "") !== null
    ) ?? subscriptions[0]
  );
}

/** Reads the authored watch/wait event kind and filter for one quarantined node. */
export function extractNodeWatchContext(
  definition: LoopDefinition | undefined,
  node: LoopNodeLifecycle,
  watchEvents?: LoopWatchEventsState | null
): NodeWatchContext {
  const graphNode = definition?.graph.nodes.find(entry => entry.id === node.nodeId);
  const rawGraphNode = asRecord(graphNode);
  const params = asRecord(graphNode?.params);
  let isWaitNode = false;
  let savedKind = "";
  let savedFilter = "";

  const rawEvents = Array.isArray(params?.events)
    ? params.events
    : Array.isArray(rawGraphNode?.events)
      ? rawGraphNode.events
      : null;

  if (graphNode?.kind === "wait") {
    const eventSpec = asRecord(params?.event);
    if (eventSpec) {
      isWaitNode = true;
      savedKind = str(eventSpec.kind);
      savedFilter = str(eventSpec.filter);
    }
  } else if (rawEvents) {
    const events = rawEvents
      .map(asRecord)
      .filter((item): item is Record<string, unknown> => item !== null);
    const matching =
      events.find(
        item =>
          isRetiredWatchEvent(str(item.kind)) || findRetiredWatchField(str(item.filter)) !== null
      ) ?? events[0];
    if (matching) {
      savedKind = str(matching.kind);
      savedFilter = str(matching.filter);
    }
  }

  const reason = node.quarantineEntry?.reason ?? "";
  const target = node.quarantineEntry?.target ?? "";
  const canReadRunSubscriptions =
    graphNode === undefined || graphNode.kind === "watch-events" || graphNode.kind === "wait";
  if (
    canReadRunSubscriptions &&
    (savedKind === "" || savedFilter === "") &&
    watchEvents &&
    watchEvents.subscriptions.length > 0
  ) {
    const sub = findMatchingWatchSubscription(watchEvents.subscriptions, reason, target);
    if (sub) {
      if (savedKind === "") savedKind = sub.kind;
      if (savedFilter === "") savedFilter = sub.filter ?? "";
    }
  }

  if (savedKind === "" && reason === "retired_watch_event" && target !== "") {
    savedKind = target;
  }
  if (savedFilter === "" && reason === "retired_watch_field" && target !== "") {
    savedFilter = target;
  }

  const amended = node.quarantineEntry?.watchAmendment?.events[0];
  const suggestedKind =
    (savedKind in RETIRED_WATCH_EVENT_REPLACEMENTS
      ? RETIRED_WATCH_EVENT_REPLACEMENTS[savedKind]
      : "") || "loop.execution.completed";
  const detectedField =
    findRetiredWatchField(savedFilter) ??
    (target in RETIRED_WATCH_FIELD_REPLACEMENTS ? target : null);
  const suggestedField = detectedField
    ? (RETIRED_WATCH_FIELD_REPLACEMENTS[detectedField] ?? "event.execution_id")
    : "event.execution_id";

  return {
    isWaitNode,
    savedKind,
    savedFilter,
    amendedKind: amended?.kind ?? null,
    amendedFilter: amended?.filter ?? null,
    suggestedKind,
    suggestedField,
  };
}

export interface WatchAmendValidationInput {
  reason: string;
  kind: string;
  filter: string;
  savedKind: string;
  savedFilter: string;
  literal: string;
  useCustomFilter: boolean;
}

export type WatchAmendValidationResult = { ok: true } | { ok: false; error: string };

const EMPTY_LITERAL_COMPARISON = /(?:==|!=)\s*(?:""|'')/;

/** Validates a replacement wait event or filter before sending `amendLoopNode` / `bulkAmendLoopNodes`. */
export function validateWatchAmendDraft(
  input: WatchAmendValidationInput,
  locale = getLocale()
): WatchAmendValidationResult {
  const kind = input.kind.trim();
  const filter = input.filter.trim();
  if (kind === "") {
    return { ok: false, error: m.loops_choose_an_event_to_wait_for({}, { locale }) };
  }
  if (isRetiredWatchEvent(kind)) {
    return {
      ok: false,
      error: m.loops_that_event_was_retired_pick_a_current_event({}, { locale }),
    };
  }
  if (input.reason === "retired_watch_event" && kind === input.savedKind.trim()) {
    return {
      ok: false,
      error: m.loops_pick_a_different_event_than_the_retired_one({}, { locale }),
    };
  }
  if (input.reason === "retired_watch_field") {
    if (!input.useCustomFilter && input.literal.trim() === "") {
      return { ok: false, error: m.loops_enter_the_value_to_match_before_saving({}, { locale }) };
    }
    if (filter === "") {
      return { ok: false, error: m.loops_enter_a_filter_expression({}, { locale }) };
    }
    if (EMPTY_LITERAL_COMPARISON.test(filter)) {
      return {
        ok: false,
        error: m.loops_enter_the_value_to_match_an_empty_value({}, { locale }),
      };
    }
    const retiredField = findRetiredWatchField(filter);
    if (retiredField) {
      const replacement = RETIRED_WATCH_FIELD_REPLACEMENTS[retiredField] ?? "event.execution_id";
      return {
        ok: false,
        error: m.loops_replace_retiredfield_with_replacement(
          { retiredField, replacement },
          { locale }
        ),
      };
    }
    if (input.savedFilter.trim() !== "" && filter === input.savedFilter.trim()) {
      return { ok: false, error: m.loops_update_the_filter_before_saving({}, { locale }) };
    }
  } else if (filter !== "") {
    const retiredField = findRetiredWatchField(filter);
    if (retiredField) {
      const replacement = RETIRED_WATCH_FIELD_REPLACEMENTS[retiredField] ?? "event.execution_id";
      return {
        ok: false,
        error: m.loops_replace_retiredfield_with_replacement(
          { retiredField, replacement },
          { locale }
        ),
      };
    }
  }
  return { ok: true };
}
