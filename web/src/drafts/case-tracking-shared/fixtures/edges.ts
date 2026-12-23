/** States that no flow of the brief covers: a returned problem, the agent's own session, a denied origin. */
import type { Case } from "../model";
import { askedBy, buildCase, collected, picked, signal, source } from "./build";

/** The origin confirmed the fix on 3 December. The signal came back on 19 December (BR-04). */
export const CAME_BACK_CASE: Case = buildCase({
  id: "case_demo_came_back",
  title: "Order e-mails arrive hours late",
  state: "in_progress",
  day: "2026-12-19",
  opened: "2026-12-02T09:00:00Z",
  updated: "09:26:00",
  origin: source("Platform alarms", [
    signal("mail-queue-age", "Mail queue: oldest message is 3 h old", "2026-12-02T08:55:00Z", {
      last_seen_at: "2026-12-19T09:02:00Z",
    }),
  ]),
  main_path: ["origin", "triage", "investigator"],
  steps: [
    {
      id: "triage_1",
      label: "Triage",
      agent: "triage",
      period: 1,
      attempts: [
        {
          id: "a_triage_1",
          title: "Look into the late e-mails",
          status: "completed",
          started_at: "2026-12-02T09:00:00Z",
          ended_at: "2026-12-02T09:12:00Z",
          asked: "Look into the late e-mails.",
          returned: "One worker was down. Asked for a restart rule.",
          cause: collected(),
        },
      ],
    },
    {
      id: "implementer_1",
      label: "Implementer",
      agent: "implementer",
      period: 1,
      attempts: [
        {
          id: "a_implementer_1",
          title: "Restart the mail worker when it stops",
          status: "completed",
          started_at: "2026-12-02T09:11:00Z",
          ended_at: "2026-12-02T10:02:00Z",
          asked: "Restart the mail worker when it stops.",
          returned: "The worker restarts by itself after 30 seconds.",
          cause: askedBy("a_triage_1"),
        },
      ],
    },
    {
      id: "triage",
      label: "Triage",
      agent: "triage",
      attempts: [
        {
          id: "a_triage_2",
          title: "The late e-mails are back",
          status: "waiting",
          waiting_on: "child",
          started_at: "09:02:00",
          asked: "The late e-mails are back. Look into them again.",
          cause: collected(),
        },
      ],
    },
    {
      id: "investigator",
      label: "Investigator",
      agent: "investigator",
      attempts: [
        {
          id: "a_investigator_2",
          title: "Why is the mail queue slow again?",
          status: "running",
          started_at: "09:04:00",
          asked: "The worker is up this time. Find out why the queue is slow.",
          cause: askedBy("a_triage_2"),
        },
      ],
    },
  ],
  sightings: ["2026-12-02T10:20:00Z", "2026-12-02T10:50:00Z", "2026-12-02T11:30:00Z"],
  extra: {
    // These sightings came before the fix was confirmed, so they say nothing about this period.
    seen_again: undefined,
    periods: [
      {
        index: 1,
        started_at: "2026-12-02T09:00:00Z",
        ended_at: "2026-12-03T06:00:00Z",
        outcome_kind: "resolved",
      },
      { index: 2, started_at: "2026-12-19T09:02:00Z" },
    ],
  },
});

/** 58 of 73 sampled picks had no recorded delegation, so this is a normal end (BR-02, rule 8). */
export const OWN_SESSION_CASE: Case = buildCase({
  id: "case_demo_own_session",
  title: "Two products have the same barcode",
  state: "settled",
  day: "2026-12-21",
  opened: "16:00:00",
  updated: "16:21:00",
  closed: "16:21:00",
  origin: source("Support inbox", [
    signal("SUPPORT-DEMO-83", "Scanner shows the wrong product", "2026-12-21T15:48:00Z"),
  ]),
  main_path: ["origin", "triage"],
  steps: [
    {
      id: "triage",
      label: "Triage",
      agent: "triage",
      attempts: [
        {
          id: "a_checkin",
          title: "Heartbeat, 16:00",
          status: "completed",
          started_at: "16:00:00",
          ended_at: "16:01:05",
          returned: "1 new signal. Proposed: find the products with the same barcode.",
          proposes: true,
          cause: collected(),
        },
        {
          id: "a_triage",
          title: "Find the products with the same barcode",
          status: "completed",
          started_at: "16:03:00",
          ended_at: "16:21:00",
          asked: "Find the products with the same barcode.",
          returned:
            "Two products share a barcode. I wrote the correct one in the reply to support.",
          cause: picked("a_checkin"),
        },
      ],
    },
  ],
});

/** The reader can open the sessions but not the source: title, key and signals are withheld. */
export const ORIGIN_DENIED_CASE: Case = {
  ...OWN_SESSION_CASE,
  id: "case_demo_origin_denied",
  case_key: "",
  title: "",
  events: OWN_SESSION_CASE.events.map(({ signal_key: _key, ...event }) => event),
  origin: { kind: "heartbeat_source", source_id: "", label: "", accessible: false, signals: [] },
};
