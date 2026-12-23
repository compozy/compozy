/** Rows of the case list: every case of the other fixtures, and thousands of synthetic ones. */
import type { Case, CaseOutcome, CaseState, CaseSummary } from "../model";
import { BATCH_CASE, BATCH_SIGNAL_CASE } from "./batch";
import { pullRequest, signal, source } from "./build";
import { CAME_BACK_CASE, ORIGIN_DENIED_CASE, OWN_SESSION_CASE } from "./edges";
import { HANDOFF_CASE } from "./handoff";
import { LETTER_CASE } from "./letter";
import { LONG_CASE } from "./long";
import { MISSING_CASE } from "./missing";
import { SLICES_CASE } from "./slices";
import { DIRECT_CASE, NO_FIX_CASE, RETRY_CASE, SEEN_AGAIN_CASE } from "./straight";
import { WAITING_CASE } from "./waiting";

export const LIST_NOW = "2026-12-22T12:10:00Z";

export const PROJECTS: Record<string, string> = {
  ws_demo: "storefront",
  ws_demo_help: "help-center",
  ws_demo_books: "back-office",
};

export const AGENTS: Record<string, string> = {
  triage: "Triage",
  investigator: "Investigator",
  orchestrator: "Orchestrator",
  implementer: "Implementer",
  "letter-writer": "Letter Writer",
  translator: "Translator",
};

export const SOURCES = [
  "Storefront errors",
  "Platform alarms",
  "Support inbox",
  "Accounts receivable",
] as const;

function lastAgent(data: Case): CaseSummary["last_agent"] {
  const step = data.steps.findLast(item => item.kind === "agent" && item.on_main_path);
  return step?.agent_name ? { name: step.agent_name, label: step.label } : undefined;
}

/** What the list read returns for a case. Only the first signal comes with it. */
function toSummary(data: Case, workspace = "ws_demo"): CaseSummary {
  const {
    steps: _steps,
    graph: _graph,
    links: _links,
    events: _events,
    gaps: _gaps,
    ...rest
  } = data;
  return {
    ...rest,
    workspace_ids: [workspace],
    origin: { ...data.origin, signals: data.origin.signals.slice(0, 1) },
    signals_total: data.origin.signals.length,
    last_agent: lastAgent(data),
  };
}

const NO_COUNTS: CaseSummary["counts"] = {
  sessions: 0,
  attempts: 0,
  failures: 0,
  retries: 0,
  stalls: 0,
  waiting_operator: 0,
  gaps: 0,
};

/** The state of the case screen that a row opens. */
const SCREEN: Record<string, string> = {
  [WAITING_CASE.id]: "flow-6",
  [LONG_CASE.id]: "flow-11",
  [HANDOFF_CASE.id]: "flow-5",
  [BATCH_CASE.id]: "flow-7-key",
  [BATCH_SIGNAL_CASE.id]: "flow-7",
  [DIRECT_CASE.id]: "flow-2",
  [NO_FIX_CASE.id]: "flow-3",
  [RETRY_CASE.id]: "flow-4",
  [SLICES_CASE.id]: "flow-8",
  [LETTER_CASE.id]: "flow-10",
  [MISSING_CASE.id]: "flow-12",
  [CAME_BACK_CASE.id]: "came-back",
  [SEEN_AGAIN_CASE.id]: "seen-again",
  [OWN_SESSION_CASE.id]: "own-session",
  [ORIGIN_DENIED_CASE.id]: "origin-denied",
};

export const screenOf = (id: string) => SCREEN[id] ?? "flow-2";

export const CASES: readonly CaseSummary[] = [
  toSummary(WAITING_CASE),
  toSummary(LONG_CASE, "ws_demo_help"),
  toSummary(HANDOFF_CASE),
  toSummary(BATCH_CASE),
  toSummary(DIRECT_CASE),
  toSummary(NO_FIX_CASE),
  toSummary(RETRY_CASE),
  toSummary(SLICES_CASE),
  toSummary(LETTER_CASE, "ws_demo_books"),
  toSummary(MISSING_CASE),
  toSummary(CAME_BACK_CASE),
  toSummary(SEEN_AGAIN_CASE),
  toSummary(OWN_SESSION_CASE),
  toSummary(ORIGIN_DENIED_CASE),
];

/** Signals of a case that are not the first one, so a search can say which one matched. */
export const OTHER_SIGNALS: Readonly<Record<string, readonly { key: string; title: string }[]>> = {
  [BATCH_CASE.id]: BATCH_CASE.origin.signals.slice(1),
};

const SUBJECTS: Record<(typeof SOURCES)[number], { prefix: string; titles: readonly string[] }> = {
  "Storefront errors": {
    prefix: "STOREFRONT-DEMO",
    titles: [
      "Search returns no results for accented words",
      "Product page fails when a photo is missing",
      "Coupon field accepts an expired code",
      "Address form loses the apartment number",
      "Cart total is wrong with two coupons",
      "Wish list shows deleted products",
    ],
  },
  "Platform alarms": {
    prefix: "ALARM-DEMO",
    titles: [
      "Email queue is 20 minutes behind",
      "Disk of the report server is 85% full",
      "Slow response on the orders service",
      "Backup took twice the usual time",
    ],
  },
  "Support inbox": {
    prefix: "SUPPORT-DEMO",
    titles: [
      "Customer asks for the invoice of a past order",
      "Password reset email arrives in the wrong language",
      "Return label does not print",
      "Question about delivery to an island",
    ],
  },
  "Accounts receivable": {
    prefix: "invoice",
    titles: ["Invoice is 5 days late", "Payment has no matching invoice", "Invoice was paid twice"],
  },
};

const NAMES = Object.keys(AGENTS);
const WORKSPACES = Object.keys(PROJECTS);
const SPREAD: readonly CaseState[] = [
  "delivered",
  "resolved",
  "no_action",
  "delivered",
  "settled",
  "resolved",
  "delivered",
  "no_action",
  "failed",
  "resolved",
];

/** The same rows on every load: a capture must not depend on chance. */
function random(seed: number): () => number {
  let value = seed;
  return () => {
    value = (value * 1_103_515_245 + 12_345) % 2_147_483_648;
    return value / 2_147_483_648;
  };
}

function resultOf(state: CaseState, index: number, at: string): CaseOutcome | undefined {
  if (state === "delivered") return pullRequest(100 + (index % 900), "merged", at, "a_demo");
  if (state !== "resolved" && state !== "no_action") return undefined;
  return { kind: state, at, stated_by: "agent", evidence: "recorded" };
}

const LIVE = new Set<CaseState>(["in_progress", "stalled", "needs_operator"]);

function stateOf(index: number, next: () => number): CaseState {
  if (index < 2) return "needs_operator";
  if (index < 5) return "stalled";
  if (index < 19) return "in_progress";
  return index % 97 === 0 ? "regressed" : (SPREAD[Math.floor(next() * SPREAD.length)] ?? "settled");
}

function synthetic(index: number, next: () => number, worked: boolean): CaseSummary {
  const label = SOURCES[Math.floor(next() * SOURCES.length)] ?? SOURCES[0];
  const { prefix, titles } = SUBJECTS[label];
  const title = titles[Math.floor(next() * titles.length)] ?? "";
  const key = `${prefix}-${(worked ? 1000 : 9000) + index}`;
  const updated = Date.parse(LIST_NOW) - (index * 29 + Math.floor(next() * 25) + 4) * 60_000;
  const opened = updated - Math.floor(next() * 220 + 6) * 60_000;
  const updated_at = new Date(updated).toISOString();
  const opened_at = new Date(opened).toISOString();
  const state = worked ? stateOf(index, next) : "unknown";
  const failures = worked && next() > 0.8 ? 1 + Math.floor(next() * 3) : 0;
  const attempts = 2 + Math.floor(next() * 7) + failures;
  const name = NAMES[Math.floor(next() * NAMES.length)] ?? "triage";
  return {
    id: `case_demo_${worked ? "w" : "s"}${index}`,
    case_key: key,
    key_evidence: "signal_key",
    title,
    state,
    needs_operator: state === "needs_operator",
    origin: source(label, [signal(key, title, opened_at)]),
    workspace_ids: [WORKSPACES[Math.floor(next() * WORKSPACES.length)] ?? "ws_demo"],
    opened_at,
    updated_at,
    closed_at: LIVE.has(state) ? undefined : updated_at,
    path_kind: "main",
    main_path: [],
    outcome: worked ? resultOf(state, index, updated_at) : undefined,
    counts: worked
      ? {
          ...NO_COUNTS,
          sessions: attempts,
          attempts,
          failures,
          stalls: state === "stalled" ? 1 : 0,
        }
      : NO_COUNTS,
    signals_total: 1,
    last_agent: worked ? { name, label: AGENTS[name] ?? name } : undefined,
  };
}

const rows = (count: number, seed: number, worked: boolean) => {
  const next = random(seed);
  return Array.from({ length: count }, (_, index) => synthetic(index, next, worked));
};

const TOTAL = 4218;

/** Flow 11: more cases than anyone scrolls through. */
export const manyCases = (): readonly CaseSummary[] => [
  ...CASES,
  ...rows(TOTAL - CASES.length, 41, true),
];

export const signalsWithoutWork = (count: number): readonly CaseSummary[] => rows(count, 7, false);
