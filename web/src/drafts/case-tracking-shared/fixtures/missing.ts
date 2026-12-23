/** Flow 12: a deleted session, a cleared journal, a denied step, and events that expired. */
import type { Case } from "../model";
import { after, askedBy, buildCase, noCaller, signal, source } from "./build";

const DAY = "2026-11-28";

export const MISSING_CASE: Case = buildCase({
  id: "case_demo_missing",
  title: "Stock count is negative after a return",
  state: "unknown",
  day: DAY,
  opened: "15:00:00",
  updated: "17:22:00",
  origin: source("Storefront errors", [
    signal("STOREFRONT-DEMO-19", "Stock count below zero for 3 products", `${DAY}T14:52:00Z`),
  ]),
  main_path: ["origin", "triage", "investigator", "orchestrator", "implementer"],
  steps: [
    {
      id: "triage",
      label: "Triage",
      agent: "triage",
      attempts: [
        {
          id: "a_triage",
          title: "Look into the negative stock",
          status: "completed",
          started_at: "15:00:00",
          ended_at: "15:18:00",
          cause: noCaller(),
        },
      ],
    },
    {
      id: "investigator",
      label: "Investigator",
      agent: "investigator",
      attempts: [
        {
          id: "a_investigator",
          session: null,
          title: "Why is the stock negative?",
          status: "unknown",
          started_at: "15:02:00",
          cause: { ...askedBy("a_triage"), evidence: "unknown", source_field: undefined },
        },
      ],
    },
    {
      id: "orchestrator",
      label: "Orchestrator",
      agent: "orchestrator",
      attempts: [
        {
          id: "a_orchestrator",
          title: "Correct the stock after a return",
          status: "completed",
          started_at: "15:44:00",
          ended_at: "17:20:00",
          asked: "Correct the stock after a return.",
          cause: noCaller(),
        },
      ],
    },
    {
      id: "implementer",
      label: "Implementer",
      agent: "implementer",
      attempts: [
        {
          id: "a_implementer_1",
          title: "Return updates the stock twice",
          status: "interrupted",
          // The daemon stored the interruption without its time.
          started_at: "15:50:00",
          asked: "Update the stock only once for each return.",
          cause: askedBy("a_orchestrator"),
        },
        {
          id: "a_implementer_2",
          title: "Return updates the stock once",
          status: "completed",
          started_at: "16:10:00",
          ended_at: "17:14:00",
          asked: "Update the stock only once for each return. Keep the history.",
          returned: "The return now updates the stock once.",
          cause: askedBy("a_orchestrator"),
          relation: after("a_implementer_1", "retry"),
        },
        {
          id: "a_implementer_denied",
          title: "",
          denied: true,
          status: "completed",
          started_at: "16:12:00",
          ended_at: "16:40:00",
          cause: askedBy("a_orchestrator"),
          relation: after("a_implementer_1", "separate"),
        },
      ],
      chosen_attempt_id: "a_implementer_2",
    },
    {
      id: "auditor",
      label: "Stock Auditor",
      agent: "stock-auditor",
      attempts: [
        {
          id: "a_auditor",
          title: "Count the products with negative stock",
          status: "completed",
          started_at: "17:00:00",
          ended_at: "17:09:00",
          returned: "3 products are still negative.",
          cause: noCaller(),
        },
      ],
    },
  ],
  extra: {
    path_kind: "last_tried",
    events_complete_from: `${DAY}T15:40:00Z`,
    gaps: [
      { id: "g_1", kind: "event_expired", at: `${DAY}T15:00:00Z` },
      { id: "g_2", kind: "session_deleted", between: ["a_triage", "a_investigator"] },
      { id: "g_3", kind: "link_missing", between: ["", "a_orchestrator"], at: `${DAY}T15:44:00Z` },
      { id: "g_4", kind: "journal_cleared", between: ["", "a_implementer_2"] },
      { id: "g_5", kind: "access_denied", between: ["", "a_implementer_denied"] },
      { id: "g_6", kind: "link_missing", between: ["", "a_auditor"], at: `${DAY}T17:00:00Z` },
    ],
  },
});
