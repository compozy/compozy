import { fixturePermission } from "./fixture-sessions";
import {
  agentMessage,
  agentTurn,
  done,
  editPart,
  fixtureTime,
  fixtureTranscript,
  running,
  subagentParts,
  textPart,
  thoughtPart,
  toolPart,
  userMessage,
  type FixtureEntry,
} from "./fixture-transcript-parts";
import type { TranscriptMessage, TranscriptMessagePart } from "./sessions";

export {
  agentMessage,
  fixtureTranscript,
  textPart,
  userMessage,
  type FixtureEntry,
} from "./fixture-transcript-parts";

const REPLAY_ANSWER = `The replay fails for **3 of 214** partners. All three send the refund event before the
capture event.

| Partner | Failed events | First failure |
| --- | --- | --- |
| Norte Pagos | 41 | Dec 18 |
| Kiosko MX | 12 | Dec 19 |
| Tienda Sur | 4 | Dec 19 |

The importer drops an event when its capture does not exist yet:

\`\`\`go
if capture == nil {
	return nil // The event is lost here.
}
\`\`\`

I recommend these changes:

1. Keep early refunds in \`pending_events\`.
2. Apply them when the capture arrives.
3. Send an alert when an event waits for more than 24 hours.`;

/** A finished turn: the question, some work, and the answer. */
const replayMessages: TranscriptMessage[] = [
  userMessage(
    "msg_replay_1",
    "Find out why the partner replay loses events. Look at the last 7 days.",
    [],
    { timestamp: fixtureTime(0) }
  ),
  agentTurn("msg_replay_2", {
    startedAt: fixtureTime(0, 4),
    endedAt: fixtureTime(2, 18),
    parts: [
      thoughtPart(
        "The replay reads the archive in order of arrival. If a partner sends events out of order, the importer can see a refund before its capture."
      ),
      textPart("I will compare the archive with the imported events."),
      toolPart(
        "tool_replay_1",
        "Grep",
        "search",
        { pattern: "importEvent\\(", path: "internal/partners" },
        done("internal/partners/replay.go:88\ninternal/partners/import.go:41")
      ),
      toolPart(
        "tool_replay_2",
        "Read",
        "read",
        { file_path: "internal/partners/import.go" },
        done("func importEvent(ctx context.Context, event Event) error {")
      ),
      toolPart(
        "tool_replay_3",
        "Bash",
        "execute",
        { command: "go run ./cmd/replay --since 7d --dry-run" },
        done("214 partners\n18,402 events\n57 events without a capture\n")
      ),
      textPart(REPLAY_ANSWER),
    ],
  }),
];

/** A finished answer: text, a table, code, and its work behind one line. */
export const fixtureReplayTranscript = fixtureTranscript(replayMessages);

const PLAN = [
  "Add the pending_events table",
  "Store early refunds",
  "Apply them when the capture arrives",
  "Add the alert",
];

function planPart(id: string, active: number): TranscriptMessagePart {
  return toolPart(
    id,
    "TodoWrite",
    "other",
    {
      todos: PLAN.map((content, index) => ({
        content,
        status: index < active ? "completed" : index === active ? "in_progress" : "pending",
      })),
    },
    done("ok")
  );
}

const MIGRATION = `CREATE TABLE pending_events (
  id          INTEGER PRIMARY KEY,
  partner_id  TEXT NOT NULL,
  capture_ref TEXT NOT NULL,
  payload     TEXT NOT NULL,
  received_at TEXT NOT NULL
);

CREATE INDEX pending_events_capture ON pending_events (partner_id, capture_ref);`;

const importEdit = (id: string) =>
  editPart(
    id,
    "internal/partners/import.go",
    `	capture, err := store.Capture(ctx, event.CaptureRef)
	if capture == nil {
		return nil
	}`,
    `	capture, err := store.Capture(ctx, event.CaptureRef)
	if err != nil {
		return fmt.Errorf("read capture: %w", err)
	}
	if capture == nil {
		return store.KeepPending(ctx, event)
	}`
  );

/** The same session with a turn in progress: a plan, edits, two agents, and a running command. */
export const fixtureWorkingTranscript = fixtureTranscript([
  ...replayMessages,
  userMessage("msg_replay_3", "Do it. Start with the table.", [], { timestamp: fixtureTime(6) }),
  agentTurn("msg_replay_4", {
    startedAt: fixtureTime(6, 3),
    parts: [
      planPart("tool_plan_1", 1),
      toolPart(
        "tool_replay_4",
        "Write",
        "edit",
        { file_path: "internal/store/migrations/0142_pending_events.sql", content: MIGRATION },
        done("Created the file.")
      ),
      toolPart(
        "tool_replay_5",
        "Bash",
        "execute",
        { command: "make migrate ENV=local" },
        done("0142_pending_events applied\n")
      ),
      textPart(
        "The table is ready and the migration is reversible. Now I store each early refund in `pending_events`."
      ),
      importEdit("tool_replay_6"),
      editPart(
        "tool_replay_7",
        "internal/partners/import_test.go",
        "",
        `func TestImportEarlyRefund(t *testing.T) {
	t.Run("Should keep a refund that arrives before its capture", func(t *testing.T) {
		store := newStore(t)
		require.NoError(t, importEvent(t.Context(), refund("cap_1")))
		require.Len(t, store.Pending(t), 1)
	})
}`
      ),
      ...subagentParts(
        "tool_replay_8",
        "Replay the Kiosko MX events",
        { name: "worker", model: "gpt-6.3 medium" },
        running
      ),
      ...subagentParts(
        "tool_replay_9",
        "Check early captures",
        { name: "checker", model: "Opus 5.6" },
        running
      ),
      toolPart(
        "tool_replay_10",
        "Bash",
        "execute",
        { command: "go test ./internal/partners/... -run TestImportEarlyRefund" },
        running
      ),
    ],
  }),
]);

const COMMAND_OUTPUT = Array.from(
  { length: 40 },
  (_, index) => `ok  	platform/internal/pkg${index + 1}	0.${100 + index * 7}s`
).join("\n");

/** Every kind and every state of a tool call. A text between two calls keeps them apart. */
export const fixtureToolsTranscript = fixtureTranscript([
  userMessage("msg_tools_1", "Check the storefront build and fix what is broken.", [], {
    timestamp: fixtureTime(10),
  }),
  agentTurn("msg_tools_2", {
    startedAt: fixtureTime(10, 2),
    parts: [
      toolPart(
        "tool_a",
        "Bash",
        "execute",
        { command: "go test ./..." },
        done(COMMAND_OUTPUT, { truncated: true })
      ),
      textPart("The Go tests pass. Now the storefront."),
      toolPart(
        "tool_b",
        "Bash",
        "execute",
        { command: "bun run build" },
        {
          state: "output-error",
          errorText: "The command failed with exit code 1.",
          output: {
            stderr: "src/checkout/form.tsx:41:9 Property 'total' does not exist.",
            exit_code: 1,
          },
        }
      ),
      textPart("One type error stops the build."),
      editPart(
        "tool_d",
        "src/checkout/form.tsx",
        `  const total = cart.total;
  return <Total value={total} />;`,
        `  const total = cart.amount.total;
  return <Total value={total} />;`
      ),
      textPart("The form read `cart.total`, but the field is `cart.amount.total`. I corrected it."),
      toolPart(
        "tool_c",
        "Read",
        "read",
        { file_path: "src/checkout/form.tsx" },
        done("export function CheckoutForm({ cart }: Props) {")
      ),
      toolPart(
        "tool_e",
        "WebFetch",
        "fetch",
        { url: "https://react.dev/reference/react/useActionState" },
        done("useActionState is a Hook that updates state from the result of a form action.")
      ),
      toolPart(
        "tool_f",
        "Task",
        "agent",
        { description: "Find other forms with the same problem" },
        done("Two more forms read cart.total.")
      ),
      {
        ...toolPart("tool_f1", "Grep", "search", { pattern: "cart.total" }, done("2 files")),
        parentToolCallId: "tool_f",
      },
      toolPart(
        "tool_g",
        "compozy__session_list",
        "other",
        { workspace: "storefront" },
        done("4 sessions")
      ),
      textPart("Two more forms have the same problem."),
      toolPart(
        "tool_i",
        "Bash",
        "execute",
        { command: "git push origin fix/checkout-total" },
        { state: "output-available", toolOutcome: "declined" }
      ),
      textPart("You did not allow the push, so I build first."),
      toolPart("tool_h", "Bash", "execute", { command: "bun run build" }, running),
    ],
  }),
]);

const TOTALS_ANSWER = `The report rounds each row, then adds the rows. The ledger adds first. I moved the rounding to the last step.

\`\`\`go
var sum decimal.Decimal
for _, row := range rows {
	sum = sum.Add(row.Amount)
}
return sum.Round(2)
\`\`\``;

/** A finished turn that changed files: the work behind one line, the answer, and the files. */
export const fixtureChangesTranscript = fixtureTranscript([
  userMessage("msg_spei_1", "Why are the SPEI totals off by a cent?", [], {
    timestamp: fixtureTime(20),
  }),
  agentTurn("msg_spei_2", {
    startedAt: fixtureTime(20, 2),
    endedAt: fixtureTime(24, 14),
    parts: [
      ...["go test ./report/...", "go run ./cmd/report --day 2026-12-19", "git diff --stat"].map(
        (command, index) =>
          toolPart(`tool_spei_${index}`, "Bash", "execute", { command }, done("ok"))
      ),
      toolPart(
        "tool_spei_read",
        "Read",
        "read",
        { file_path: "report/totals.go" },
        done("func Total(rows []Row) decimal.Decimal {")
      ),
      editPart(
        "tool_spei_edit_1",
        "report/totals.go",
        "	sum += round(row.Amount)\n	return sum",
        "	sum += row.Amount\n	return round(sum)"
      ),
      editPart(
        "tool_spei_edit_2",
        "report/totals_test.go",
        "",
        `func TestTotalRoundsOnce(t *testing.T) {
	rows := []Row{{Amount: "10.005"}, {Amount: "10.005"}}
	require.Equal(t, "20.01", Total(rows).String())
}`
      ),
      editPart(
        "tool_spei_edit_3",
        "docs/spei.md",
        "Each row is rounded to two digits.",
        "The total is rounded to two digits."
      ),
      textPart(TOTALS_ANSWER),
    ],
  }),
]);

/** A turn that failed at the provider. */
export const fixtureFailedTranscript = fixtureTranscript([
  userMessage("msg_failed_1", "Run the rollback drill for the canary.", [], {
    timestamp: fixtureTime(30),
  }),
  agentTurn("msg_failed_2", {
    startedAt: fixtureTime(30, 2),
    endedAt: fixtureTime(31, 14),
    parts: [
      textPart("I will move the canary back to the last stable release."),
      toolPart(
        "tool_failed_1",
        "Bash",
        "execute",
        { command: "./scripts/canary.sh rollback --percent 25" },
        done("Rollback started.")
      ),
      {
        type: "data-compozy-event",
        data: {
          type: "error",
          error: "The provider stopped the turn: the usage limit is reached.",
        },
      },
    ],
  }),
]);

/** A turn that waits on a permission request. The part has the exact command. */
export const fixturePermissionTranscript = fixtureTranscript([
  userMessage("msg_refund_1", "Ship the partial-refund fix for Mexico.", [], {
    timestamp: fixtureTime(40),
  }),
  agentMessage("msg_refund_2", [
    textPart("The fix is on the branch and its tests pass. I need to run the migration first."),
    {
      type: "data-compozy-permission",
      data: {
        type: "permission",
        request_id: fixturePermission.provider_request_id,
        turn_id: fixturePermission.turn_id,
        title: "Bash",
        action: "execute",
        raw: {
          tool_input: { command: "make migrate ENV=staging VERSION=0142_partial_refunds" },
          options: (fixturePermission.decisions ?? []).map(decision => ({ decision })),
        },
      },
    },
  ]),
]);

export const fixtureQuestionTranscript = fixtureTranscript([
  userMessage("msg_ledger_1", "Move the settlement reads to ledger v2."),
  agentMessage("msg_ledger_2", [
    textPart(
      "Both ledgers agree for the last 30 days. The reads can move partner by partner with the `ledger_v2_reads` flag."
    ),
  ]),
]);

/** An uploaded photo. `fixtureImageUri` holds its picture. */
export const fixtureAttachment = {
  id: "att_01JFCHART",
  name: "photo.jpg",
  width: 960,
  height: 640,
} as const;

export const fixtureImageTranscript = fixtureTranscript([
  userMessage("msg_image_1", "What happened at 14:00?", [fixtureAttachment], {
    timestamp: fixtureTime(0),
  }),
  agentMessage("msg_image_2", [
    textPart(
      "The error rate went from 0.2% to 6% at 14:02. The deploy of `payments-api` started at 14:01, so I compare the two releases first."
    ),
  ]),
]);

const LONG_TOPICS = [
  ["Which partners use the old webhook?", "Eleven partners use it. Six of them are in Mexico."],
  ["Can they move this week?", "Eight can move now. Three need a new signing key first."],
  ["Write the message for those three.", "The message is in `docs/partners/webhook-v2.md`."],
  ["How do we test the new signature?", "The sandbox signs each event with both keys for 14 days."],
] as const;

/** 200 messages, for scroll and for "Jump to latest". */
export const fixtureLongTranscript = fixtureTranscript(
  Array.from({ length: 100 }, (_, index) => {
    const [question, answer] = LONG_TOPICS[index % LONG_TOPICS.length]!;
    return [
      userMessage(`msg_long_${index}_q`, question),
      agentTurn(`msg_long_${index}_a`, {
        startedAt: fixtureTime(index),
        endedAt: fixtureTime(index, 20 + (index % 40)),
        parts: [
          toolPart(
            `tool_long_${index}`,
            "Grep",
            "search",
            { pattern: `webhook_v1 partner_${index + 1}` },
            done(`${(index % 5) + 1} files`)
          ),
          textPart(answer),
        ],
      }),
    ];
  }).flat()
);

/** Transcripts by session ID. A session without one starts empty. */
export const fixtureTranscriptsBySession: Readonly<Record<string, FixtureEntry[]>> = {
  ses_refund_migration: fixturePermissionTranscript,
  ses_ledger_v2: fixtureQuestionTranscript,
  ses_replay: fixtureWorkingTranscript,
  ses_checkout: fixtureToolsTranscript,
  ses_spei: fixtureChangesTranscript,
  ses_rollback: fixtureFailedTranscript,
  ses_images: fixtureImageTranscript,
  ses_retry: fixtureLongTranscript,
};
