import type { DayCard } from "@compozy/client-core/always-on";

import {
  dayReportMessage,
  fixtureDayCard,
  fixtureDayCards,
  fixtureDayReportsTranscript,
  fixtureQuietDayCard,
} from "@/data/fixture-day-cards";
import {
  fixtureAgentEventsTranscript,
  fixtureCompactionTranscript,
  fixtureMovedTranscript,
  fixtureReceiptsTranscript,
  fixtureReportTranscript,
  fixtureSessionMessagesTranscript,
  fixtureSteeredTranscript,
  fixtureStoppedTranscript,
} from "@/data/fixture-transcript-events";
import {
  agentMessage,
  fixtureChangesTranscript,
  fixtureTranscript,
  fixtureWorkingTranscript,
  textPart,
  userMessage,
} from "@/data/fixture-transcripts";
import type { TranscriptMessagePart } from "@/data/sessions";

import { dayCardNeeds, NO_DAY_CARDS, type DayCards } from "../day-cards";
import { permissionReceipt } from "../receipt-model";
import { transcriptRows } from "../transcript-model";
import { isLiveRow, newsKeys, unreadCount, type TranscriptRow } from "../transcript-rows";

const event = (data: Record<string, unknown>): TranscriptMessagePart => ({
  type: "data-compozy-event",
  data,
});

const todo = (id: string, first: string, second: string): TranscriptMessagePart => ({
  type: "dynamic-tool",
  toolCallId: id,
  toolName: "TodoWrite",
  input: {
    todos: [
      { content: "Add the table", status: first },
      { content: "Add the alert", status: second },
    ],
  },
});

const command = (id: string, parentToolCallId?: string): TranscriptMessagePart => ({
  type: "dynamic-tool",
  toolCallId: id,
  toolName: "Bash",
  toolKind: "execute",
  input: { command: "make build" },
  parentToolCallId,
});

const kindsOf = (rows: readonly TranscriptRow[]) => rows.map(({ kind }) => kind);

/** The rows of one kind, with the fields of that kind. */
function only<Kind extends TranscriptRow["kind"]>(rows: readonly TranscriptRow[], kind: Kind) {
  return rows.filter((row): row is Extract<TranscriptRow, { kind: Kind }> => row.kind === kind);
}

function rowsOf(parts: TranscriptMessagePart[], computerName?: string) {
  return transcriptRows(
    fixtureTranscript([agentMessage("msg_1", parts)]),
    false,
    "en",
    computerName
  );
}

describe("transcriptRows", () => {
  it("shows one plan with the newest state of its steps while the turn runs", () => {
    const rows = transcriptRows(
      fixtureTranscript([
        agentMessage("msg_1", [
          todo("tool_1", "in_progress", "pending"),
          textPart("The table is ready."),
          todo("tool_2", "completed", "in_progress"),
        ]),
      ]),
      true,
      "en"
    );

    expect(kindsOf(rows)).toEqual(["plan", "text"]);
    expect(rows[0]).toMatchObject({
      steps: [
        { text: "Add the table", state: "done" },
        { text: "Add the alert", state: "active" },
      ],
    });
  });

  it("keeps the calls of a subagent behind the call that started it", () => {
    const rows = rowsOf([command("tool_1"), command("tool_2", "tool_1")]);

    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({
      kind: "tool",
      tool: { id: "tool_1", children: [expect.objectContaining({ id: "tool_2" })] },
    });
  });

  it("hides a message that CompozyOS wrote to wake the agent", () => {
    const wake = userMessage("msg_2", "A worker finished.");
    const rows = transcriptRows(
      fixtureTranscript([
        userMessage("msg_1", "Start two workers."),
        { ...wake, metadata: { synthetic: { kind: "subagent_result" } } },
      ]),
      false,
      "en"
    );

    expect(rows).toHaveLength(1);
    expect(rows[0]).toMatchObject({ kind: "user", text: "Start two workers." });
  });

  it("tells the operator why a queued message did not reach the provider", () => {
    const marker = {
      kind: "transcript_marker.prompt_dropped",
      summary: "Queued input failed before dispatch.",
      evidence: {
        queue_status: "failed",
        authored_text: "Confira os totais",
        failure_code: "provider_unavailable",
      },
    };
    const parts = [event({ type: "marker", marker })];
    const rows = transcriptRows(fixtureTranscript([agentMessage("msg_1", parts)]), false, "pt-BR");
    expect(rows).toEqual([
      expect.objectContaining({
        kind: "notice",
        tone: "warning",
        text: "Mensagem da fila não enviada. O provedor não iniciou. Confira os totais",
      }),
    ]);
    expect(
      rowsOf([
        event({ type: "marker", marker: { ...marker, evidence: { queue_status: "failed" } } }),
      ])
    ).toEqual([]);
  });

  it.each(["transcript_marker.prompt_cancel", "transcript_marker.prompt_interrupted"])(
    "says that the turn stopped for %s (US-015.AC-1)",
    kind => {
      const rows = rowsOf([event({ type: "marker", marker: { kind, summary: "Canceled" } })]);

      expect(rows).toEqual([
        expect.objectContaining({ kind: "turn-end", text: "You stopped this response" }),
      ]);
    }
  );

  it.each([
    ["user_requested", "You stopped after 7s"],
    ["spawn_ttl_expired", "Stopped after 7s"],
    ["quota_wait", undefined],
  ])("names the user only for a stop of the user (%s)", (cause, text) => {
    const receipt = event({
      type: "session.turn_quiesced",
      turn_id: "msg_1",
      timestamp: "2026-12-12T12:00:07Z",
      raw: { scope: "turn", turn_id: "msg_1", verified: true, stop_cause: cause },
    });
    const start = event({ type: "usage", turn_id: "msg_1", timestamp: "2026-12-12T12:00:00Z" });

    expect(only(rowsOf([start, receipt]), "turn-end")[0]?.text).toBe(text);
  });

  it("warns in the language of the reader that the CompozyOS tools did not load", () => {
    const kind = "transcript_marker.tools_unavailable";
    const parts = [event({ type: "marker", marker: { kind, summary: "Tools unavailable." } })];
    const rows = transcriptRows(fixtureTranscript([agentMessage("msg_1", parts)]), false, "pt-BR");

    expect(rows).toEqual([
      expect.objectContaining({
        tone: "warning",
        text: "As ferramentas do CompozyOS não carregaram. O agente trabalha sem elas até a sua próxima mensagem.",
      }),
    ]);
  });

  it("says where to sign in when the provider needs it (US-016.EC-2)", () => {
    const parts = [
      event({
        type: "error",
        error: "Claude is not signed in.",
        provider_error: { code: "provider_auth_required" },
      }),
    ];

    expect(rowsOf(parts, "Mac Studio")).toEqual([
      expect.objectContaining({
        tone: "error",
        text: "Claude is not signed in.\nSign in on Mac Studio.",
      }),
    ]);
  });

  it("shows the cause of a provider failure without its JSON and its metadata", () => {
    const parts = [
      event({
        type: "error",
        failure: {
          kind: "prompt_failure",
          summary:
            '{"code":-32603,"message":"Internal error","data":{"details":"Selected model is at capacity"}}; provider_failure_kind=transient; next_action=retry',
        },
      }),
    ];

    expect(rowsOf(parts, "Mac Studio")).toEqual([
      expect.objectContaining({ tone: "error", text: "Selected model is at capacity" }),
    ]);
  });

  it("puts the work of a finished turn behind one line and keeps its answer and files", () => {
    const rows = transcriptRows(fixtureChangesTranscript, false, "en");

    expect(kindsOf(rows)).toEqual(["user", "fold", "text", "changes", "actions"]);
    expect(only(rows, "fold")[0]?.label).toBe(
      "Worked for 4m 12s · Ran 3 commands · Edited 3 files · Read totals.go"
    );
    expect(only(transcriptRows(fixtureChangesTranscript, false, "pt-BR"), "fold")[0]).toMatchObject(
      {
        // The key keeps an open line open when the language changes.
        key: only(rows, "fold")[0]?.key,
        label: "Trabalhou por 4min 12s · Executou 3 comandos · Editou 3 arquivos · Leu totals.go",
      }
    );
    expect(only(rows, "changes")[0]?.files).toEqual([
      { path: "report/totals.go", additions: 2, deletions: 2 },
      { path: "report/totals_test.go", additions: 4, deletions: 0 },
      { path: "docs/spei.md", additions: 1, deletions: 1 },
    ]);
  });

  it("counts the lines of a new file, and gives no size for an edit that does not say it", () => {
    const edit = (id: string, input: Record<string, unknown>): TranscriptMessagePart => ({
      type: "dynamic-tool",
      toolCallId: id,
      toolName: "Write",
      toolKind: "edit",
      state: "output-available",
      output: { stdout: "ok" },
      input,
    });
    const rows = rowsOf([
      edit("tool_1", { file_path: "a.sql", content: "one\ntwo" }),
      edit("tool_2", { file_path: "b.sql", changes: 3 }),
      textPart("Done."),
    ]);

    expect(only(rows, "changes")[0]?.files).toEqual([
      { path: "a.sql", additions: 2, deletions: 0 },
      { path: "b.sql", additions: 0, deletions: 0, partial: true },
    ]);
  });

  it("keeps the work of a running turn open, with the call that runs last", () => {
    const rows = transcriptRows(fixtureWorkingTranscript, true, "en");
    const running = rows.slice(rows.findLastIndex(({ kind }) => kind === "user"));

    expect(only(running, "fold")).toEqual([]);
    expect(only(running, "subagents")[0]).toMatchObject({ label: "2 agents running", live: true });
    expect(running.at(-1)).toMatchObject({ kind: "tool", tool: { state: "running" } });
    expect(isLiveRow(running.at(-1)!)).toBe(true);
  });

  it("says how long a stopped turn ran and which call did not end", () => {
    const rows = transcriptRows(fixtureStoppedTranscript, false, "en");

    expect(only(rows, "work")[0]?.label).toBe("Ran 2 commands · 1 stopped");
    expect(only(rows, "turn-end")[0]?.text).toBe("You stopped after 1m 12s");
  });

  it("puts the fate of a steer below its own message, and not in the turn", () => {
    const rows = transcriptRows(fixtureSteeredTranscript, false, "en");

    expect(only(rows, "user").map(({ steer }) => steer && [steer.kind, steer.superseded])).toEqual([
      null,
      ["steer", true],
      ["steer", false],
    ]);
    expect(only(rows, "notice")).toEqual([]);
  });

  it("keeps the message that opened the session, and puts the other agent messages behind a mark", () => {
    const rows = transcriptRows(fixtureSessionMessagesTranscript, false, "en");

    expect(only(rows, "session-message").map(({ direction, facts }) => [direction, facts])).toEqual(
      [
        ["received", ["Reply requested"]],
        ["automated", ["nightly-import"]],
      ]
    );
    expect(
      only(rows, "mark").map(({ summary }) => [
        summary.total,
        summary.visibleFaces.map(({ peer, count }) => [peer.sessionId, count]),
      ])
    ).toEqual([
      [
        3,
        [
          ["ses_checker", 2],
          ["ses_docs", 1],
        ],
      ],
    ]);
    // The wake of a monitor speaks to the user, so it stays outside of the mark.
    expect(only(rows, "divider")[0]?.text).toContain("go test ./internal/partners");
  });

  it("does not join the same session ID on two computers into one face", () => {
    const from = (id: string, computer: string) =>
      userMessage(id, `Update ${id}`, [], {
        origin: { kind: "session", session_id: "ses_same", computer_id: computer },
      });
    const entries = fixtureTranscript([
      from("msg_1", "cmp_b"),
      from("msg_2", "cmp_b"),
      from("msg_3", "cmp_c"),
    ]);
    const faces = (atStart: boolean) =>
      only(transcriptRows(entries, false, "en", "Studio", atStart), "mark").map(({ summary }) =>
        summary.visibleFaces.map(({ peer, count }) => [peer.computerId, count])
      );

    expect(faces(true)).toEqual([
      [
        ["cmp_b", 1],
        ["cmp_c", 1],
      ],
    ]);
    // The phone cannot tell yet which message opened the session.
    expect(faces(false)).toEqual([
      [
        ["cmp_b", 2],
        ["cmp_c", 1],
      ],
    ]);
  });

  it("keeps the facts of a move out of the words of the user", () => {
    const rows = transcriptRows(fixtureMovedTranscript, false, "en");

    expect(only(rows, "divider")[0]?.text).toBe(
      "Session moved · Studio MacBook Pro → Build server"
    );
    expect(only(rows, "user").at(-1)?.text).toBe("Run the full suite here.");
  });

  it("reports the check of a finished turn only when it asks something of the user", () => {
    const check = (state: string, locale: "en" | "pt-BR" = "en") =>
      only(
        transcriptRows(
          fixtureTranscript([
            agentMessage("msg_1", [
              {
                type: "data-compozy-report",
                data: {
                  report_id: "rep_1",
                  payload: {
                    reason: "delivery_check",
                    delivery_state: state,
                    detail: `Delivery state: ${state}.`,
                  },
                },
              },
            ]),
          ]),
          false,
          locale
        ),
        "report"
      ).map(({ title }) => title);

    expect(["done", "waiting", "unchecked"].flatMap(state => check(state))).toEqual([]);
    expect(check("needs_you")).toEqual(["The agent needs you"]);
    expect(check("blocked", "pt-BR")).toEqual(["O agente não conseguiu concluir esta solicitação"]);
  });

  it("says in words what stopped an always-on agent, and what the user chose", () => {
    const rows = (locale: "en" | "pt-BR") =>
      only(transcriptRows(fixtureAgentEventsTranscript, false, locale), "report");

    expect(rows("en").map(({ title }) => title)).toEqual([
      "The check-in made 2 changes",
      "Paused until you're back",
      "A wake-up didn't arrive",
      "Didn't run",
      "An agent's work stopped",
      "I started a new conversation",
    ]);
    // A code of the computer is not a sentence for the user.
    for (const locale of ["en", "pt-BR"] as const) {
      const words = rows(locale).flatMap(({ title, text }) => [title, text]);
      expect(words.join(" ")).not.toMatch(/wake_lost|unattended|daemon_restart/u);
    }
    const [report] = only(transcriptRows(fixtureReportTranscript, false, "en"), "report");
    expect(report?.proposals.map(({ note }) => note)).toEqual([null, "You picked"]);
  });

  it("changes the line of a compaction in place of a new turn", () => {
    const rows = only(transcriptRows(fixtureCompactionTranscript, false, "en"), "divider");

    expect(rows.map(({ tone, busy }) => [tone, busy])).toEqual([
      ["default", false],
      ["error", false],
      ["default", true],
    ]);
    expect(rows[0]?.detail).toContain("keep early refunds");
  });

  it("keeps what the user refused and answered", () => {
    const rows = transcriptRows(fixtureReceiptsTranscript, false, "en");

    expect(only(rows, "receipt")[0]).toMatchObject({
      allowed: false,
      text: expect.stringContaining("Not allowed by you"),
    });
    expect(only(rows, "answer")[0]?.items).toEqual([
      expect.objectContaining({ answer: "The three smallest partners" }),
    ]);
  });

  it("keeps the arguments of a refused command", () => {
    const data = {
      type: "permission",
      request_id: "perm_args",
      title: "compozy__terminal_exec",
      resource: "compozy__terminal_exec",
      decision: "reject-once",
      resolved_by: "operator",
      raw: { tool_input: { command: "git", args: ["push", "--force"] } },
    };
    expect(permissionReceipt(data, "en")?.row.subject).toBe("git push --force");
  });

  it.each([
    [
      "the agent and its computer",
      { kind: "computer", agent_name: "reviewer", computer_name: "Studio" },
      "Allowed by reviewer on Studio once",
    ],
    [
      "an agent of the same computer",
      { kind: "session", agent_name: "reviewer" },
      "Allowed by reviewer once",
    ],
    ["no agent that is hidden", { hidden: true }, "Allowed by another agent once"],
    ["no agent for an old record", undefined, "Allowed by another agent once"],
  ])("names %s in a decision of another session", (_case, resolver, text) => {
    const data = {
      type: "permission",
      request_id: "perm_agent",
      title: "Bash",
      resource: "git status",
      decision: "allow-once",
      resolved_by: "agent_session:cmp:cmp_studio/sess_reviewer",
      resolver,
    };
    expect(permissionReceipt(data, "en")?.row).toMatchObject({ allowed: true, text });
  });

  it.each([
    ["allow-session", true, "Allowed for this session · work in User scope"],
    ["reject-always", false, "Not allowed by you for this session · work in User scope"],
  ])(
    "names the place and the action of a reach question settled by %s",
    (decision, allowed, text) => {
      const data = {
        type: "permission",
        request_id: "perm_reach",
        title: "claude wants to work in @user",
        resource: "claude wants to work in @user",
        decision,
        resolved_by: "operator",
        raw: {
          tool_id: "compozy__terminal_exec",
          options: [{ decision: "allow-session" }, { decision: "reject-always" }],
          tool_input: {
            agent: "claude",
            place: "@user",
            target_workspace_id: "@user",
            action: { command: "git", args: ["status"] },
          },
        },
      };
      expect(permissionReceipt(data, "en")?.row).toMatchObject({
        allowed,
        text,
        subject: "git status",
      });
    }
  );
});

// UT-048
describe("the day card of an always-on agent", () => {
  const MONDAY = fixtureDayCard.anchor_report_id;
  const [, SUNDAY] = fixtureDayCards;
  const answered = (...cards: DayCard[]): DayCards => ({
    cards: new Map(cards.map(card => [card.anchor_report_id, card])),
    loading: false,
  });
  const LOADING: DayCards = { ...NO_DAY_CARDS, loading: true };
  const revision = (value: number): DayCard => ({ ...fixtureDayCard, revision: value });
  const report = (id: string, value: number, options?: Parameters<typeof dayReportMessage>[2]) =>
    dayReportMessage(id, revision(value), options);
  const show = (
    messages: Parameters<typeof fixtureTranscript>[0],
    cards: DayCards,
    locale: "en" | "pt-BR" = "en"
  ) => transcriptRows(fixtureTranscript(messages), false, locale, undefined, true, cards);
  const keysOf = (rows: readonly TranscriptRow[]) => rows.map(({ key }) => key);

  it("shows one card for each day and hides the later reports", () => {
    const rows = (locale: "en" | "pt-BR") =>
      transcriptRows(
        fixtureDayReportsTranscript,
        false,
        locale,
        undefined,
        true,
        answered(...fixtureDayCards)
      );

    expect(kindsOf(rows("en"))).toEqual(["day-card", "day-card"]);
    const [sunday, monday] = only(rows("en"), "day-card");
    expect(sunday).toMatchObject({ title: "Sunday, December 20", content: { fresh: 0 } });
    expect(monday).toMatchObject({
      title: "Monday, December 21",
      content: {
        fresh: 1,
        checkedAt: Date.parse(fixtureDayCard.checked_at),
        // The schedule with the new item leads the card.
        sections: [
          { title: "Inbox and calendar", fresh: [{ key: "call" }], open: [{ key: "support" }] },
          { title: "Morning brief", done: [{ key: "invoice" }, { key: "room" }] },
        ],
      },
    });
    expect(rows("pt-BR").map(row => ("title" in row ? row.title : ""))).toEqual([
      "Domingo, 20 de dezembro",
      "Segunda-feira, 21 de dezembro",
    ]);
  });

  it("changes the items of the same card when a live report brings a revision", () => {
    const first = show([report(MONDAY, 1)], answered(revision(1)));
    const items = fixtureDayCard.sections.map(section => ({ ...section, items: [] }));
    const next = show(
      [report(MONDAY, 1), report("rep_2", 2)],
      answered({ ...revision(2), sections: items })
    );

    expect(keysOf(next)).toEqual(keysOf(first));
    expect(only(next, "day-card")[0]?.content?.fresh).toBe(0);
    // The reader lost nothing: the card was on the screen before the report.
    expect(unreadCount(next, new Set(newsKeys(first)))).toBe(0);
  });

  it("holds the place of each card while the computer does not answer after a cold open", () => {
    const rows = transcriptRows(fixtureDayReportsTranscript, false, "en", undefined, true, LOADING);

    expect(only(rows, "day-card").map(({ content }) => content)).toEqual([null, null]);
    expect(kindsOf(rows)).toEqual(["day-card", "day-card"]);
    expect(keysOf(rows)).toEqual(
      keysOf(
        transcriptRows(
          fixtureDayReportsTranscript,
          false,
          "en",
          undefined,
          true,
          answered(...fixtureDayCards)
        )
      )
    );
  });

  it("puts the card at the first loaded report when the first one is on an older page", () => {
    const page = [
      report("rep_2", 2),
      agentMessage("msg_1", [textPart("Done.")]),
      report("rep_3", 3),
    ];
    const loaded = show(page, answered(fixtureDayCard));
    expect(kindsOf(loaded).filter(kind => kind !== "actions")).toEqual(["day-card", "text"]);

    const older = show(
      [report(MONDAY, 1), agentMessage("msg_0", [textPart("Good morning.")]), ...page],
      answered(fixtureDayCard)
    );
    expect(kindsOf(older).filter(kind => kind !== "actions")).toEqual(["day-card", "text", "text"]);
    expect(only(older, "day-card")).toEqual(only(loaded, "day-card"));
  });

  it("shows the card of the day in the conversation that a rotation started", () => {
    const rotated = agentMessage("rep_rotated", [
      {
        type: "data-compozy-report",
        data: {
          report_id: "rep_rotated",
          instance_id: "inst_ledger",
          kind: "rotated",
          payload: {},
        },
      },
    ]);
    const before = show([report(MONDAY, 1), rotated], answered(fixtureDayCard));
    const after = show([report("rep_2", 2), report("rep_3", 3)], answered(fixtureDayCard));

    expect(kindsOf(before)).toEqual(["day-card", "report"]);
    expect(only(after, "day-card")).toEqual(only(before, "day-card"));
    expect(kindsOf(after)).toEqual(["day-card"]);
  });

  it("keeps the card of a report that asks the user something", () => {
    const asks = { kind: "proposal", title: "Publish the release?" };
    const rows = show([report(MONDAY, 1), report("rep_2", 2, asks)], answered(fixtureDayCard));

    expect(kindsOf(rows)).toEqual(["day-card", "report"]);
    expect(kindsOf(show([report("rep_2", 2, asks)], answered(fixtureDayCard)))).toEqual([
      "day-card",
      "report",
    ]);
  });

  it("hides no report when the computer has no card for its day", () => {
    const messages = [report(MONDAY, 1, { body: "One." }), report("rep_2", 2, { body: "Two." })];

    for (const cards of [NO_DAY_CARDS, answered(SUNDAY!)]) {
      expect(only(show(messages, cards), "report").map(({ text }) => text)).toEqual([
        "One.",
        "Two.",
      ]);
    }
  });

  it("says that a schedule found nothing, and keeps the items of an incomplete one", () => {
    const sectionsOf = (card: DayCard) =>
      only(show([report(MONDAY, 1)], answered(card)), "day-card")[0]?.content?.sections;

    expect(sectionsOf(fixtureQuietDayCard)).toMatchObject([
      { title: "Inbox and calendar", incomplete: true, fresh: [{ key: "call" }] },
      // The day had items before, so the words do not deny them.
      { title: "Scheduled briefing", body: "Nothing is open at the moment." },
      { title: "Notices without an alert", open: [{ key: "notice_2" }, { key: "notice_1" }] },
    ]);
    const [quiet] = fixtureQuietDayCard.sections;
    for (const incomplete of [false, true]) {
      const card = { ...revision(0), sections: [{ ...quiet!, incomplete }] };
      expect(sectionsOf(card)).toMatchObject([{ body: "Nothing to report so far.", incomplete }]);
    }
  });

  it("asks the computer for the loaded days of the agent", () => {
    expect(dayCardNeeds(fixtureDayReportsTranscript)).toEqual({
      instanceId: "inst_ledger",
      anchors: `${SUNDAY!.anchor_report_id} ${MONDAY}`,
      lastReport: "rep_monday_3",
    });
    expect(dayCardNeeds(fixtureReportTranscript).instanceId).toBeNull();
  });
});

describe("unreadCount", () => {
  const page = (...ids: string[]) =>
    ids.map(id => agentMessage(id, [command(`tool_${id}`), textPart(`Answer ${id}`)]));
  const rowsOfPage = (...ids: string[]) =>
    transcriptRows(fixtureTranscript(page(...ids)), false, "en");

  it("counts what the agent said after the reader left the end, and not its calls", () => {
    const seen = new Set(newsKeys(rowsOfPage("msg_1", "msg_2")));

    expect(unreadCount(rowsOfPage("msg_1", "msg_2"), seen)).toBe(0);
    expect(unreadCount(rowsOfPage("msg_1", "msg_2", "msg_3", "msg_4"), seen)).toBe(2);
  });

  const sent = (id: string) =>
    userMessage(id, `Update ${id}`, [], { origin: { kind: "session", session_id: "ses_peer" } });

  it("counts a mark when it appears and when it gets a new message", () => {
    const rowsWith = (...ids: string[]) =>
      transcriptRows(
        fixtureTranscript([userMessage("msg_user", "Start"), ...ids.map(sent)]),
        false,
        "en"
      );
    const unread = (before: string[], after: string[]) =>
      unreadCount(rowsWith(...after), new Set(newsKeys(rowsWith(...before))));

    expect(only(rowsWith("msg_1", "msg_2"), "mark")).toHaveLength(1);
    expect(unread([], ["msg_1"])).toBe(1);
    expect(unread(["msg_1"], ["msg_1"])).toBe(0);
    expect(unread(["msg_1"], ["msg_1", "msg_2"])).toBe(1);
  });

  it("does not count an older page", () => {
    const seen = new Set(newsKeys(rowsOfPage("msg_1")));

    expect(unreadCount(rowsOfPage("msg_0", "msg_1"), seen)).toBe(0);

    // The older message joins the mark that starts the loaded part.
    const marksOf = (...ids: string[]) =>
      transcriptRows(fixtureTranscript(ids.map(sent)), false, "en", "Studio", false);
    expect(only(marksOf("msg_0", "msg_1"), "mark")).toHaveLength(1);
    const seenMark = new Set(newsKeys(marksOf("msg_1")));
    expect(unreadCount(marksOf("msg_0", "msg_1"), seenMark)).toBe(0);
  });
});
