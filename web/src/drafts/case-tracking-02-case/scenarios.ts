/** What each state of the case screen shows: a case, its view and how much of it is open. */
import { BATCH_CASE, BATCH_SIGNAL_CASE } from "../case-tracking-shared/fixtures/batch";
import {
  CAME_BACK_CASE,
  ORIGIN_DENIED_CASE,
  OWN_SESSION_CASE,
} from "../case-tracking-shared/fixtures/edges";
import { HANDOFF_CASE, HANDOFF_UNSTATED_CASE } from "../case-tracking-shared/fixtures/handoff";
import {
  FUTURE_RESULT_CASE,
  LETTER_CASE,
  UNKNOWN_RESULT_CASE,
} from "../case-tracking-shared/fixtures/letter";
import { LONG_CASE, LONG_EVENTS, LONG_PAGES } from "../case-tracking-shared/fixtures/long";
import { MISSING_CASE } from "../case-tracking-shared/fixtures/missing";
import { HANDED_CASE, SLICES_CASE } from "../case-tracking-shared/fixtures/slices";
import {
  DIRECT_CASE,
  NO_FIX_CASE,
  NO_FIX_UNSTATED_CASE,
  NOISY_CASE,
  NOISY_FIRST_PAGE,
  NOISY_SIGNALS_CASE,
  PR_UNKNOWN_CASE,
  RETRY_CASE,
  SEEN_AGAIN_CASE,
} from "../case-tracking-shared/fixtures/straight";
import {
  FIVE_WAITING_CASE,
  PERMISSION_CASE,
  TWO_WAITING_CASE,
  WAITING_CASE,
} from "../case-tracking-shared/fixtures/waiting";
import type { Attempt, Case, CaseEvent } from "../case-tracking-shared/model";

import type { Statement, StatementKind } from "../case-tracking-shared/statement";

export type CaseView = "path" | "lanes" | "graph" | "events";

export interface CaseScenario {
  data: Case;
  /** Attempts and events that the first read leaves out. */
  pages?: Record<string, Attempt[]>;
  events?: CaseEvent[];
  /** The step whose last page of attempts failed. Its group is open. */
  failedStep?: string;
  /** The control that states a result: open, failed, done, or taken back. */
  confirming?: StatementKind;
  saveFails?: boolean;
  statement?: Statement;
  withdrawn?: Statement[];
  selected?: string;
  /** View options is open. */
  optionsOpen?: boolean;
  /** The agent or connection that is selected in the graph. */
  picked?: string;
}

const LONG: CaseScenario = { data: LONG_CASE, pages: LONG_PAGES, events: LONG_EVENTS };

const RESOLVED: Statement = {
  kind: "resolved",
  note: "No crash since release 4.18.1.",
};

const SCENARIOS: Record<string, CaseScenario> = {
  "flow-2": { data: DIRECT_CASE },
  "flow-3": { data: NO_FIX_CASE },
  "flow-3-unstated": { data: NO_FIX_UNSTATED_CASE },
  "flow-4": { data: RETRY_CASE },
  "flow-5": { data: HANDOFF_CASE },
  "flow-5-unstated": { data: HANDOFF_UNSTATED_CASE },
  "graph-node": { data: HANDOFF_CASE, picked: "n_implementer_general" },
  "graph-edge": { data: BATCH_CASE, picked: "n_triage_general>n_investigator_research" },
  options: { data: HANDOFF_CASE, optionsOpen: true },
  "flow-6": { data: WAITING_CASE },
  permission: { data: PERMISSION_CASE },
  "needs-two": { data: TWO_WAITING_CASE },
  "needs-five": { data: FIVE_WAITING_CASE },
  "flow-7": { data: BATCH_SIGNAL_CASE },
  "flow-7-key": { data: BATCH_CASE },
  "flow-8": { data: SLICES_CASE },
  "flow-8-handed": { data: HANDED_CASE },
  "flow-10": { data: LETTER_CASE },
  "future-result": { data: FUTURE_RESULT_CASE },
  "future-result-unknown": { data: UNKNOWN_RESULT_CASE },
  "pr-unknown": { data: PR_UNKNOWN_CASE },
  "flow-11": LONG,
  // The attempt is far after the first page. A change of view must keep it.
  "flow-11-far": { ...LONG, selected: "a_tr_47" },
  "flow-11-page-error": { ...LONG, failedStep: "translator" },
  "flow-12": { data: MISSING_CASE },
  "result-confirm": { data: HANDOFF_CASE, confirming: "resolved" },
  "result-live": { ...LONG, confirming: "resolved" },
  "result-live-stated": {
    ...LONG,
    statement: { kind: "resolved", note: "The articles that people read are done." },
  },
  "result-error": { data: HANDOFF_CASE, confirming: "resolved", saveFails: true },
  "result-resolved": { data: HANDOFF_CASE, statement: RESOLVED },
  "result-no-action": { data: NO_FIX_UNSTATED_CASE, statement: { kind: "no_action" } },
  "result-withdrawn": { data: HANDOFF_CASE, withdrawn: [RESOLVED] },
  "came-back": { data: CAME_BACK_CASE },
  "seen-again": { data: SEEN_AGAIN_CASE },
  noise: { data: NOISY_FIRST_PAGE, events: NOISY_CASE.events },
  "noise-signals": { data: NOISY_SIGNALS_CASE },
  "own-session": { data: OWN_SESSION_CASE },
  "origin-denied": { data: ORIGIN_DENIED_CASE },
};

export interface CaseStart {
  scenario: CaseScenario;
  view: CaseView;
  open: boolean;
}

const SUFFIX = /-(lanes|graph|events|open|pt)$/;

/** `flow-5-lanes-pt` is flow 5, in Lanes, in Brazilian Portuguese. */
export function startOf(state: string): CaseStart {
  let id = state;
  let view: CaseView = "path";
  let open = false;
  for (let match = SUFFIX.exec(id); match; match = SUFFIX.exec(id)) {
    if (match[1] === "lanes" || match[1] === "graph" || match[1] === "events") view = match[1];
    if (match[1] === "open") open = true;
    id = id.slice(0, match.index);
  }
  return { scenario: SCENARIOS[id] ?? { data: HANDOFF_CASE }, view, open };
}
