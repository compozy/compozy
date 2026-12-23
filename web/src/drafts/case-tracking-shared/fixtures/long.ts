/** Flow 11: one case with 148 sessions. Only the first page of each step is in the first read. */
import type { Attempt, AttemptStatus, Case } from "../model";
import {
  askedBy,
  attemptPages,
  buildCase,
  collected,
  signal,
  source,
  type AttemptSeed,
  type CaseSeed,
} from "./build";

const DAY = "2026-12-20";
const ARTICLES = [
  "Change a delivery address",
  "Return an item",
  "Pay with a gift card",
  "Track an order",
  "Cancel an order",
  "Use a discount code",
  "Update a payment method",
  "Contact a seller",
];
const START = Date.parse(`${DAY}T08:20:00Z`);
const iso = (minutes: number) => new Date(START + minutes * 60_000).toISOString();

const FAILED = new Set([17, 46, 47, 92]);
const STUCK = new Set([73]);
const PARALLEL = 4;

function statusOf(index: number): AttemptStatus {
  if (FAILED.has(index)) return "failed";
  if (STUCK.has(index)) return "stalled";
  return index > 125 ? "running" : "completed";
}

/** Minutes from the start. A translator takes the next article one minute after its last one. */
function schedule(count: number): { start: number; end: number }[] {
  const free = Array.from({ length: PARALLEL }, (_, lane) => lane);
  let last = 0;
  let lane = 0;
  return Array.from({ length: count }, (_, index) => {
    // A failed article goes back to the same translator.
    if (!FAILED.has(index - 1)) lane = free.indexOf(Math.min(...free));
    const start = Math.max(free[lane] ?? 0, last);
    const end = start + (FAILED.has(index) ? 2 : 11 + (index % 3));
    free[lane] = end + 1;
    last = start;
    return { start, end };
  });
}

const TIMES = schedule(128);
const DONE = Math.max(...TIMES.slice(0, 126).map(item => item.end));

/** 124 articles in 128 attempts, four at a time. An article that failed runs once more. */
function translation(_: unknown, index: number): AttemptSeed {
  const status = statusOf(index);
  const { start, end } = TIMES[index] ?? { start: 0, end: 0 };
  const live = status === "running";
  // A retry is the same article again, so it does not move the count.
  const place = index - [...FAILED].filter(failed => failed < index).length;
  const article = `${ARTICLES[place % ARTICLES.length]} (${Math.floor(place / 8) + 1})`;
  return {
    id: `a_tr_${index + 1}`,
    title: article,
    status,
    started_at: iso(start),
    ended_at: live ? undefined : iso(end),
    asked: `Translate "${article}" to Portuguese. Keep the product names.`,
    returned:
      status === "completed" ? "Translated. The links and the product names are kept." : undefined,
    error: status === "failed" ? { detail: "The model provider had no capacity." } : undefined,
    cause: askedBy("a_lead"),
    prior: FAILED.has(index - 1) ? `a_tr_${index}` : undefined,
  };
}

const SEED: CaseSeed = {
  id: "case_demo_long",
  title: "The help center has no Portuguese version",
  state: "in_progress",
  day: DAY,
  opened: "08:02:00",
  updated: iso(DONE + 1),
  origin: source("Support inbox", [
    signal("SUPPORT-DEMO-80", "Help articles only in English", `${DAY}T07:50:00Z`),
  ]),
  main_path: ["origin", "triage", "lead", "translator"],
  steps: [
    {
      id: "triage",
      label: "Triage",
      agent: "triage",
      attempts: [
        {
          id: "a_triage",
          title: "Translate the help center",
          status: "completed",
          started_at: "08:02:00",
          ended_at: "08:16:00",
          asked: "Translate the help center.",
          returned: "There are 124 articles. Asked the Content Lead to split the work.",
          cause: collected(),
        },
      ],
    },
    {
      id: "lead",
      label: "Content Lead",
      agent: "content-lead",
      attempts: [
        {
          id: "a_lead",
          title: "Help center in Portuguese",
          status: "waiting",
          waiting_on: "child",
          started_at: "08:15:00",
          asked: "Translate the 124 help articles to Portuguese.",
          cause: askedBy("a_triage"),
        },
      ],
    },
    {
      id: "translator",
      label: "Translator",
      agent: "translator",
      chosen_attempt_id: "a_tr_128",
      attempts: Array.from({ length: 128 }, translation),
    },
    {
      id: "reviewer",
      label: "Translator",
      agent: "translator",
      role: "review",
      attached_to: "translator",
      attempts: Array.from({ length: 18 }, (_, index): AttemptSeed => ({
        id: `a_rev_${index + 1}`,
        title: `Review the articles of group ${index + 1}`,
        status: "completed",
        started_at: iso(24 + index * 22),
        ended_at: iso(33 + index * 22),
        asked: "Compare the translation with the original. Report lost links.",
        returned: "No lost links.",
        cause: askedBy("a_lead"),
      })),
    },
  ],
};

const FULL = buildCase(SEED);
export const EVENT_PAGE = 50;

/** Every event, for the pages that the first read leaves out. */
export const LONG_EVENTS = FULL.events;
export const LONG_PAGES: Record<string, Attempt[]> = attemptPages(SEED);
export const LONG_CASE: Case = {
  ...FULL,
  events: FULL.events.slice(0, EVENT_PAGE),
  events_total: FULL.events.length,
};
