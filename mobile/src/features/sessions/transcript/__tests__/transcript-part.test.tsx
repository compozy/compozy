import { act, render, renderHook, screen, userEvent } from "@testing-library/react-native";
import * as Clipboard from "expo-clipboard";
import { useState, type ReactNode } from "react";
import { AppState, type AppStateStatus, type NativeEventSubscription } from "react-native";

import { ComputerApiError, SUSPENDED_CODE } from "@/data/api-error";
import { DataSourceProvider } from "@/data/data-source-context";
import { createFixtureDataSource } from "@/data/fixture-data-source";
import {
  dayReportMessage,
  fixtureDayCard,
  fixtureDayCards,
  fixtureDayReportsTranscript,
} from "@/data/fixture-day-cards";
import { fixtureAgentTalkTranscript } from "@/data/fixture-transcript-events";
import { agentMessage, fixtureTranscript, textPart, userMessage } from "@/data/fixture-transcripts";
import { openLink } from "@/lib/links";
import { diagnosticsText } from "@/features/diagnostics/last-error";

import { SubagentsRow } from "../subagents-row";
import type { SessionsApi } from "@/data/sessions";
import { AgentMessageBubble } from "../../agent-messages/agent-message-bubble";
import { conversationOf } from "../../agent-messages/conversation-rows";
import { ComposerImageChip } from "../../composer/composer-image-chip";
import { agentMessagesOf } from "../agent-messages";
import { OutgoingMessage } from "../outgoing-message";
import { transcriptRows, type TranscriptRow } from "../transcript-model";
import { TranscriptPart, type TranscriptView } from "../transcript-part";
import { useDayCards } from "../use-day-cards";

// The image over the whole screen uses native gestures that Jest does not have.
jest.mock("../image-viewer", () => ({ ImageViewer: () => null }));
jest.mock("expo-image", () => ({ Image: "ExpoImage" }));
jest.mock("@/lib/links", () => ({ ...jest.requireActual("@/lib/links"), openLink: jest.fn() }));

const ANSWER = "Read `import.go`:\n\n- **Two** files changed.";
const ROWS = transcriptRows(
  fixtureTranscript([
    userMessage("msg_1", "Which files changed?"),
    agentMessage("msg_2", [textPart(ANSWER)]),
  ]),
  false,
  "en"
);

function Parts({ rows = ROWS, ...actions }: Partial<TranscriptView> & { rows?: TranscriptRow[] }) {
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const view: TranscriptView = {
    isOpen: key => open.has(key),
    toggle: key => setOpen(new Set([key])),
    session: null,
    loadAttachment: async () => ({ uri: "" }),
    forkDisabled: false,
    ...actions,
  };
  return rows.map(row => <TranscriptPart key={row.key} row={row} view={view} />);
}

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

describe("Subagent attention", () => {
  const parent = { computerId: "computer", workspaceId: "workspace", sessionId: "parent" };
  const row = {
    kind: "subagents" as const,
    key: "group",
    label: "Delegation",
    live: true,
    agents: [
      {
        delegated: true,
        id: "sub",
        title: "Review changes",
        agentName: "Reviewer",
        model: null,
        state: null,
        calls: [],
      },
    ],
  };
  function view(source: ReturnType<typeof createFixtureDataSource>, open: boolean) {
    return (
      <DataSourceProvider value={source}>
        <SubagentsRow row={row} session={parent} isOpen={() => open} onToggle={jest.fn()} />
      </DataSourceProvider>
    );
  }
  it("Should read only an expanded delegation and acknowledge its child on the same computer", async () => {
    const source = createFixtureDataSource();
    const roster = jest.spyOn(source.sessions, "subagents").mockResolvedValue({
      next_cursor: null,
      subagents: [
        {
          origin: "delegated",
          subagent_id: "sub",
          parent_session_id: "parent",
          child_session_id: "child",
          attention_acknowledgeable: true,
        },
      ],
    } as Awaited<ReturnType<SessionsApi["subagents"]>>);
    const mark = jest.spyOn(source.sessions, "markSeen").mockResolvedValue(undefined);
    await render(view(source, false));
    expect(roster).not.toHaveBeenCalled();
    await screen.rerender(view(source, true));
    await screen.rerender(view(source, true));
    expect(roster).toHaveBeenCalledTimes(1);
    await userEvent.setup().press(screen.getByRole("button", { name: "Mark seen" }));
    expect(mark).toHaveBeenCalledWith(
      { ...parent, sessionId: "child" },
      { acknowledgeBlockers: true }
    );
  });
  it("Should read the roster again and watch a new stream after the stream drops", async () => {
    const source = createFixtureDataSource();
    const roster = jest
      .spyOn(source.sessions, "subagents")
      .mockResolvedValue({ next_cursor: null, subagents: [] });
    const watch = jest.spyOn(source.sessions, "watchList");
    await render(view(source, true));
    await act(async () => {});
    expect(roster).toHaveBeenCalledTimes(1);
    expect(watch).toHaveBeenCalledTimes(1);

    await act(async () => watch.mock.calls[0]?.[1].onClose());
    roster.mockRejectedValueOnce(new ComputerApiError({ status: 0, code: "unreachable" }));
    await act(async () => jest.advanceTimersByTimeAsync(4_000));
    expect(roster).toHaveBeenCalledTimes(2);

    // The computer was still away. The next try finds it.
    await act(async () => jest.advanceTimersByTimeAsync(4_000));
    expect(roster).toHaveBeenCalledTimes(3);
    expect(watch).toHaveBeenCalledTimes(2);
  });
  it("Should keep the transcript without retries when the computer does not permit the roster", async () => {
    const source = createFixtureDataSource();
    const roster = jest
      .spyOn(source.sessions, "subagents")
      .mockRejectedValue(
        new ComputerApiError({ status: 403, code: "operation_not_allowed_for_device_kind" })
      );
    await render(view(source, true));
    await screen.rerender(view(source, true));
    expect(roster).toHaveBeenCalledTimes(1);
    expect(screen.getByText("Review changes")).toBeOnTheScreen();
    expect(screen.queryByRole("button", { name: "Mark seen" })).toBeNull();
  });
});

// UT-048
describe("the day cards of an always-on agent", () => {
  const AGENT = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_main" };
  const MONDAY = fixtureDayCard.anchor_report_id;
  const mondayOnly = fixtureTranscript([dayReportMessage(MONDAY, fixtureDayCard)]);

  async function setup(entries = mondayOnly) {
    const source = createFixtureDataSource();
    const read = jest.spyOn(source.sessions, "dayCards").mockResolvedValue([fixtureDayCard]);
    const watch = jest.spyOn(source.sessions, "watchList");
    const wrapper = ({ children }: { children: ReactNode }) => (
      <DataSourceProvider value={source}>{children}</DataSourceProvider>
    );
    const open = () =>
      renderHook(({ loaded }: { loaded: typeof entries }) => useDayCards(AGENT, loaded), {
        wrapper,
        initialProps: { loaded: entries },
      });
    return { read, watch, open };
  }

  it("Should read the cards again for a new report, a change of the agent, and a new stream", async () => {
    const { read, watch, open } = await setup();
    const { result, rerender } = await open();
    await act(async () => {});
    expect(read.mock.calls).toEqual([["cmp_studio", "inst_ledger", 14]]);
    expect(result.current).toMatchObject({ loading: false });
    expect(result.current.cards.get(MONDAY)).toBe(fixtureDayCard);

    const next = { ...fixtureDayCard, revision: 4 };
    read.mockResolvedValue([next]);
    await rerender({
      loaded: [...mondayOnly, ...fixtureTranscript([dayReportMessage("rep_live", next)])],
    });
    await act(async () => {});
    expect(result.current.cards.get(MONDAY)).toBe(next);
    expect(read).toHaveBeenCalledTimes(2);

    const { onEvent, onClose } = watch.mock.calls[0]![1];
    await act(async () => onEvent({ sessionIds: ["ses_other"], alwaysOn: true }));
    expect(read).toHaveBeenCalledTimes(2);
    await act(async () => onEvent({ sessionIds: [AGENT.sessionId], alwaysOn: true }));
    expect(read).toHaveBeenCalledTimes(3);

    await act(async () => onClose());
    await act(async () => jest.advanceTimersByTimeAsync(4_000));
    expect(watch).toHaveBeenCalledTimes(2);
    expect(read).toHaveBeenCalledTimes(4);
  });

  it("Should read all kept days only when a loaded day is older than the recent ones", async () => {
    const recent = Array.from({ length: 14 }, (_, index) => ({
      ...fixtureDayCard,
      anchor_report_id: `rep_recent_${index}`,
    }));
    const { read, open } = await setup();
    read.mockResolvedValueOnce(recent).mockResolvedValueOnce([...recent, fixtureDayCard]);
    const { result } = await open();
    await act(async () => {});
    expect(read.mock.calls.map(([, , limit]) => limit)).toEqual([14, 90]);
    expect(result.current.cards.has(MONDAY)).toBe(true);
  });

  it("Should keep the last cards through a lost connection, and stop after a refusal", async () => {
    const { read, watch, open } = await setup();
    const { result } = await open();
    await act(async () => {});
    const change = () =>
      act(async () =>
        watch.mock.calls[0]![1].onEvent({ sessionIds: [AGENT.sessionId], alwaysOn: true })
      );

    read.mockRejectedValueOnce(new ComputerApiError({ status: 0, code: "unreachable" }));
    await change();
    expect(result.current.cards.has(MONDAY)).toBe(true);
    await act(async () => jest.advanceTimersByTimeAsync(4_000));
    expect(read).toHaveBeenCalledTimes(3);

    read.mockRejectedValue(new ComputerApiError({ status: 404 }));
    await change();
    expect(result.current).toMatchObject({ loading: false });
    expect(result.current.cards.size).toBe(0);
    await act(async () => jest.advanceTimersByTimeAsync(10_000));
    expect(read).toHaveBeenCalledTimes(4);
  });

  it("Should read nothing for a transcript without a day", async () => {
    const { read, watch, open } = await setup(
      fixtureTranscript([agentMessage("msg_1", [textPart("Hello.")])])
    );
    const { result } = await open();
    expect(result.current.loading).toBe(false);
    expect(read).not.toHaveBeenCalled();
    expect(watch).not.toHaveBeenCalled();
  });

  it("Should name the new items, open the page of an item, and show the finished ones on a tap", async () => {
    const cards = new Map(fixtureDayCards.map(card => [card.anchor_report_id, card]));
    const rows = transcriptRows(fixtureDayReportsTranscript, false, "en", undefined, true, {
      cards,
      loading: false,
    });
    await render(<Parts rows={rows} />);
    const user = userEvent.setup();

    expect(screen.getByRole("header", { name: "Monday, December 21" })).toBeOnTheScreen();
    expect(screen.getByText("1 new")).toBeOnTheScreen();
    expect(screen.getByText(/^The roadmap call moved .* New$/)).toBeOnTheScreen();
    await user.press(screen.getByRole("link", { name: /^Purchase order 1182/ }));
    expect(openLink).toHaveBeenCalledWith("https://example.com/orders/1182");

    expect(screen.queryByText("Confirm the room for Wednesday")).toBeNull();
    await user.press(screen.getByRole("button", { name: "2 done" }));
    expect(screen.getByText("Confirm the room for Wednesday")).toBeOnTheScreen();
  });
});

describe("a row of a live turn", () => {
  it("draws again only when its data changes", async () => {
    const isOpen = jest.fn(() => false);
    const view: TranscriptView = {
      isOpen,
      toggle: jest.fn(),
      session: null,
      loadAttachment: async () => ({ uri: "" }),
      forkDisabled: false,
    };
    // Each token builds the rows of the turn again.
    const row = (text: string) => ({ kind: "text" as const, key: "msg_2:0", text });
    await render(<TranscriptPart row={row("One")} view={view} />);
    isOpen.mockClear();

    await screen.rerender(<TranscriptPart row={row("One")} view={view} />);
    expect(isOpen).not.toHaveBeenCalled();

    await screen.rerender(<TranscriptPart row={row("One two")} view={view} />);
    expect(screen.getByText("One two")).toBeOnTheScreen();
  });

  it("shows each block of a reply that grows, and only the reply that replaces it", async () => {
    const view: TranscriptView = {
      isOpen: () => false,
      toggle: jest.fn(),
      session: null,
      loadAttachment: async () => ({ uri: "" }),
      forkDisabled: false,
    };
    const part = (text: string) => (
      <TranscriptPart row={{ kind: "text", key: "msg_2:0", text }} view={view} />
    );
    await render(part("First.\n\nSecond.\n\nThi"));

    await screen.rerender(part("First.\n\nSecond.\n\nThird.\n\nFourth."));
    for (const text of ["First.", "Second.", "Third.", "Fourth."]) {
      expect(screen.getByText(text)).toBeOnTheScreen();
    }
    expect(screen.queryByText("Thi")).toBeNull();

    await screen.rerender(part("Another reply."));
    expect(screen.getByText("Another reply.")).toBeOnTheScreen();
    expect(screen.queryByText("First.")).toBeNull();
  });
});

describe("a row that cannot draw", () => {
  it("leaves the other rows on the screen, and draws again when its data changes", async () => {
    // React writes each caught error to the console.
    const report = jest.spyOn(console, "error").mockImplementation(() => undefined);
    const source = createFixtureDataSource();
    const view: TranscriptView = {
      isOpen: () => false,
      toggle: jest.fn(),
      session: null,
      loadAttachment: async () => ({ uri: "" }),
      forkDisabled: false,
    };
    const rows = (second: TranscriptRow) => (
      <DataSourceProvider value={source}>
        <TranscriptPart
          row={{ kind: "text", key: "msg_2:0", text: "Before the plan." }}
          view={view}
        />
        <TranscriptPart row={second} view={view} />
      </DataSourceProvider>
    );
    // The card has no words for this state, so it throws.
    const steps = JSON.parse('[{ "text": "Pay the invoice", "state": "blocked" }]');
    await render(rows({ kind: "plan", key: "msg_2:1", steps, live: false }));

    expect(screen.getByText("Before the plan.")).toBeOnTheScreen();
    expect(screen.getByText("This part can't be shown on the phone.")).toBeOnTheScreen();
    expect(diagnosticsText(source.storage)).toContain("Part: transcript plan\nTypeError");
    expect(diagnosticsText(source.storage)).not.toContain("invoice");

    await screen.rerender(rows({ kind: "text", key: "msg_2:1", text: "The plan is complete." }));
    expect(screen.getByText("The plan is complete.")).toBeOnTheScreen();
    expect(screen.queryByText("This part can't be shown on the phone.")).toBeNull();
    report.mockRestore();
  });
});

describe("messages between agents", () => {
  const session = { computerId: "cmp_studio", workspaceId: "ws_platform", sessionId: "ses_replay" };
  const messages = fixtureAgentTalkTranscript.map(({ message }) => message);
  const talk = agentMessagesOf(messages, { atStart: true, running: false });

  it("names an always-on agent in the mark, and opens the conversation at the pressed message", async () => {
    const source = createFixtureDataSource({ signedIn: true, latencyMs: 0 });
    const user = userEvent.setup();
    const onOpenTalk = jest.fn();
    const mark = transcriptRows(fixtureAgentTalkTranscript, false, "en").find(
      row => row.kind === "mark"
    );
    await render(
      <DataSourceProvider value={source}>
        <TranscriptPart
          row={mark!}
          view={{
            isOpen: () => false,
            toggle: jest.fn(),
            session,
            loadAttachment: async () => ({ uri: "" }),
            forkDisabled: false,
            onOpenTalk,
          }}
        />
      </DataSourceProvider>
    );
    await act(async () => jest.advanceTimersByTimeAsync(100));

    const [first] = talk.index.marks[0]?.itemKeys ?? [];
    await user.press(
      screen.getByRole("button", { name: "Agent messages with Ledger, Triage, 3 messages" })
    );
    expect(onOpenTalk).toHaveBeenLastCalledWith({ itemKey: first, ring: false });

    await user.press(screen.getByRole("button", { name: "Ledger, 2 messages" }));
    expect(onOpenTalk).toHaveBeenLastCalledWith({ itemKey: first, ring: true });
  });

  it("shows each message one time, and says which one did not leave", async () => {
    const { rows, read } = conversationOf(talk, messages, false);
    const source = createFixtureDataSource({ signedIn: true, latencyMs: 0 });
    await render(
      <DataSourceProvider value={source}>
        {rows
          .map(row => read(row, "en"))
          .map(
            row =>
              row.kind === "message" && (
                <AgentMessageBubble
                  key={row.key}
                  row={row}
                  self={{ session, agentName: "claude", label: "Claude", ink: null }}
                  ring={false}
                  loadAttachment={async () => ({ uri: "" })}
                  onTarget={jest.fn()}
                />
              )
          )}
      </DataSourceProvider>
    );
    await act(async () => jest.advanceTimersByTimeAsync(100));

    expect(rows.filter(row => row.kind === "item")).toHaveLength(talk.index.itemByKey.size);
    expect(screen.getByText("Could not send")).toBeOnTheScreen();
    expect(screen.getByText("The session no longer exists.")).toBeOnTheScreen();
    expect(
      screen.getAllByText("One more late capture arrived from Norte Pagos at 14:08.")
    ).toHaveLength(1);
  });
});

describe("the actions of a message", () => {
  it("copies and quotes the text that the agent wrote, with its markdown", async () => {
    const user = userEvent.setup();
    const onQuote = jest.fn();
    await render(<Parts onQuote={onQuote} />);

    await user.press(screen.getByRole("button", { name: "Copy message" }));
    await user.press(screen.getByRole("button", { name: "Quote in your message" }));

    expect(Clipboard.setStringAsync).toHaveBeenCalledWith(ANSWER);
    expect(onQuote).toHaveBeenCalledWith(ANSWER);
  });

  it("forks from the message of the user, and not while a turn runs", async () => {
    const user = userEvent.setup();
    const onFork = jest.fn();
    await render(<Parts onFork={onFork} />);

    // An answer has no fork: a fork starts at a message of the user.
    expect(screen.queryByRole("button", { name: "Fork from here" })).toBeNull();
    await user.longPress(screen.getByLabelText("You: Which files changed?"));
    await user.press(screen.getByRole("button", { name: "Fork from here" }));
    expect(onFork).toHaveBeenCalledWith("msg_1");

    await screen.rerender(<Parts onFork={onFork} forkDisabled />);
    expect(screen.getByRole("button", { name: "Fork from here" })).toBeDisabled();
  });
});

describe("an image that did not load", () => {
  const IMAGE = { uri: "data:image/jpeg;base64,AA==" };
  const [row] = transcriptRows(
    fixtureTranscript([
      userMessage("msg_4", "", [{ id: "att_1", name: "trace.png", width: 1200, height: 800 }]),
    ]),
    false,
    "en"
  );
  const message = (loadAttachment: TranscriptView["loadAttachment"]) => (
    <TranscriptPart
      row={row!}
      view={{
        isOpen: () => false,
        toggle: jest.fn(),
        session: null,
        loadAttachment,
        forkDisabled: false,
      }}
    />
  );

  afterEach(() => jest.restoreAllMocks());

  it("loads again when the user presses it", async () => {
    const user = userEvent.setup();
    const load = jest
      .fn()
      .mockRejectedValueOnce(new ComputerApiError({ status: 0 }))
      .mockResolvedValue(IMAGE);
    await render(message(load));

    await user.press(
      await screen.findByRole("button", { name: "Image not available, trace.png. Retry" })
    );

    expect(await screen.findByRole("imagebutton", { name: "Image, trace.png" })).toBeOnTheScreen();
    expect(load).toHaveBeenCalledTimes(2);
  });

  it("loads again by itself when the app left during the read", async () => {
    const listeners = new Set<(status: AppStateStatus) => void>();
    jest.spyOn(AppState, "addEventListener").mockImplementation((_event, listener) => {
      listeners.add(listener);
      return { remove: () => listeners.delete(listener) } as unknown as NativeEventSubscription;
    });
    const state = jest.replaceProperty(AppState, "currentState", "background");
    const load = jest
      .fn()
      .mockRejectedValueOnce(new ComputerApiError({ status: 0, code: SUSPENDED_CODE }))
      .mockResolvedValue(IMAGE);
    await render(message(load));
    await act(async () => undefined);
    expect(screen.queryByRole("button")).toBeNull();

    state.replaceValue("active");
    await act(async () => {
      for (const listener of listeners) listener("active");
    });

    expect(await screen.findByRole("imagebutton", { name: "Image, trace.png" })).toBeOnTheScreen();
    expect(load).toHaveBeenCalledTimes(2);
  });
});

describe("the photos of a prompt", () => {
  // Business Rule 35: the phone keeps no session content on disk outside its encrypted store.
  it("stay out of the image cache on disk", async () => {
    await render(
      <>
        <ComposerImageChip
          image={{ id: "img_1", uri: "file:///photo-1.jpg", status: "ready" }}
          onRemove={jest.fn()}
          onRetry={jest.fn()}
        />
        <OutgoingMessage
          prompt={{ id: "msg_3", text: "", images: ["file:///photo-2.jpg"], status: "sending" }}
          onRetry={jest.fn()}
        />
      </>
    );

    const photos = screen.getAllByLabelText("Attached image");
    expect(photos).toHaveLength(2);
    for (const photo of photos) expect(photo).toHaveProp("cachePolicy", "none");
  });
});
