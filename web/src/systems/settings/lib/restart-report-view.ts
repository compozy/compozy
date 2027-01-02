import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/restart";

import { isSingular } from "@/lib/plural";
import { restartReasonPhrase } from "@/systems/session/lib/session-restart";
import {
  terminalRunAgainRefusalNote,
  type TerminalRunAgainRefusal,
} from "@/systems/terminal/lib/terminal-ended";
import {
  terminalNeedsPerson,
  terminalRelaunchStop,
} from "@/systems/terminal/lib/terminal-relaunch";

import type { RestartReport, RestartReportItem } from "../types";
import { restartItemPlace } from "./restart-impact-view";
import { restartCountsLine, restartWhenLabel } from "./restart-report-text";

/** What a click in this page did with one item. */
export type RestartItemProgress =
  /** The request runs. */
  | { status: "starting" }
  /** CompozyOS accepted it. The report says how it goes on. */
  | { status: "accepted" }
  /** CompozyOS did not continue the turn. */
  | { status: "refused"; reason?: string }
  /** The command did not run again. */
  | { status: "not_run"; refusal: TerminalRunAgainRefusal }
  /** The request had no reply, so nothing is known about the item. */
  | { status: "no_reply" };

export interface RestartActedItem {
  /** The item at the click. An earlier restart leaves the report when its last item settles. */
  item: RestartReportItem;
  progress: RestartItemProgress;
}

export type RestartActedItems = ReadonlyMap<string, RestartActedItem>;

export type RestartItemAction = "continue" | "run_again" | "open";

export interface RestartReportRow {
  item: RestartReportItem;
  state: "attention" | "starting" | "running" | "settled";
  progress: RestartItemProgress | null;
  action: RestartItemAction | null;
}

export interface RestartReportRows {
  needsYou: RestartReportRow[];
  settled: RestartReportRow[];
}

export function restartReportItemKey({ restart_id, kind, id }: RestartReportItem): string {
  return `${restart_id}:${kind}:${id}`;
}

function isStarting(progress: RestartItemProgress | null): boolean {
  return progress?.status === "starting" || progress?.status === "accepted";
}

/** The request names the run, so a report without it cannot start the command. */
function canRunAgain({ can_run_again, run }: RestartReportItem): boolean {
  return can_run_again === true && run !== undefined;
}

/** The report has no record of the end, and the terminal texts need only the command. */
function endedCommand({ label }: RestartReportItem) {
  return { at: "", can_run_again: false, command: label, output: "none", reason: "" };
}

/**
 * A marked command that CompozyOS could not start again. The report keeps the reason after a
 * person runs the command, so the reason alone does not mean that it still waits.
 */
function waitsForRunAgain(item: RestartReportItem, progress: RestartItemProgress | null): boolean {
  if (item.kind !== "terminal" || item.outcome !== "ended" || !item.reason) return false;
  const relaunch = { state: "stopped", reason: item.reason };
  return (
    terminalNeedsPerson({ ended: endedCommand(item), relaunch }) &&
    (canRunAgain(item) || isStarting(progress))
  );
}

function openAction(item: RestartReportItem): RestartItemAction | null {
  return item.session_id ? "open" : null;
}

function attentionRow(
  item: RestartReportItem,
  progress: RestartItemProgress | null
): RestartReportRow {
  // An accepted turn that needs a person again failed after the click. Its new reason counts.
  const current = progress?.status === "accepted" ? null : progress;
  if (current?.status === "starting") {
    return { item, state: "starting", progress: current, action: null };
  }
  const action = item.can_continue ? "continue" : canRunAgain(item) ? "run_again" : null;
  return { item, state: "attention", progress: current, action: action ?? openAction(item) };
}

function settledRow(
  item: RestartReportItem,
  progress: RestartItemProgress | null
): RestartReportRow {
  if (isStarting(progress)) {
    const state = progress?.status === "accepted" ? "running" : "starting";
    return { item, state, progress, action: null };
  }
  return { item, state: "settled", progress, action: canRunAgain(item) ? "run_again" : null };
}

/** Work that the person started here keeps its place, so the result shows where the click was. */
function startedRow(item: RestartReportItem, progress: RestartItemProgress): RestartReportRow {
  const isRunning = progress.status === "accepted" && item.outcome !== "pending";
  return { item, state: isRunning ? "running" : "starting", progress, action: null };
}

function isContinuedHere(
  { kind, outcome }: RestartReportItem,
  progress: RestartItemProgress | null
): progress is RestartItemProgress {
  const isOnItsWay = outcome === "pending" || outcome === "continued";
  return kind !== "terminal" && isOnItsWay && isStarting(progress);
}

/**
 * The rows of the newest report. What still starts is only in the summary, because nobody can
 * act on it.
 */
export function restartReportRows(
  report: RestartReport,
  acted: RestartActedItems
): RestartReportRows {
  const rows: RestartReportRows = { needsYou: [], settled: [] };
  const listed = new Set<string>();
  for (const item of report.items) {
    const key = restartReportItemKey(item);
    listed.add(key);
    const progress = acted.get(key)?.progress ?? null;
    if (item.outcome === "needs_you") rows.needsYou.push(attentionRow(item, progress));
    else if (isContinuedHere(item, progress)) rows.needsYou.push(startedRow(item, progress));
    else if (waitsForRunAgain(item, progress))
      rows.needsYou.push(
        progress && isStarting(progress) ? startedRow(item, progress) : attentionRow(item, progress)
      );
    else if (item.outcome !== "pending") rows.settled.push(settledRow(item, progress));
  }
  for (const [key, { item, progress }] of acted) {
    if (listed.has(key) || !isStarting(progress)) continue;
    rows.needsYou.push(startedRow({ ...item, outcome: "continued" }, progress));
  }
  return rows;
}

/** The items that Continue all can still continue. */
export function continuableItems(rows: RestartReportRows): RestartReportItem[] {
  return rows.needsYou.flatMap(({ item, action }) => (action === "continue" ? [item] : []));
}

/** The line that names what settled. A process that survived was not interrupted. */
export function settledRowsLine(rows: readonly RestartReportRow[], locale: Locale): string {
  const counts = { continued: 0, relaunched: 0, reopened: 0, ended: 0, processes: 0 };
  for (const { item } of rows) {
    if (item.kind === "process") counts.processes += 1;
    else if (item.outcome !== "needs_you" && item.outcome !== "pending") counts[item.outcome] += 1;
  }
  return restartCountsLine(counts, locale);
}

/** How many items CompozyOS still starts on its own, or null when none. */
export function restartPendingText(report: RestartReport, locale: Locale): string | null {
  const { pending } = report.counts;
  if (pending === 0) return null;
  const values = { count: pending.toLocaleString(locale) };
  const isOne = isSingular(pending, locale);
  const onlyAgents = report.items.every(
    item => item.outcome !== "pending" || item.kind === "turn" || item.kind === "question"
  );
  if (onlyAgents) {
    return isOne
      ? m.restart_report_agents_starting_one(values, { locale })
      : m.restart_report_agents_starting_other(values, { locale });
  }
  return isOne
    ? m.restart_report_items_starting_one(values, { locale })
    : m.restart_report_items_starting_other(values, { locale });
}

/** Why a command did not start again. The report does not name the port. */
function terminalReason(reason: string, locale: Locale): string {
  if (reason === "port_in_use") return m.restart_report_port_in_use({}, { locale });
  const stop = terminalRelaunchStop({ state: "stopped", reason }, locale);
  if (!stop) return m.restart_report_needs_you({}, { locale });
  return stop.note ? `${stop.label}. ${stop.note}` : stop.label;
}

function attentionReason(item: RestartReportItem, locale: Locale): string {
  // The row has its own Continue button, so the text does not send the operator to the session.
  if (item.kind !== "terminal" && item.reason === "continuation_failed")
    return m.restart_report_continuation_failed({}, { locale });
  if (item.kind === "turn" || item.reason === "question_expired") {
    return restartReasonPhrase(
      { state: "interrupted", can_continue: item.can_continue, reason: item.reason },
      locale
    );
  }
  if (item.kind === "terminal" && item.reason) return terminalReason(item.reason, locale);
  return item.kind === "question"
    ? m.restart_report_waits_answer({}, { locale })
    : m.restart_report_needs_you({}, { locale });
}

function progressReason(
  item: RestartReportItem,
  progress: RestartItemProgress | null,
  locale: Locale
): string | null {
  switch (progress?.status) {
    case "refused":
      return [
        m.restart_report_did_not_start({}, { locale }),
        attentionReason({ ...item, reason: progress.reason }, locale),
      ].join(" · ");
    case "not_run":
      return terminalRunAgainRefusalNote(progress.refusal, endedCommand(item), locale);
    case "no_reply":
      return m.restart_report_no_reply({}, { locale });
    default:
      return null;
  }
}

interface RowDetailContext {
  /** The restart that the page shows. An item of an earlier one names its date. */
  restartId: string;
  nowMs: number;
  locale: Locale;
}

/** The place of the item, its date when it is older than this restart, and why it stopped. */
export function restartRowDetail(
  { item, state, progress }: RestartReportRow,
  { restartId, nowMs, locale }: RowDetailContext
): string {
  const at = item.restart_id === restartId ? Number.NaN : Date.parse(item.interrupted_at ?? "");
  const result = progressReason(item, progress, locale);
  const parts = [
    restartItemPlace(item),
    Number.isNaN(at) ? null : restartWhenLabel(at, nowMs, locale),
    result ?? (state === "attention" ? attentionReason(item, locale) : null),
  ];
  return parts.filter(Boolean).join(" · ");
}

/** What the restart did with the item. An unknown reason gets the text of its outcome. */
export function restartOutcomeText(item: RestartReportItem, locale: Locale): string {
  if (item.kind === "process" && item.outcome === "continued")
    return m.restart_report_process_runs({ pid: item.id }, { locale });
  switch (item.outcome) {
    case "continued":
      return m.restart_report_outcome_continued({}, { locale });
    case "relaunched":
      return m.restart_report_outcome_relaunched({}, { locale });
    case "reopened":
      return m.restart_report_outcome_reopened({}, { locale });
    case "pending":
      return m.restart_report_starting({}, { locale });
    case "needs_you":
      return m.restart_report_needs_you({}, { locale });
    case "ended":
      return item.reason === "canceled_by_restart"
        ? m.restart_report_outcome_canceled({}, { locale })
        : m.restart_report_outcome_ended({}, { locale });
  }
}

/** What a screen reader hears after a click. */
export function restartProgressAnnouncement(acted: RestartActedItems, locale: Locale): string {
  const all = [...acted.values()];
  if (all.some(({ progress }) => progress.status === "starting"))
    return m.restart_report_starting({}, { locale });
  const failed = all.filter(({ progress }) => progress.status !== "accepted").length;
  if (failed === 0) return all.length > 0 ? m.restart_report_running({}, { locale }) : "";
  const values = { count: failed.toLocaleString(locale) };
  return isSingular(failed, locale)
    ? m.restart_report_not_started_one(values, { locale })
    : m.restart_report_not_started_other(values, { locale });
}
