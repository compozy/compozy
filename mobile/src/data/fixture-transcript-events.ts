import {
  agentMessage,
  agentTurn,
  done,
  editPart,
  fixtureTime,
  fixtureTranscript,
  running,
  textPart,
  thoughtPart,
  toolPart,
  userMessage,
} from "./fixture-transcript-parts";
import type { TranscriptMessage, TranscriptMessagePart } from "./sessions";

function eventPart(data: Record<string, unknown>): TranscriptMessagePart {
  return { type: "data-compozy-event", data };
}

function markerPart(
  kind: string,
  summary: string,
  at: string,
  evidence: Record<string, unknown> = {}
): TranscriptMessagePart {
  return eventPart({
    type: "transcript_marker.created",
    timestamp: at,
    marker: { kind: `transcript_marker.${kind}`, summary, occurred_at: at, evidence },
  });
}

/** The user steered a turn twice. The first steer waited, and the second one replaced it. */
export const fixtureSteeredTranscript = fixtureTranscript([
  userMessage("msg_steer_1", "Move the webhook partners to the new signature.", [], {
    timestamp: fixtureTime(0),
  }),
  agentTurn("msg_steer_2", {
    startedAt: fixtureTime(0, 3),
    parts: [
      toolPart("tool_steer_1", "Grep", "search", { pattern: "webhook_v1" }, done("11 files")),
      markerPart("prompt_superseded", "Superseded", fixtureTime(1), { message_id: "msg_steer_3" }),
      markerPart("prompt_steered", "Steered", fixtureTime(1, 20), {
        message_id: "msg_steer_4",
        steer_delivery: "injected",
      }),
    ],
  }),
  userMessage("msg_steer_3", "Start with Mexico.", [], { timestamp: fixtureTime(1) }),
  userMessage("msg_steer_4", "Start with Mexico, and leave Norte Pagos for last.", [], {
    timestamp: fixtureTime(1, 20),
  }),
  agentMessage(
    "msg_steer_5",
    [textPart("I start with the five small partners in Mexico. Norte Pagos goes last.")],
    { turn_id: "turn_msg_steer_2" }
  ),
]);

/** The user stopped the turn. Its work stays in view. */
export const fixtureStoppedTranscript = fixtureTranscript([
  userMessage("msg_stop_1", "Reindex the settlement archive.", [], { timestamp: fixtureTime(0) }),
  agentTurn("msg_stop_2", {
    startedAt: fixtureTime(0, 2),
    parts: [
      textPart("I reindex one month at a time, so the reads continue."),
      toolPart(
        "tool_stop_1",
        "Bash",
        "execute",
        { command: "go run ./cmd/reindex --month 2026-11" },
        done("November done\n")
      ),
      toolPart(
        "tool_stop_2",
        "Bash",
        "execute",
        { command: "go run ./cmd/reindex --month 2026-12" },
        { state: "interrupted" }
      ),
      markerPart("prompt_cancel", "Canceled", fixtureTime(1, 14)),
    ],
  }),
]);

const compaction = (id: string, status: string, more: object = {}): TranscriptMessage =>
  agentMessage(id, [
    {
      type: "data-compozy-compaction",
      data: {
        kind: "compaction",
        compaction_id: id,
        status,
        started_at: fixtureTime(5),
        ...more,
      },
    },
  ]);

const COMPACTION_SUMMARY = `**Goal:** keep early refunds until their capture arrives.

- The table \`pending_events\` exists.
- The importer writes to it.
- The alert is still open.`;

/** The context was compacted, one compaction failed, and another one runs now. */
export const fixtureCompactionTranscript = fixtureTranscript([
  userMessage("msg_compact_1", "Continue with the alert."),
  compaction("cmp_1", "completed", { summary: COMPACTION_SUMMARY, ended_at: fixtureTime(6) }),
  agentMessage("msg_compact_2", [textPart("I continue with the alert.")]),
  compaction("cmp_2", "failed", { error: "the agent did not answer" }),
  compaction("cmp_3", "in_progress"),
]);

/** The session came from another computer, and the first message after it carries the facts. */
export const fixtureMovedTranscript = fixtureTranscript([
  userMessage("msg_move_1", "Leave the branch ready for the server."),
  agentMessage("msg_move_2", [
    textPart("The branch is ready. Every test passes."),
    markerPart(
      "session_moved",
      "Session moved · Studio MacBook Pro → Build server",
      fixtureTime(12)
    ),
  ]),
  userMessage(
    "msg_move_3",
    `<compozy-environment-change>
This session moved from Studio MacBook Pro to Build server.
The checkout is now at /srv/platform.
</compozy-environment-change>

Run the full suite here.`,
    [],
    { timestamp: fixtureTime(13) }
  ),
]);

const LONG_BRIEF = `Work on the early refunds in three steps.

1. Read \`internal/partners/import.go\` and list every place that drops an event.
2. Keep each dropped event in \`pending_events\`.
3. Add a test for an event that arrives before its capture.

Reply with the commit and the test IDs.`;

const synthetic = (id: string, facts: Record<string, unknown>) =>
  userMessage(id, "Context for the agent.", [], { synthetic: facts });

/** Messages of other sessions, of an automation, and of a monitor. */
export const fixtureSessionMessagesTranscript = fixtureTranscript([
  userMessage("msg_peer_1", LONG_BRIEF, [], {
    timestamp: fixtureTime(0),
    origin: {
      kind: "session",
      session_id: "ses_conductor",
      agent_name: "conductor",
      title_at_send: "Early refunds",
      notify_on_complete: true,
    },
  }),
  agentTurn("msg_peer_2", {
    startedAt: fixtureTime(0, 3),
    endedAt: fixtureTime(3, 40),
    parts: [
      textPart("I found four places. I ask the checker about the captures."),
      toolPart(
        "tool_peer_1",
        "compozy__session_prompt",
        "other",
        { session_id: "ses_checker", message: "Which captures arrive after their refund?" },
        done("sent")
      ),
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "tool_peer_1",
          target_session_id: "ses_checker",
          state: "sent",
          reply_watch_id: "watch_1",
        },
      },
      toolPart(
        "tool_peer_2",
        "compozy__session_prompt",
        "other",
        { session_id: "ses_docs", message: "Update the partner guide." },
        done("sent")
      ),
      {
        type: "data-compozy-session-message",
        data: {
          tool_call_id: "tool_peer_2",
          target_session_id: "ses_docs",
          state: "sent",
          reply_watch_id: "watch_2",
        },
      },
    ],
  }),
  synthetic("msg_peer_3", {
    kind: "session_reply",
    reason: "completed",
    wake_event_id: "watch_1",
    child_session_id: "ses_checker",
    child_agent_name: "checker",
    summary: "57 captures arrive late. 41 of them belong to **Norte Pagos**.",
  }),
  synthetic("msg_peer_4", {
    kind: "monitor",
    reason: "monitor_exit",
    summary: "go test ./internal/partners",
  }),
  userMessage("msg_peer_5", "The nightly import finished with 0 lost events.", [], {
    origin: { kind: "extension", provenance: "extension:nightly-import" },
  }),
]);

const sentPart = (
  toolCallId: string,
  target: string,
  more: Record<string, unknown> = {}
): TranscriptMessagePart => ({
  type: "data-compozy-session-message",
  data: {
    tool_call_id: toolCallId,
    target_session_id: target,
    target_workspace_id: "ws_platform",
    state: "sent",
    ...more,
  },
});

const sendCall = (
  id: string,
  target: string,
  message: string,
  result: Partial<TranscriptMessagePart> = done("sent")
) => toolPart(id, "compozy__session_prompt", "other", { session_id: target, message }, result);

/** A session asks two always-on agents. One is paused, and one message does not leave. */
export const fixtureAgentTalkTranscript = fixtureTranscript([
  userMessage(
    "msg_talk_1",
    "Find out why the early refunds disappear. The ledger agent has the numbers.",
    [],
    { timestamp: fixtureTime(0) }
  ),
  agentTurn("msg_talk_2", {
    startedAt: fixtureTime(0, 4),
    endedAt: fixtureTime(1),
    parts: [
      textPart("I ask the ledger for the numbers, and I tell triage to hold the partner alerts."),
      sendCall(
        "tool_talk_1",
        "ses_ledger_guard",
        "How many captures arrived after their refund in the last seven days? Group them by partner."
      ),
      sentPart("tool_talk_1", "ses_ledger_guard", {
        message_id: "sent_talk_1",
        reply_watch_id: "watch_talk_1",
      }),
      sendCall("tool_talk_2", "ses_triage", "Hold the refund alerts until I confirm the fix."),
      sentPart("tool_talk_2", "ses_triage", {
        message_id: "sent_talk_2",
        reply_watch_id: "watch_talk_2",
        delivery: "held",
      }),
    ],
  }),
  synthetic("msg_talk_3", {
    kind: "session_reply",
    reason: "completed",
    wake_event_id: "watch_talk_1",
    child_session_id: "ses_ledger_guard",
    child_agent_name: "ledger",
    summary:
      "**57 captures** arrived late:\n\n| Partner | Late |\n| --- | --- |\n| Norte Pagos | 41 |\n| Kiosko MX | 12 |\n| Andes | 4 |",
  }),
  agentTurn("msg_talk_4", {
    startedAt: fixtureTime(3),
    endedAt: fixtureTime(6),
    parts: [
      textPart("57 captures arrived late, and 41 of them belong to one partner."),
      sendCall("tool_talk_3", "ses_conductor", "The cause is the order of the events.", {
        state: "output-error",
        errorText: "The session no longer exists.",
      }),
      sentPart("tool_talk_3", "ses_conductor", { state: "failed" }),
      sendCall(
        "tool_talk_4",
        "ses_ledger_guard",
        "Thanks. Watch Norte Pagos and tell me about each new late capture."
      ),
      sentPart("tool_talk_4", "ses_ledger_guard", { message_id: "sent_talk_4" }),
    ],
  }),
  userMessage("msg_talk_5", "One more late capture arrived from Norte Pagos at 14:08.", [], {
    timestamp: fixtureTime(8),
    message_id: "sent_ledger_1",
    origin: {
      kind: "session",
      session_id: "ses_ledger_guard",
      workspace_id: "ws_platform",
      agent_name: "ledger",
      title_at_send: "Ledger",
    },
  }),
  agentTurn("msg_talk_6", {
    startedAt: fixtureTime(8, 5),
    endedAt: fixtureTime(9),
    parts: [textPart("The importer drops a refund that comes before its capture. I have the fix.")],
  }),
]);

/** What the user decided and answered, and what the computer reported between the turns. */
export const fixtureReceiptsTranscript = fixtureTranscript([
  userMessage("msg_receipt_1", "Prepare the release.", [], { timestamp: fixtureTime(0) }),
  agentMessage("msg_receipt_2", [
    {
      type: "data-compozy-permission",
      data: {
        type: "permission",
        request_id: "perm_receipt_1",
        title: "Bash",
        action: "execute",
        decision: "reject-once",
        resolved_by: "operator",
        raw: { tool_input: { command: "git push --force origin main" } },
      },
    },
    eventPart({
      type: "clarify",
      raw: {
        status: "resolved",
        request: {
          request_id: "ask_receipt_1",
          question: "Which partners move to ledger v2 first?",
          choices: ["The three smallest partners", "One large partner"],
        },
        answer: { choice: 0, text: "" },
      },
    }),
    eventPart({
      type: "runtime_warning",
      text: "The usage limit of the provider is almost reached.",
    }),
    eventPart({
      type: "session.mcp_reloaded",
      raw: { outcome: "applied", added: ["github"], removed: [] },
    }),
    eventPart({
      type: "error",
      error: "Claude is not signed in.",
      provider_error: { code: "provider_auth_required" },
    }),
  ]),
]);

/** The report of an always-on agent. */
export const fixtureReportTranscript = fixtureTranscript([
  agentMessage("msg_report_1", [
    {
      type: "data-compozy-report",
      data: {
        report_id: "rep_1",
        instance_id: "inst_merge-gate",
        kind: "proposal",
        created_at: fixtureTime(0),
        payload: {
          summary: {
            title: "Morning check of the partners",
            body: "Two partners sent refunds before their captures. **No event was lost.**",
          },
          proposals: [
            {
              title: "Move Kiosko MX to the new webhook",
              body: "It is the last partner in Mexico on the old one.",
            },
            { title: "Close the alert of Dec 18" },
          ],
          picks: [{ proposal_index: 1, actor: "operator" }],
        },
      },
    },
  ]),
]);

const reportMessage = (id: string, kind: string, payload: Record<string, unknown>) =>
  agentMessage(id, [
    {
      type: "data-compozy-report",
      data: {
        report_id: id,
        instance_id: "inst_merge-gate",
        kind,
        created_at: fixtureTime(0),
        payload,
      },
    },
  ]);

/** The reports that the computer writes when a check-in does not go as usual. */
export const fixtureAgentEventsTranscript = fixtureTranscript([
  reportMessage("rep_event_1", "activity", { tool_calls: { writes_done: 2, writes_maybe: 1 } }),
  reportMessage("rep_event_2", "failure", { reason: "unattended" }),
  reportMessage("rep_event_3", "failure", {
    reason: "wake_lost",
    detail: "the CI checks of the release branch.",
  }),
  reportMessage("rep_event_4", "approval_expired", {
    tool: "Bash",
    action: "git push origin main",
  }),
  reportMessage("rep_event_5", "interrupted", { cause: "daemon_restart" }),
  reportMessage("rep_event_6", "rotated", {}),
]);

/** A long message of the user, and a thought that the agent has now. */
export const fixtureThinkingTranscript = fixtureTranscript([
  userMessage(
    "msg_think_1",
    `${LONG_BRIEF}\n\nBackground: the archive holds seven days. Each partner sends its events in its own order, and two of them send a refund before its capture. The importer reads the archive in order of arrival, so it drops those refunds without a trace. The partners see a wrong balance until the next full import, and the support team corrects each one by hand.`,
    [],
    { timestamp: fixtureTime(0) }
  ),
  agentTurn("msg_think_2", {
    startedAt: fixtureTime(0, 3),
    parts: [
      thoughtPart(
        "The importer returns `nil` when the capture is missing. **I need every caller first**, because one of them can depend on that answer."
      ),
    ],
  }),
]);

/** An edit that is longer than the first view of a diff. */
export const fixtureLongDiffTranscript = fixtureTranscript([
  agentTurn("msg_diff_1", {
    startedAt: fixtureTime(0),
    parts: [
      editPart(
        "tool_diff_1",
        "internal/store/migrations/generated/partner_event_archive_snapshot.sql",
        "",
        Array.from(
          { length: 120 },
          (_, index) =>
            `INSERT INTO partner_events (id, partner_id, kind) VALUES (${index + 1}, 'partner_${(index % 7) + 1}', 'refund');`
        ).join("\n")
      ),
      textPart("The snapshot is ready."),
      toolPart("tool_diff_2", "Read", "read", { file_path: "README.md" }, running),
    ],
  }),
]);
