import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_subagents";
import type { StateGlyphState, StatusDotTone } from "@compozy/ui";
import { markdownLineToPlainText } from "../../lib/markdown-plain-text";
import type { SubagentStatus, SubagentView } from "./types";
export { type SubagentLocationRow, subagentLocationRows } from "./subagent-location";

export const getSubagentBannerStopFailed = m.session_subagents_could_not_stop_subagents;

/** Avatar dot per state. Queued draws a hollow indicator ring (`ring` = null tone). */
export interface SubagentDotSignal {
  tone: StatusDotTone | null;
  pulse: boolean;
}

export function subagentDot(status: SubagentStatus): SubagentDotSignal {
  switch (status) {
    case "queued":
      return { tone: null, pulse: false };
    case "running":
      return { tone: "success", pulse: true };
    case "waiting":
      return { tone: "attn", pulse: false };
    case "completed":
      return { tone: "success", pulse: false };
    case "failed":
      return { tone: "destructive", pulse: false };
    case "canceled":
    case "interrupted":
      return { tone: "faint", pulse: false };
  }
}

const LIVE_STATUSES: ReadonlySet<SubagentStatus> = new Set(["queued", "running", "waiting"]);

/** A waiting subagent counts as live: it has not settled. */
export function isSubagentLive(status: SubagentStatus): boolean {
  return LIVE_STATUSES.has(status);
}

export function isSubagentStoppable(subagent: SubagentView): boolean {
  return subagent.origin === "delegated" && isSubagentLive(subagent.status);
}

/** Whitespace collapsed to single spaces. */
export function collapseWhitespace(text: string | null | undefined): string {
  return (text ?? "").replace(/\s+/g, " ").trim();
}

/** First non-empty line as plain text (agent output is markdown, D-09), whitespace collapsed. */
export function firstLine(text: string | null | undefined): string {
  for (const line of (text ?? "").split(/\r?\n/)) {
    const plain = collapseWhitespace(markdownLineToPlainText(line));
    if (plain !== "") return plain;
  }
  return "";
}

export type SubagentLineTwoTone = "default" | "destructive";

export interface SubagentCardLines {
  /** Progress or result text under the title; empty when there is none (the trail carries the word). */
  lineTwo: string;
  lineTwoTone: SubagentLineTwoTone;
}

/**
 * Card line 2 (UT-W05): live → progress; completed → the result's first line;
 * failed → the error's first line in danger; canceled or interrupted → the
 * result (or last progress). The status word lives in the trail, never here.
 */
export function subagentCardLines(subagent: SubagentView): SubagentCardLines {
  // A resumed child is working on a later message. The delegation's frozen
  // result or failure still belongs in its details, not its current progress.
  if (!isSubagentLive(subagent.status) && subagent.child_activity === "working") {
    return { lineTwo: "Follow-up in progress", lineTwoTone: "default" };
  }
  const failed = subagent.status === "failed";
  let text: string;
  if (isSubagentLive(subagent.status)) {
    text = firstLine(subagent.progress);
  } else if (failed) {
    text = firstLine(subagent.error) || firstLine(subagent.result_preview);
  } else if (subagent.status === "completed") {
    text = firstLine(subagent.result_preview);
  } else {
    text = firstLine(subagent.result_preview) || firstLine(subagent.progress);
  }
  return { lineTwo: text, lineTwoTone: failed ? "destructive" : "default" };
}

function parseMs(iso: string | null | undefined): number | null {
  if (!iso) return null;
  const ms = Date.parse(iso);
  return Number.isFinite(ms) ? ms : null;
}

/**
 * The clock behind one elapsed label: `ticking` counts from `startMs` on the
 * shared ticker; `frozen` is a fixed server-side span; `none` shows nothing.
 */
export type SubagentElapsedClock =
  | { kind: "none" }
  | { kind: "frozen"; ms: number }
  | { kind: "ticking"; startMs: number };

/**
 * Elapsed source (UT-W06): server `started_at` to `settled_at`. A live row
 * ticks; a stale row (stream not confirmed since reconnect) freezes at its last
 * server `updated_at` instead of ticking.
 */
export function subagentElapsedClock(
  subagent: SubagentView,
  options: { stale?: boolean } = {}
): SubagentElapsedClock {
  const startMs = parseMs(subagent.started_at);
  if (startMs === null) return { kind: "none" };
  const settledMs = parseMs(subagent.settled_at);
  if (settledMs !== null) return { kind: "frozen", ms: settledMs - startMs };
  if (!isSubagentLive(subagent.status)) return { kind: "none" };
  if (options.stale) {
    const updatedMs = parseMs(subagent.updated_at);
    return updatedMs === null ? { kind: "none" } : { kind: "frozen", ms: updatedMs - startMs };
  }
  return { kind: "ticking", startMs };
}

/** Word ink: `live` for work in flight, `attention` for needs-you, `settled` for finished rows. */
export type SubagentDisplayTone = "live" | "attention" | "destructive" | "settled";

/** One row's status, shared by every subagent surface (sidebar, roster, card, hover, group). */
export interface SubagentDisplay {
  glyph: StateGlyphState;
  word: string;
  tone: SubagentDisplayTone;
  /** Finished without needing anyone (Done, Idle, Canceled, Interrupted): the title dims. */
  settled: boolean;
  /** The trail's clock: ticking while Working, frozen once Done, otherwise none. */
  clock: SubagentElapsedClock;
}

const NO_CLOCK: SubagentElapsedClock = { kind: "none" };
const READ_DELIVERIES: ReadonlySet<string> = new Set(["delivered", "acknowledged"]);

const display = (
  glyph: StateGlyphState,
  word: string,
  tone: SubagentDisplayTone,
  clock: SubagentElapsedClock = NO_CLOCK
): SubagentDisplay => ({ glyph, word, tone, settled: tone === "settled", clock });

/**
 * The one derived display state, in the session `StateGlyph` vocabulary for native and delegated
 * rows alike. A settled child that resumed reads Working; a delivered one gone quiet reads Idle.
 */
export function subagentDisplay(
  subagent: SubagentView,
  options: { stale?: boolean } = {},
  locale: Locale = getLocale()
): SubagentDisplay {
  const { status } = subagent;
  if (!isSubagentLive(status) && subagent.child_activity === "working") {
    return display("running", m.session_subagents_working({}, { locale }), "live");
  }
  switch (status) {
    case "queued":
      return display("queued", m.session_subagents_queued({}, { locale }), "live");
    case "running":
      return subagent.work_state === "waiting_for_children"
        ? display("delegated", m.session_subagents_waiting_on_subagents({}, { locale }), "live")
        : display(
            "running",
            m.session_subagents_working({}, { locale }),
            "live",
            subagentElapsedClock(subagent, options)
          );
    case "waiting":
      return display("attention", m.session_subagents_waiting_for_you({}, { locale }), "attention");
    case "completed":
      // Idle keeps the delegation's frozen duration: reading the result does
      // not change how long the work took.
      return subagent.child_activity === "idle" && READ_DELIVERIES.has(subagent.delivery)
        ? display(
            "idle",
            m.session_subagents_idle({}, { locale }),
            "settled",
            subagentElapsedClock(subagent, options)
          )
        : display(
            "done",
            m.session_subagents_done({}, { locale }),
            "settled",
            subagentElapsedClock(subagent, options)
          );
    case "failed":
      return display("failed", m.session_subagents_failed({}, { locale }), "destructive");
    case "canceled":
      return display("stopped", m.session_subagents_canceled({}, { locale }), "settled");
    case "interrupted":
      return display("stopped", m.session_subagents_interrupted({}, { locale }), "settled");
  }
}

const GLYPH_URGENCY: readonly StateGlyphState[] = [
  "attention",
  "failed",
  "running",
  "delegated",
  "queued",
  "done",
  "idle",
  "stopped",
];

/** Group aggregate (transcript VC-03): the most urgent member glyph present. */
export function subagentGroupGlyph(
  subagents: readonly SubagentView[],
  locale: Locale = getLocale()
): StateGlyphState {
  const present = new Set(
    subagents.map(subagent => subagentDisplay(subagent, undefined, locale).glyph)
  );
  return GLYPH_URGENCY.find(glyph => present.has(glyph)) ?? "idle";
}

/**
 * Group span (UT-W07): first `started_at` to last `settled_at`, ticking while a
 * member is live. Withheld while any member's end is unknown: no start yet, a
 * stale live row, or a settled row without `settled_at`.
 */
export function subagentGroupClock(
  subagents: readonly SubagentView[],
  options: { stale?: boolean } = {}
): SubagentElapsedClock {
  let firstStart = Number.POSITIVE_INFINITY;
  let lastSettle = Number.NEGATIVE_INFINITY;
  let live = false;
  for (const subagent of subagents) {
    const startMs = parseMs(subagent.started_at);
    if (startMs === null) return { kind: "none" };
    firstStart = Math.min(firstStart, startMs);
    if (isSubagentLive(subagent.status)) {
      if (options.stale) return { kind: "none" };
      live = true;
      continue;
    }
    // A resumed child works past its delegation's settle instant, so no
    // delegation span describes the group's current work.
    if (subagent.child_activity === "working") return { kind: "none" };
    const settledMs = parseMs(subagent.settled_at);
    if (settledMs === null) return { kind: "none" };
    lastSettle = Math.max(lastSettle, settledMs);
  }
  if (subagents.length === 0) return { kind: "none" };
  if (live) return { kind: "ticking", startMs: firstStart };
  return { kind: "frozen", ms: lastSettle - firstStart };
}

export type SubagentSummaryTone = "live" | "failed" | "settled";

export interface SubagentGroupSummary {
  label: string;
  summary: string;
  tone: SubagentSummaryTone;
  settled: boolean;
}

const plural = (count: number, one: string, many = `${one}s`) => (count === 1 ? one : many);

/**
 * Group copy (UT-W07): `3 subagents` and `2 working · 1 needs you · 1 done ·
 * 1 failed`. Tone is `failed` when any failed, else `live` while any is live.
 */
export function subagentGroupSummary(
  subagents: readonly SubagentView[],
  locale: Locale = getLocale()
): SubagentGroupSummary {
  const counts = { working: 0, waiting: 0, done: 0, failed: 0, canceled: 0, interrupted: 0 };
  for (const subagent of subagents) {
    const { glyph } = subagentDisplay(subagent, undefined, locale);
    if (glyph === "attention") counts.waiting += 1;
    else if (glyph === "failed") counts.failed += 1;
    else if (glyph === "done" || glyph === "idle") counts.done += 1;
    else if (glyph === "stopped")
      counts[subagent.status === "canceled" ? "canceled" : "interrupted"] += 1;
    else counts.working += 1;
  }
  const parts = [
    counts.working > 0
      ? m.session_subagents_working_working({ working: counts.working }, { locale })
      : null,
    counts.waiting > 0
      ? m.session_subagents_waiting_needs_you({ waiting: counts.waiting }, { locale })
      : null,
    counts.done > 0 ? m.session_subagents_done_done({ done: counts.done }, { locale }) : null,
    counts.failed > 0
      ? m.session_subagents_failed_failed({ failed: counts.failed }, { locale })
      : null,
    counts.canceled > 0
      ? m.session_subagents_canceled_canceled({ canceled: counts.canceled }, { locale })
      : null,
    counts.interrupted > 0
      ? m.session_subagents_interrupted_interrupted({ interrupted: counts.interrupted }, { locale })
      : null,
  ].filter((part): part is string => part !== null);
  const live = counts.working + counts.waiting > 0;
  return {
    label: `${subagents.length} ${plural(subagents.length, m.session_subagents_subagent({}, { locale }))}`,
    summary: parts.join(" · "),
    tone: counts.failed > 0 ? "failed" : live ? "live" : "settled",
    settled: !live,
  };
}

export const getSubagentModelNotReported = m.session_subagents_not_reported;

export interface SubagentRuntimeLabel {
  model: string | null;
  effort: string | null;
  fast: boolean;
}

/** Hover runtime row (UT-W08): `null` model renders `Not reported` and drops effort. */
export function subagentRuntimeLabel(subagent: SubagentView): SubagentRuntimeLabel {
  const model = subagent.runtime.model?.trim() || null;
  const effort = subagent.runtime.reasoning_effort?.trim() || null;
  return {
    model,
    effort: model === null ? null : effort,
    fast: subagent.runtime.speed === "fast",
  };
}

// Newest first by creation; a row without a creation instant (an older daemon,
// a partial fixture) falls back to its last update instead of breaking the sort.
const orderKey = (subagent: SubagentView): string =>
  subagent.created_at || subagent.updated_at || "";
const byNewest = (a: SubagentView, b: SubagentView) => orderKey(b).localeCompare(orderKey(a));

/** Inspector roster split (UT-W19): failed pinned, then live (waiting first), then previous. */
export interface SubagentRosterGroups {
  failed: SubagentView[];
  live: SubagentView[];
  previous: SubagentView[];
}

export function subagentRosterGroups(
  subagents: readonly SubagentView[],
  locale: Locale = getLocale()
): SubagentRosterGroups {
  // A settled child that resumed reads Working, so it rejoins the live rows.
  const ordered = [...subagents].sort(byNewest).map(subagent => ({
    subagent,
    ...subagentDisplay(subagent, undefined, locale),
  }));
  const pick = (keep: (row: (typeof ordered)[number]) => boolean) =>
    ordered.flatMap(row => (keep(row) ? [row.subagent] : []));
  const live = (row: (typeof ordered)[number]) => !row.settled && row.glyph !== "failed";
  return {
    failed: pick(row => row.glyph === "failed"),
    live: [
      ...pick(row => row.glyph === "attention"),
      ...pick(row => live(row) && row.glyph !== "attention"),
    ],
    previous: pick(row => row.settled),
  };
}

export function subagentRosterTitle(liveCount: number, locale: Locale = getLocale()): string {
  return liveCount > 0
    ? m.session_subagents_subagents_live_count_running({ live_count: liveCount }, { locale })
    : m.session_subagents_subagents({}, { locale });
}

/**
 * Waiting banner rows (UT-W13): the live delegated subagents, shown only when
 * the parent has no running turn. Provider-native rows never raise it.
 */
export function subagentWaitingBannerRows(
  subagents: readonly SubagentView[],
  parentTurnRunning: boolean
): SubagentView[] {
  if (parentTurnRunning) return [];
  return subagents.filter(isSubagentStoppable);
}

const WAKE_PENDING_DELIVERIES: ReadonlySet<string> = new Set(["pending", "claimed"]);

/**
 * A settled result is queued to wake the parent (`delivery` pending or
 * claimed): the waiting banner's delegated glyph breathes (composer VC-01).
 */
export function subagentWakePending(subagents: readonly SubagentView[]): boolean {
  return subagents.some(subagent => WAKE_PENDING_DELIVERIES.has(subagent.delivery));
}

/** Per-parent counts from the rows' display state (a resumed child is live), like `subagent_summary`. */
export interface SubagentCounts {
  live: number;
  total: number;
  failed: number;
  /** Live subagents waiting for the operator. */
  attention: number;
}

export function subagentCounts(
  subagents: readonly SubagentView[],
  locale: Locale = getLocale()
): SubagentCounts {
  const counts: SubagentCounts = { live: 0, total: subagents.length, failed: 0, attention: 0 };
  for (const { tone } of subagents.map(subagent => subagentDisplay(subagent, undefined, locale))) {
    if (tone === "live" || tone === "attention") counts.live += 1;
    if (tone === "attention") counts.attention += 1;
    if (tone === "destructive") counts.failed += 1;
  }
  return counts;
}

export interface SubagentChipState {
  glyph: StateGlyphState;
  text: string;
  ariaLabel: string;
}

/**
 * Sidebar chip (UT-W17): hidden once everything settled without a failure or
 * pending attention. Glyph by urgency — attention > failed > running, with
 * `delegated` replacing running while the parent has no running turn. Text is
 * `live/total` while anything is live, else the total alone.
 */
export function subagentChipState(
  counts: SubagentCounts,
  parentTurnRunning: boolean,
  locale: Locale = getLocale()
): SubagentChipState | null {
  const { live, total, failed, attention } = counts;
  if (total === 0 || (live === 0 && failed === 0 && attention === 0)) return null;
  const glyph: StateGlyphState =
    attention > 0
      ? "attention"
      : failed > 0
        ? "failed"
        : parentTurnRunning
          ? "running"
          : "delegated";
  if (live > 0) {
    return {
      glyph,
      text: `${live}/${total}`,
      // COPY.md "Subagent Terms" fixes this label; the attention glyph carries "needs you".
      ariaLabel: m.session_subagents_running_total(
        {
          live,
          total,
          unit: plural(total, m.session_subagents_subagent({}, { locale })),
        },
        { locale }
      ),
    };
  }
  return {
    glyph,
    text: String(total),
    ariaLabel: m.session_subagents_failed_total(
      {
        total,
        unit: plural(total, m.session_subagents_subagent({}, { locale })),
        failed,
      },
      { locale }
    ),
  };
}

export interface SubagentComposerSignal {
  /** `idle` while nothing runs; `attention` when a live subagent needs you. */
  state: "idle" | "running" | "attention";
  /** The live dot on the subagents icon, as on a subagent's avatar; `null` while nothing runs. */
  dot: SubagentDotSignal | null;
  /** Live subagents beside the icon; `null` while nothing runs. */
  count: number | null;
  ariaLabel: string;
}

/**
 * Composer control: a quiet icon until a subagent runs, then the avatar's live
 * dot (running pulses; one that needs you takes the accent) and the live count.
 * Failures stay in the popover: the control reports activity, not history.
 */
export function subagentComposerSignal(
  counts: SubagentCounts,
  failed = false,
  locale: Locale = getLocale()
): SubagentComposerSignal {
  const { live, total, attention } = counts;
  if (live === 0) {
    // A failed read leaves the roster unknown, not empty.
    const idle =
      total === 0
        ? m.session_subagents_subagents_none_yet({}, { locale })
        : m.session_subagents_subagents_none_running({}, { locale });
    return {
      state: "idle",
      dot: null,
      count: null,
      ariaLabel: failed ? m.session_subagents_subagents_couldnt_load({}, { locale }) : idle,
    };
  }
  const needsYou =
    attention > 0 ? m.session_subagents_attention_needs_you({ attention }, { locale }) : "";
  return {
    state: attention > 0 ? "attention" : "running",
    dot: subagentDot(attention > 0 ? "waiting" : "running"),
    count: live,
    ariaLabel: m.session_subagents_subagents_live_running_needs_you(
      { live, needs_you: needsYou },
      { locale }
    ),
  };
}
