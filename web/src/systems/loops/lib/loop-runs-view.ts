import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import type { StateGlyphState } from "@compozy/ui";

import type { LoopRun, LoopRunStatus } from "../types";
import {
  isLiveLoopRun,
  isLoopRunStatus,
  loopStatusLabel,
  loopStatusGlyph,
} from "./loop-formatters";

/** The runs roster's client-side outcome filter: `all` or one daemon run status. */
export type LoopOutcomeValue = "all" | LoopRunStatus;

function statusOf(run: LoopRun): LoopRunStatus | null {
  return isLoopRunStatus(run.status) ? run.status : null;
}

/**
 * The runs roster, answering "which runs need me" before anything else.
 *
 * The ordering is the daemon's. It ranks needs-you above live above terminal in
 * SQL, before the page is cut, so a run that needs a person cannot be stranded
 * on page two by a client-side sort of whatever happened to load (B-001). This
 * model only groups what arrives — it never reorders inside a group, and it
 * never re-reads a run to find out whether it needs attention.
 */

export type LoopRunGroupId = "needs-you" | "active" | "recent";

export interface LoopRunRow {
  run: LoopRun;
  statusLabel: string;
  statusGlyph: StateGlyphState;
  /** Imported history never animates, even when its recorded status was live. */
  statusStill: boolean;
  needsYou: boolean;
  /** A sentence that adds something the status pill has not already said. */
  summaryLine: string | null;
  /** "step 4 of 6" while live, "2 rounds" once finished, "not started" before. */
  progressLabel: string;
}

export interface LoopRunGroup {
  id: LoopRunGroupId;
  label: string;
  /** The daemon's ranking, restated. Readonly so no consumer can re-sort it. */
  rows: readonly LoopRunRow[];
}

export interface LoopRunsEmptyState {
  title: string;
  body: string;
  actionLabel: string;
}

export interface LoopRunsRosterModel {
  /** Only groups with rows, in server order: needs-you, then active, then recent. */
  groups: readonly LoopRunGroup[];
  /**
   * Rows on screen after filtering — not the workspace's run count.
   *
   * The list read is paged and carries its own `next_cursor`, so this slice has
   * no standing to be called a total. A real aggregate has to come from the
   * server's `aggregates` envelope, which is the only thing that counts rows
   * nobody has loaded.
   */
  loadedCount: number;
  needsYouCount: number;
  /** Set only when there is genuinely nothing — never when a read is in flight. */
  emptyState: LoopRunsEmptyState | null;
}

const groupLabelsForLocale = (locale = getLocale()): Record<LoopRunGroupId, string> => ({
  "needs-you": m.loops_needs_you({}, { locale }),
  active: m.loops_active({}, { locale }),
  recent: m.loops_recent({}, { locale }),
});

/** Group order is the server's ranking, restated so the page cannot drift from it. */
const GROUP_ORDER: readonly LoopRunGroupId[] = ["needs-you", "active", "recent"];

function groupOf(run: LoopRun): LoopRunGroupId {
  // Attention is a served summary, not something the page infers from status.
  if (!run.historical && run.attention) return "needs-you";
  return isLiveLoopRun(run) ? "active" : "recent";
}

/**
 * Sentences that earn their place. A terminal row's pill already says "Done", so
 * repeating it underneath would be noise — and the artifact that would make the
 * line worth reading is not on the list read, which is exactly the N+1 the
 * server-owned summary exists to avoid.
 */
const liveSummariesForLocale = (locale = getLocale()): Partial<Record<LoopRunStatus, string>> => ({
  running: m.loops_moving_on_its_own({}, { locale }),
  watching: m.loops_watching_for_its_event({}, { locale }),
  queued: m.loops_waiting_for_a_free_slot({}, { locale }),
  paused: m.loops_paused_by_an_operator({}, { locale }),
  blocked: m.loops_blocked_and_waiting({}, { locale }),
});

const attentionSummariesForLocale = (locale = getLocale()): Record<string, string> => ({
  approval: m.loops_an_approval_is_waiting({}, { locale }),
  quarantine: m.loops_a_step_needs_a_decision({}, { locale }),
  request: m.loops_a_question_is_waiting({}, { locale }),
});

function summaryLine(run: LoopRun, locale = getLocale()): string | null {
  if (run.historical) return null;
  const attention = run.attention;
  if (attention) {
    const base =
      attentionSummariesForLocale(locale)[attention.kind] ?? m.loops_waiting_on_you({}, { locale });
    const gate = run.active_gate_id?.trim();
    return gate && attention.kind === "approval"
      ? m.loops_base_on_gate({ base, gate }, { locale })
      : base;
  }
  const status = statusOf(run);
  return status ? (liveSummariesForLocale(locale)[status] ?? null) : null;
}

function progressLabel(run: LoopRun, locale = getLocale()): string {
  const progress = run.progress;
  if (!isLiveLoopRun(run)) {
    const rounds = Math.max(progress.round, 1);
    return rounds === 1
      ? m.loops_1_round({}, { locale })
      : m.loops_rounds_rounds({ rounds }, { locale });
  }
  if (progress.steps_total <= 0) return m.loops_not_started({}, { locale });
  const base = m.loops_step_steps_done_of_steps_total(
    { steps_done: progress.steps_done, steps_total: progress.steps_total },
    { locale }
  );
  // The round counter earns its place only past round 1, on every surface.
  return progress.round > 1
    ? m.loops_base_round_round({ base, round: progress.round }, { locale })
    : base;
}

function buildRow(run: LoopRun, locale = getLocale()): LoopRunRow {
  const needsYou = !run.historical && Boolean(run.attention);
  return {
    run,
    // A run that needs a person leads with that fact, not with the mechanism
    // that produced it.
    statusLabel: needsYou ? m.loops_needs_you({}, { locale }) : loopStatusLabel(run.status, locale),
    statusGlyph: needsYou ? "attention" : loopStatusGlyph(run.status),
    statusStill: run.historical,
    needsYou,
    summaryLine: summaryLine(run, locale),
    progressLabel: progressLabel(run, locale),
  };
}

export function buildRunsRoster(
  runs: readonly LoopRun[],
  outcome: LoopOutcomeValue = "all",
  hasActiveFilters = outcome !== "all",
  locale = getLocale()
): LoopRunsRosterModel {
  const filtered = outcome === "all" ? runs : runs.filter(run => run.status === outcome);
  const buckets = new Map<LoopRunGroupId, LoopRunRow[]>();
  for (const run of filtered) {
    const id = groupOf(run);
    const rows = buckets.get(id);
    // Server order is preserved by appending: grouping partitions, it never sorts.
    if (rows) rows.push(buildRow(run, locale));
    else buckets.set(id, [buildRow(run, locale)]);
  }
  const groups = GROUP_ORDER.filter(id => (buckets.get(id)?.length ?? 0) > 0).map(id => ({
    id,
    label: groupLabelsForLocale(locale)[id],
    rows: buckets.get(id) ?? [],
  }));
  return {
    groups,
    loadedCount: filtered.length,
    needsYouCount: buckets.get("needs-you")?.length ?? 0,
    emptyState:
      filtered.length === 0
        ? {
            title: hasActiveFilters
              ? m.loops_no_runs_match_this_filter({}, { locale })
              : m.loops_no_runs_yet({}, { locale }),
            body: hasActiveFilters
              ? m.loops_clear_the_filter_to_see_the_rest_of({}, { locale })
              : m.loops_start_a_loop_from_the_catalog_and_its({}, { locale }),
            actionLabel: hasActiveFilters
              ? m.loops_clear_filter({}, { locale })
              : m.loops_browse_loops({}, { locale }),
          }
        : null,
  };
}

/** Compact token count for a run's budget cell (`412K`, `2.4M`, `12K`, `0`). */
export function formatTokenCount(tokens: number, locale = getLocale()): string {
  if (!Number.isFinite(tokens) || tokens <= 0) return "0";
  if (tokens >= 1_000_000) {
    const millions = tokens / 1_000_000;
    return m.loops_value_m(
      {
        value: Number.isInteger(millions)
          ? millions
          : millions.toLocaleString(locale, {
              minimumFractionDigits: 1,
              maximumFractionDigits: 1,
              useGrouping: false,
            }),
      },
      { locale }
    );
  }
  if (tokens >= 1_000) {
    const thousands = tokens / 1_000;
    // One-decimal precision, matching `formatTokenBudget` (1500 -> "1.5K", never "2K").
    return m.loops_value_k(
      {
        value: Number.isInteger(thousands)
          ? thousands
          : thousands.toLocaleString(locale, {
              minimumFractionDigits: 1,
              maximumFractionDigits: 1,
              useGrouping: false,
            }),
      },
      { locale }
    );
  }
  return String(Math.round(tokens));
}

const originKindLabelsForLocale = (locale = getLocale()): Record<string, string> => ({
  manual: m.loops_started_by_you({}, { locale }),
  user: m.loops_started_by_you({}, { locale }),
  operator: m.loops_started_by_you({}, { locale }),
  cli: m.loops_command_line({}, { locale }),
  http: "API",
  uds: m.loops_local_call({}, { locale }),
  native_tool: m.loops_an_agent({}, { locale }),
  agent: m.loops_an_agent({}, { locale }),
  schedule: m.loops_scheduled_2({}, { locale }),
  webhook: m.loops_triggered({}, { locale }),
  trigger: m.loops_triggered({}, { locale }),
  event: m.loops_triggered({}, { locale }),
  session: m.loops_from_a_session({}, { locale }),
});

/** Machine ids (`sess_01J…`, `looprun-8f3a…`) are not names; they stay off the line. */
const MACHINE_REF = /^[a-z]+[_-][A-Za-z0-9_-]{6,}$/;

function originPart(kind: string, ref: string, locale = getLocale()): string {
  const label = originKindLabelsForLocale(locale)[kind] ?? kind;
  const showRef = ref !== "" && kind !== "session" && !MACHINE_REF.test(ref);
  if (!label) return showRef ? ref : "";
  return showRef ? `${label} · ${ref}` : label;
}

/**
 * Where a run came from (`Scheduled · nightly`, `Started by you · pedro`), read
 * from the origin the daemon recorded and put in plain words. Machine ids stay
 * off the line; the raw pair lives on the run page. Falls back to the em dash
 * rather than guessing a starter.
 */
export function loopRunOriginLine(
  run: Pick<
    LoopRun,
    "started_origin_kind" | "started_by_kind" | "started_by_ref" | "started_origin_ref"
  >,
  locale = getLocale()
): string {
  const originKind = run.started_origin_kind || "";
  const originRef = run.started_origin_ref || "";
  if (originKind && originRef) return originPart(originKind, originRef, locale);
  const actorKind = run.started_by_kind || "";
  const actorRef = run.started_by_ref || "";
  if (actorKind && actorRef) return originPart(actorKind, actorRef, locale);
  if (originKind) return originPart(originKind, "", locale);
  if (actorKind) return originPart(actorKind, "", locale);
  return originRef || actorRef || "—";
}

/** `generation / cap` label for a run row (`2 / 50`, `5 / ∞`). */
export function runGenerationLabel(run: Pick<LoopRun, "generation" | "iteration_cap">): string {
  const cap = run.iteration_cap === 0 ? "∞" : String(run.iteration_cap);
  return `${run.generation} / ${cap}`;
}

function formatInputValue(value: unknown): string {
  if (typeof value === "string") return value;
  if (typeof value === "boolean" || typeof value === "number") return String(value);
  return JSON.stringify(value);
}

/**
 * A compact preview of a run's resolved inputs for the runs table (`slug: x ·
 * branch: main`), truthful to `loop_run.inputs`. The run projection carries no
 * per-run goal, so the inputs stand in for "what this run is about".
 */
export function formatRunInputs(inputs?: Record<string, unknown>, max = 2): string {
  if (!inputs) return "";
  return Object.entries(inputs)
    .slice(0, max)
    .map(([key, value]) => `${key}: ${formatInputValue(value)}`)
    .join(" · ");
}

export type LoopBudgetTone = "neutral" | "warn" | "destructive";

export interface LoopBudgetBar {
  tokensLabel: string;
  hasCap: boolean;
  /** Fill percent `0..100` when a budget is set; null when unlimited. */
  percent: number | null;
  tone: LoopBudgetTone;
}

/**
 * Models a run's token budget mini-bar. Uncapped runs (`budget_tokens == 0`,
 * opt-in budgets off) show the raw token count with no fill; a set budget renders
 * a clamped fill that warns near the ceiling and turns danger at/over it.
 */
export function loopBudgetBar(
  run: Pick<LoopRun, "tokens_used" | "budget_tokens">,
  locale = getLocale()
): LoopBudgetBar {
  const tokensLabel = m.loops_value_tok(
    { value: formatTokenCount(run.tokens_used, locale) },
    { locale }
  );
  if (!run.budget_tokens || run.budget_tokens <= 0) {
    return { tokensLabel, hasCap: false, percent: null, tone: "neutral" };
  }
  const ratio = run.tokens_used / run.budget_tokens;
  const percent = Math.max(0, Math.min(100, Math.round(ratio * 100)));
  const tone: LoopBudgetTone = ratio >= 1 ? "destructive" : ratio >= 0.9 ? "warn" : "neutral";
  return { tokensLabel, hasCap: true, percent, tone };
}
