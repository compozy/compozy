/** Flows 2, 3 and 4: the straight path, no fix needed, and a retry after a provider failure. */
import type { Case, CaseOutcome } from "../model";
import {
  askedBy,
  buildCase,
  collected,
  picked,
  pullRequest,
  signal,
  source,
  type AttemptSeed,
  type CaseSeed,
  type StepSeed,
} from "./build";

const heartbeat = (clock: string, end: string, returned: string): AttemptSeed => ({
  id: "a_checkin",
  title: `Heartbeat, ${clock.slice(0, 5)}`,
  status: "completed",
  started_at: clock,
  ended_at: end,
  returned,
  proposes: true,
  cause: collected(),
});

const agent = (id: string, label: string, attempts: AttemptSeed[]): StepSeed => ({
  id,
  label,
  agent: id,
  attempts,
});

const DIRECT: CaseSeed = {
  id: "case_demo_direct",
  title: "Product photos over 8 MB fail to upload",
  state: "delivered",
  day: "2026-12-18",
  opened: "13:40:00",
  updated: "14:58:20",
  closed: "14:58:20",
  origin: source("Storefront errors", [
    signal(
      "STOREFRONT-DEMO-38",
      "PayloadTooLargeError: request entity too large",
      "2026-12-18T13:31:00Z"
    ),
  ]),
  main_path: ["origin", "triage", "investigator", "orchestrator", "implementer", "outcome"],
  outcome: pullRequest(311, "open", "2026-12-18T14:58:20Z", "a_implementer"),
  steps: [
    agent("triage", "Triage", [
      {
        id: "a_triage",
        title: "Look into the photo upload failure",
        status: "completed",
        started_at: "13:40:00",
        ended_at: "13:58:05",
        asked: "Look into the photo upload failure.",
        returned: "The limit is in one place. Asked the Orchestrator for a small fix.",
        cause: collected(),
      },
    ]),
    agent("investigator", "Investigator", [
      {
        id: "a_investigator",
        title: "Where does the 8 MB limit come from?",
        status: "completed",
        started_at: "13:41:30",
        ended_at: "13:56:10",
        asked: "Find where the 8 MB limit comes from and whether it is intended.",
        returned: "The upload route still has the old default limit. The store allows 25 MB.",
        cause: askedBy("a_triage"),
      },
    ]),
    agent("orchestrator", "Orchestrator", [
      {
        id: "a_orchestrator",
        title: "Raise the photo upload limit",
        status: "completed",
        started_at: "13:57:20",
        ended_at: "14:52:40",
        asked: "Raise the photo upload limit to the store limit of 25 MB.",
        returned: "The change is ready in pull request #311.",
        cause: askedBy("a_triage"),
      },
    ]),
    agent("implementer", "Implementer", [
      {
        id: "a_implementer",
        title: "Read the upload limit from the store settings",
        status: "completed",
        started_at: "13:59:10",
        ended_at: "14:49:00",
        asked: "Read the limit from the store settings. Add a test at 24 MB and at 26 MB.",
        returned: "Changed 1 file and added 2 tests. All checks pass.",
        cause: askedBy("a_orchestrator"),
      },
    ]),
  ],
};

/** Flow 2. Nothing went wrong, so the header has no "On the way". */
export const DIRECT_CASE: Case = buildCase(DIRECT);

/** The same signal repeats while the pull request is open. This is not a regression (BR-04). */
export const SEEN_AGAIN_CASE: Case = buildCase({
  ...DIRECT,
  id: "case_demo_seen_again",
  updated: "19:12:00",
  sightings: ["15:41:00", "16:52:00", "18:03:00", "19:12:00"],
});

const FIRST_SIGHTING = Date.parse("2026-12-18T15:10:00Z");

/** The signal clears and returns about every 15 minutes, so its run passes the first page. */
export const NOISY_CASE: Case = buildCase({
  ...DIRECT,
  id: "case_demo_noisy",
  updated: "2026-12-19T02:55:00Z",
  sightings: Array.from({ length: 48 }, (_, index) =>
    new Date(FIRST_SIGHTING + index * 15 * 60_000).toISOString()
  ),
  messages: [
    { at: "14:12:00", attempt_id: "a_implementer", text: "Keep the old limit for the admin." },
    { at: "14:15:00", attempt_id: "a_implementer", text: "The store limit is in megabytes." },
    { at: "14:21:00", attempt_id: "a_implementer", text: "Use the same limit in the preview." },
  ],
});
/** Two signals under one explicit key. The second one appears later, and then both return. */
export const NOISY_SIGNALS_CASE: Case = buildCase({
  ...DIRECT,
  id: "case_demo_noisy_signals",
  updated: "19:10:00",
  origin: source("Storefront errors", [
    ...DIRECT.origin.signals,
    signal(
      "STOREFRONT-DEMO-39",
      "Photo preview stays empty after an upload",
      "2026-12-18T15:10:00Z"
    ),
  ]),
  sightings: [
    { at: "15:10:00", key: "STOREFRONT-DEMO-39" },
    { at: "15:40:00", key: "STOREFRONT-DEMO-38" },
    { at: "16:10:00", key: "STOREFRONT-DEMO-39" },
    { at: "16:40:00", key: "STOREFRONT-DEMO-38" },
    { at: "17:10:00", key: "STOREFRONT-DEMO-39" },
    { at: "19:10:00", key: "STOREFRONT-DEMO-38" },
  ],
  extra: { case_key: "photo-upload", key_evidence: "explicit" },
});

/** The forge did not answer, so the pull request proves nothing. It stays visible (BR-01). */
export const PR_UNKNOWN_CASE: Case = buildCase({
  ...DIRECT,
  id: "case_demo_pr_unknown",
  state: "settled",
  outcome: pullRequest(311, "unknown", "2026-12-18T14:58:20Z", "a_implementer"),
});

export const NOISY_FIRST_PAGE: Case = {
  ...NOISY_CASE,
  events: NOISY_CASE.events.slice(0, 50),
  events_total: NOISY_CASE.events.length,
};

const NO_FIX: CaseSeed = {
  id: "case_demo_no_fix",
  title: "Search returns no results for 3 minutes",
  state: "settled",
  day: "2026-12-19",
  opened: "06:20:00",
  updated: "06:44:30",
  closed: "06:44:30",
  origin: source("Platform alarms", [
    signal("search-empty-results", "Search: empty result rate at 100%", "2026-12-19T06:14:00Z"),
  ]),
  main_path: ["origin", "triage", "investigator"],
  steps: [
    agent("triage", "Triage", [
      heartbeat("06:20:00", "06:21:10", "1 new signal. Proposed: look into the empty results."),
      {
        id: "a_triage",
        title: "Look into the empty search results",
        status: "completed",
        started_at: "06:22:00",
        ended_at: "06:44:30",
        asked: "Look into the empty search results.",
        returned: "Search is back to normal. Nothing else to do.",
        cause: picked("a_checkin"),
      },
    ]),
    agent("investigator", "Investigator", [
      {
        id: "a_investigator",
        title: "Why was search empty at 06:14?",
        status: "completed",
        started_at: "06:23:05",
        ended_at: "06:43:12",
        asked: "Find out why search was empty and whether a change is needed.",
        returned:
          "No fix needed. The index was rebuilt on schedule, and search was empty until it ended.",
        cause: askedBy("a_triage"),
      },
    ]),
  ],
};

/** The reply says "no fix needed", and nobody stated it: the case ends without a result. */
export const NO_FIX_UNSTATED_CASE: Case = buildCase({ ...NO_FIX, id: "case_demo_no_fix_unstated" });

const NO_ACTION: CaseOutcome = {
  kind: "no_action",
  strength: 1,
  at: "2026-12-19T06:43:12Z",
  attempt_id: "a_investigator",
  stated_by: "agent",
  evidence: "recorded",
};

/** Flow 3: the Investigator states the result. */
export const NO_FIX_CASE: Case = buildCase({
  ...NO_FIX,
  state: "no_action",
  main_path: [...NO_FIX.main_path, "outcome"],
  outcome: NO_ACTION,
});

/** Flow 4: no provider capacity, then the same request under another key. */
export const RETRY_CASE: Case = buildCase({
  id: "case_demo_retry",
  title: "Order export leaves out cancelled orders",
  state: "delivered",
  day: "2026-12-20",
  opened: "10:05:00",
  updated: "12:31:00",
  closed: "12:31:00",
  origin: source("Support inbox", [
    signal("SUPPORT-DEMO-77", "Cancelled orders are missing in the export", "2026-12-20T09:58:00Z"),
  ]),
  main_path: ["origin", "triage", "orchestrator", "implementer", "outcome"],
  outcome: pullRequest(315, "merged", "2026-12-20T12:31:00Z", "a_implementer_2"),
  steps: [
    agent("triage", "Triage", [
      heartbeat("10:05:00", "10:06:12", "1 new signal. Proposed: fix the order export."),
      {
        id: "a_triage",
        title: "Fix the order export",
        status: "completed",
        started_at: "10:08:00",
        ended_at: "10:14:30",
        asked: "Fix the order export.",
        returned: "The cause is in the report. Asked the Orchestrator for the fix.",
        cause: picked("a_checkin"),
      },
    ]),
    agent("orchestrator", "Orchestrator", [
      {
        id: "a_orchestrator",
        title: "Include cancelled orders in the export",
        status: "completed",
        started_at: "10:14:00",
        ended_at: "12:22:10",
        asked: "Include cancelled orders in the export, with their status.",
        returned: "The change is ready in pull request #315.",
        cause: askedBy("a_triage"),
      },
    ]),
    agent("implementer", "Implementer", [
      {
        id: "a_implementer_1",
        idempotency_key: "support-demo-77",
        title: "Order export with cancelled orders",
        status: "failed",
        started_at: "10:16:20",
        ended_at: "10:17:05",
        asked: "Add cancelled orders to the export. Keep the column order.",
        error: { detail: "The model provider had no capacity. The session ended before any work." },
        cause: askedBy("a_orchestrator"),
      },
      {
        id: "a_implementer_2",
        idempotency_key: "support-demo-77-retry-capacity",
        title: "Order export with cancelled orders",
        status: "completed",
        started_at: "11:02:40",
        ended_at: "12:19:30",
        asked: "Add cancelled orders to the export. Keep the column order.",
        returned: "Cancelled orders are in the export with a status column at the end.",
        cause: askedBy("a_orchestrator"),
      },
    ]),
  ],
});
