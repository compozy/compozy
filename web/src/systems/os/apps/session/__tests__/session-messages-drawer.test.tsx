import type { ThreadMessage } from "@assistant-ui/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import {
  act,
  memo,
  Profiler,
  use,
  useMemo,
  useState,
  type ComponentProps,
  type ReactNode,
} from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { OverlayContainerContext, UIProvider } from "@compozy/ui";
import { useAgentMessageIndex } from "@/components/assistant-ui/hooks/use-agent-message-index";
import type { AgentIdentitySource } from "@/systems/agent/lib/agent-identity";
import { AgentIdentityCatalogContext } from "@/systems/agent/lib/agent-identity-context";
import { AgentMessageMark } from "@/systems/session/components/agent-messages/agent-message-mark";
import { AgentMessageIndexContext } from "@/systems/session/contexts/agent-messages-context-value";
import {
  sessionWindowDrawerLogic,
  type SessionWindowDrawerStore,
} from "@/systems/session/contexts/session-window-drawer-store";
import { sessionSendKey } from "@/systems/session/lib/session-message-payload";
import { SessionRuntimeRenderContext } from "@/systems/session/lib/session-runtime-render-context-value";
import { SessionTranscriptThreadProvider } from "@/systems/session/lib/session-transcript-thread-context";

import { useSessionMessagesDrawerBody } from "../hooks/use-session-messages-drawer";
import { SessionMessagesDrawer } from "../session-messages-drawer";

const EMPTY_RUNTIME_FACTS = {
  durableMessageIds: new Set<string>(),
  expiredInteractions: new Map(),
  resolvedInteractions: new Map(),
};

const renderCounts = vi.hoisted(() => ({
  header: 0,
  list: 0,
  mark: 0,
}));

// Real passthrough wrappers that count renders of the real drawer header and real list without
// mocking their implementation or index derivation.
vi.mock("@compozy/ui", async importOriginal => {
  const actual = await importOriginal<typeof import("@compozy/ui")>();
  const RealDrawer = actual.ResizableDrawer;
  function ProfiledResizableDrawer(props: ComponentProps<typeof RealDrawer>) {
    return (
      <RealDrawer
        {...props}
        title={
          props.title ? (
            <Profiler
              id="drawer-header-title"
              onRender={() => {
                renderCounts.header += 1;
              }}
            >
              {props.title}
            </Profiler>
          ) : null
        }
        actions={
          props.actions ? (
            <Profiler
              id="drawer-header-actions"
              onRender={() => {
                renderCounts.header += 1;
              }}
            >
              {props.actions}
            </Profiler>
          ) : null
        }
      />
    );
  }
  return { ...actual, ResizableDrawer: ProfiledResizableDrawer };
});

vi.mock("@/systems/session/components/agent-messages/agent-message-list", async importOriginal => {
  const actual =
    await importOriginal<
      typeof import("@/systems/session/components/agent-messages/agent-message-list")
    >();
  const RealList = actual.AgentMessageList;
  const ProfiledList = memo(function ProfiledList(props: ComponentProps<typeof RealList>) {
    return (
      <Profiler
        id="agent-message-list"
        onRender={() => {
          renderCounts.list += 1;
        }}
      >
        <RealList {...props} />
      </Profiler>
    );
  });
  return { ...actual, AgentMessageList: ProfiledList };
});

// Suite: real-path SessionMessagesDrawer integration (AM-11, AM-15, AM-24).
// Invariant: drawer opens through the real SessionTranscriptThreadProvider, real useAgentMessageIndex,
// real AgentMessageList and real AgentMessageMark; split-record send/steer evidence survives
// sourcesById projection; highlight-only updates never jump or reset visibleKey; live prose deltas
// trigger zero renders of the drawer header, list, and marks.
// Owning layer: session window drawer host + drawer store.
const WS = "ws-01";
const SESSION_ID = "sess-main";
const PEER_BILLING = "sess-billing";
const PEER_OPS = "sess-ops";
const T0 = Date.parse("2026-10-08T10:00:00.000Z");

const noop = () => {};

function makeThreadMessage(
  id: string,
  role: "user" | "assistant",
  content: readonly unknown[],
  options?: {
    status?: ThreadMessage["status"];
    custom?: Record<string, unknown>;
    offsetMs?: number;
  }
): ThreadMessage {
  const createdAt = new Date(T0 + (options?.offsetMs ?? 0));
  const custom = {
    timestamp: createdAt.toISOString(),
    ...options?.custom,
  };
  return {
    id,
    role,
    content: content as ThreadMessage["content"],
    createdAt,
    ...(role === "assistant"
      ? {
          status: options?.status ?? { type: "complete", reason: "stop" },
          metadata: {
            unstable_state: null,
            unstable_annotations: [],
            unstable_data: [],
            steps: [],
            custom,
          },
        }
      : {
          attachments: [],
          metadata: { custom },
        }),
  } as ThreadMessage;
}

function operatorPrompt(id: string, text: string, offsetMs: number): ThreadMessage {
  return makeThreadMessage(id, "user", [{ type: "text", text }], { offsetMs });
}

function incomingSessionMessage(
  id: string,
  text: string,
  offsetMs: number,
  options?: { sessionId?: string; agentName?: string; inReplyTo?: string }
): ThreadMessage {
  return makeThreadMessage(id, "user", [{ type: "text", text }], {
    offsetMs,
    custom: {
      message_id: id,
      origin: {
        kind: "session",
        session_id: options?.sessionId ?? PEER_BILLING,
        workspace_id: WS,
        agent_name: options?.agentName ?? "Billing",
        title_at_send: options?.agentName ?? "Billing",
        ...(options?.inReplyTo ? { in_reply_to: options.inReplyTo } : {}),
      },
    },
  });
}

function sentDataPart(options: {
  toolCallId: string;
  messageId: string;
  turnId: string;
  state: "sending" | "sent" | "failed";
  offsetMs: number;
  targetSessionId?: string;
}) {
  return {
    type: "data-compozy-session-message",
    id: `sent-${options.toolCallId}-${options.state}`,
    timestamp: new Date(T0 + options.offsetMs).toISOString(),
    turnId: options.turnId,
    data: {
      turn_id: options.turnId,
      tool_call_id: options.toolCallId,
      message_id: options.messageId,
      target_session_id: options.targetSessionId ?? PEER_BILLING,
      target_workspace_id: WS,
      target_agent_name: "Billing",
      state: options.state,
      mode: "queue",
    },
  };
}

function sentToolCallPart(options: { toolCallId: string; turnId: string; message: string }) {
  return {
    type: "tool-call",
    toolCallId: options.toolCallId,
    toolName: "compozy__session_prompt",
    turnId: options.turnId,
    args: { session_id: PEER_BILLING, message: options.message },
    argsText: JSON.stringify({ session_id: PEER_BILLING, message: options.message }),
  };
}

function steerMarkerPart(options: {
  id: string;
  kind: "transcript_marker.prompt_steered" | "transcript_marker.prompt_superseded";
  messageId: string;
  offsetMs: number;
  authoredText?: string;
  withSessionOrigin?: boolean;
}) {
  const iso = new Date(T0 + options.offsetMs).toISOString();
  return {
    type: "data-compozy-event",
    id: options.id,
    timestamp: iso,
    data: {
      type: "transcript_marker.created",
      timestamp: iso,
      marker: {
        kind: options.kind,
        summary: "Steered into live turn.",
        occurred_at: iso,
        evidence: {
          message_id: options.messageId,
          ...(options.kind === "transcript_marker.prompt_steered"
            ? { steer_delivery: "pending_injection" }
            : {}),
          ...(options.authoredText ? { authored_text: options.authoredText } : {}),
          ...(options.withSessionOrigin
            ? {
                origin: {
                  kind: "session",
                  session_id: PEER_OPS,
                  workspace_id: WS,
                  agent_name: "Ops",
                  title_at_send: "Ops",
                },
              }
            : {}),
        },
      },
    },
  };
}

const RealMarksStrip = memo(function RealMarksStrip() {
  const index = use(AgentMessageIndexContext);
  if (!index) return null;
  return (
    <div data-testid="marks-strip">
      {index.marks.map(mark => (
        <Profiler
          key={mark.anchor}
          id={`mark-${mark.anchor}`}
          onRender={() => {
            renderCounts.mark += 1;
          }}
        >
          <AgentMessageMark mark={mark} />
        </Profiler>
      ))}
    </div>
  );
});

const RealThreadIndexBridge = memo(function RealThreadIndexBridge({
  children,
}: {
  children?: ReactNode;
}) {
  const index = useAgentMessageIndex();
  return (
    <AgentMessageIndexContext value={index}>
      <RealMarksStrip />
      {children}
    </AgentMessageIndexContext>
  );
});

function RealDrawerHarness({
  messages,
  store,
  sessionId = SESSION_ID,
  agentName = "General",
  agents = [],
  sessionRunning = false,
  children,
}: {
  messages: readonly ThreadMessage[];
  store: SessionWindowDrawerStore;
  sessionId?: string;
  agentName?: string;
  agents?: readonly AgentIdentitySource[];
  sessionRunning?: boolean;
  children?: ReactNode;
}) {
  const [client] = useState(
    () =>
      new QueryClient({
        defaultOptions: { queries: { retry: false, staleTime: Number.POSITIVE_INFINITY } },
      })
  );
  const runtimeContext = useMemo(
    () => ({
      ...EMPTY_RUNTIME_FACTS,
      workspaceId: WS,
      sessionId,
      sessionRunning,
    }),
    [sessionId, sessionRunning]
  );
  const [useCatalog] = useState(() => () => agents);

  return (
    <QueryClientProvider client={client}>
      <UIProvider>
        <AgentIdentityCatalogContext value={useCatalog}>
          <SessionRuntimeRenderContext value={runtimeContext}>
            <SessionTranscriptThreadProvider
              messages={messages}
              status="success"
              error={null}
              hasOlder={false}
              loadOlder={noop}
              retry={noop}
            >
              <SessionMessagesDrawer
                agentName={agentName}
                sessionId={sessionId}
                store={store}
                openSession={noop}
              >
                <RealThreadIndexBridge>{children}</RealThreadIndexBridge>
              </SessionMessagesDrawer>
            </SessionTranscriptThreadProvider>
          </SessionRuntimeRenderContext>
        </AgentIdentityCatalogContext>
      </UIProvider>
    </QueryClientProvider>
  );
}

describe("SessionMessagesDrawer real-path behavior", () => {
  beforeEach(() => {
    renderCounts.header = 0;
    renderCounts.list = 0;
    renderCounts.mark = 0;
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  // AM-24: split send arguments on an earlier skipped record and earlier steer evidence survive
  // the drawer's sourcesById projection because the drawer passes full-thread reply and steer
  // indexes to AgentMessageList.
  it("Should render split-send body, reply quote preview, and inherited steer text from earlier skipped records (AM-24)", async () => {
    const splitTurnId = "turn-split";
    const splitCallId = "call-split";
    const splitBody = "Check the invoice totals before shipping";
    const steerBody = "Pause deploy until migration finishes";

    const recordA = makeThreadMessage(
      "asst-split-a",
      "assistant",
      [
        sentToolCallPart({ toolCallId: splitCallId, turnId: splitTurnId, message: splitBody }),
        sentDataPart({
          toolCallId: splitCallId,
          messageId: "m-split-1",
          turnId: splitTurnId,
          state: "sending",
          offsetMs: 1_000,
        }),
      ],
      { offsetMs: 1_000, custom: { turn_id: splitTurnId } }
    );
    const recordB = makeThreadMessage(
      "asst-split-b",
      "assistant",
      [
        sentDataPart({
          toolCallId: splitCallId,
          messageId: "m-split-1",
          turnId: splitTurnId,
          state: "sent",
          offsetMs: 2_000,
        }),
      ],
      { offsetMs: 2_000, custom: { turn_id: splitTurnId } }
    );
    const intervening = incomingSessionMessage("m-intervening", "Unrelated ops ping.", 2_500, {
      sessionId: PEER_OPS,
      agentName: "Ops",
    });
    const replyC = incomingSessionMessage("m-reply-split", "Totals verified and ready.", 3_000, {
      inReplyTo: "m-split-1",
    });
    const steerA = makeThreadMessage(
      "asst-steer-a",
      "assistant",
      [
        steerMarkerPart({
          id: "p-steer-1",
          kind: "transcript_marker.prompt_steered",
          messageId: "steer-split-1",
          offsetMs: 4_000,
          authoredText: steerBody,
          withSessionOrigin: true,
        }),
      ],
      { offsetMs: 4_000, custom: { turn_id: "turn-steer" } }
    );
    const steerB = makeThreadMessage(
      "asst-steer-b",
      "assistant",
      [
        steerMarkerPart({
          id: "p-steer-2",
          kind: "transcript_marker.prompt_superseded",
          messageId: "steer-split-1",
          offsetMs: 5_000,
        }),
      ],
      { offsetMs: 5_000, custom: { turn_id: "turn-steer" } }
    );

    const store = sessionWindowDrawerLogic.createStore();
    render(
      <RealDrawerHarness
        messages={[
          operatorPrompt("op-0", "Start audit", 0),
          recordA,
          recordB,
          intervening,
          replyC,
          steerA,
          steerB,
        ]}
        store={store}
      />
    );

    const sendItemKey = sessionSendKey(splitTurnId, splitCallId);
    act(() => {
      store.trigger.messagesShown({ itemKey: sendItemKey, ring: true });
    });

    await screen.findByTestId("agent-message-list");
    // Both the split-send bubble body and the reply's quote preview must show the arguments from
    // skipped record A, and the superseded steer receipt must inherit text from skipped record D.
    await waitFor(() => {
      expect(screen.getAllByText(splitBody).length).toBeGreaterThanOrEqual(2);
      expect(screen.getByText(steerBody)).toBeVisible();
    });
  });

  // AM-11: MessagesDrawerTarget.seq advances on every intentional jump (including repeated jumps
  // to the same item), while messagesHighlighted changes only needles without snapping visibleKey,
  // opener, or scroll position back to an older match.
  it("Should update or clear Find highlights via messagesHighlighted without jumping or resetting visibleKey (AM-11)", async () => {
    const messages = [
      operatorPrompt("op-find", "Search conversation", 0),
      ...Array.from({ length: 12 }, (_, idx) =>
        incomingSessionMessage(`m-find-${idx}`, `Peer note number ${idx} alpha`, (idx + 1) * 1_000)
      ),
    ];
    const store = sessionWindowDrawerLogic.createStore();
    render(
      <RealDrawerHarness messages={messages} store={store}>
        <input aria-label="Find box" />
      </RealDrawerHarness>
    );

    const findInput = screen.getByRole("textbox", { name: "Find box" });
    const firstMarkButton = screen.getByTestId("agent-message-count");
    const itemA = firstMarkButton.getAttribute("data-item-key")!;

    // Initial closed highlight call is a no-op.
    const beforeClosed = store.getSnapshot().context;
    act(() => {
      store.trigger.messagesHighlighted({ needles: ["alpha"] });
    });
    expect(store.getSnapshot().context).toBe(beforeClosed);

    // Jump 1: Find opens item A with needles.
    act(() => {
      store.trigger.messagesShown({
        itemKey: itemA,
        ring: true,
        needles: ["alpha"],
        trigger: findInput,
        keepFocus: true,
      });
    });

    const listViewport = await screen.findByTestId("agent-message-list");
    const firstTarget = store.getSnapshot().context.messages.target!;
    expect(firstTarget.seq).toBe(1);
    expect(firstTarget.needles).toEqual(["alpha"]);

    // Reader scrolls away from A to a later bubble B.
    const bubbles = screen.getAllByTestId("agent-message-bubble");
    const itemB = bubbles.at(-1)!.getAttribute("data-item-key")!;
    expect(itemB).not.toBe(itemA);
    listViewport.scrollTop = 480;
    act(() => {
      store.trigger.messagesViewed({ itemKey: itemB });
    });
    expect(store.getSnapshot().context.messages.visibleKey).toBe(itemB);

    // Updating or clearing Find highlights must keep visibleKey, seq, returnFocus, keepFocus, and
    // scrollTop untouched.
    act(() => {
      store.trigger.messagesHighlighted({ needles: ["Peer"] });
    });
    expect(store.getSnapshot().context.messages.target?.seq).toBe(1);
    expect(store.getSnapshot().context.messages.target?.needles).toEqual(["Peer"]);
    expect(store.getSnapshot().context.messages.visibleKey).toBe(itemB);
    expect(store.getSnapshot().context.messages.returnFocus?.element).toBe(findInput);
    expect(store.getSnapshot().context.messages.keepFocus).toBe(true);
    expect(listViewport.scrollTop).toBe(480);

    // Identical needles call is a no-op.
    const beforeSame = store.getSnapshot().context;
    act(() => {
      store.trigger.messagesHighlighted({ needles: ["Peer"] });
    });
    expect(store.getSnapshot().context).toBe(beforeSame);

    // Clearing Find highlights keeps reader at item B.
    act(() => {
      store.trigger.messagesHighlighted({ needles: null });
    });
    expect(store.getSnapshot().context.messages.target?.seq).toBe(1);
    expect(store.getSnapshot().context.messages.target?.needles).toBeUndefined();
    expect(store.getSnapshot().context.messages.visibleKey).toBe(itemB);
    expect(listViewport.scrollTop).toBe(480);

    // Intentional repeated jump to the same item A increments seq and returns visibleKey to A.
    act(() => {
      store.trigger.messagesShown({ itemKey: itemA, ring: true });
    });
    expect(store.getSnapshot().context.messages.target?.seq).toBe(2);
    expect(store.getSnapshot().context.messages.visibleKey).toBe(itemA);
  });

  // AM-15: live plain-prose streaming deltas through the real transcript provider trigger zero
  // renders of the drawer header, list, and marks while closed or open.
  it("Should trigger zero header, list, and mark renders on plain prose streaming deltas (AM-15)", async () => {
    const opMsg = operatorPrompt("op-am15", "Check staging", 0);
    const peerMsg = incomingSessionMessage("m-peer-1", "Please verify staging", 1_000);
    const makeTail = (text: string) =>
      makeThreadMessage("asst-live", "assistant", [{ type: "text", text }], {
        offsetMs: 2_000,
        status: { type: "running" },
        custom: { turn_id: "turn-live" },
      });

    const store = sessionWindowDrawerLogic.createStore();

    function LivePlainTranscript({ children }: { children: ReactNode }) {
      const [client] = useState(
        () =>
          new QueryClient({
            defaultOptions: { queries: { retry: false, staleTime: Number.POSITIVE_INFINITY } },
          })
      );
      const [runtimeContext] = useState(() => ({
        ...EMPTY_RUNTIME_FACTS,
        workspaceId: WS,
        sessionId: SESSION_ID,
        sessionRunning: true,
      }));
      const [step, setStep] = useState(1);
      const messages = [opMsg, peerMsg, makeTail(`Drafting response step ${step}`)];
      return (
        <QueryClientProvider client={client}>
          <UIProvider>
            <SessionRuntimeRenderContext value={runtimeContext}>
              <button type="button" onClick={() => setStep(current => current + 1)}>
                Stream plain prose
              </button>
              <SessionTranscriptThreadProvider
                messages={messages}
                status="success"
                error={null}
                hasOlder={false}
                loadOlder={noop}
                retry={noop}
              >
                {children}
              </SessionTranscriptThreadProvider>
            </SessionRuntimeRenderContext>
          </UIProvider>
        </QueryClientProvider>
      );
    }

    render(
      <LivePlainTranscript>
        <SessionMessagesDrawer
          agentName="General"
          sessionId={SESSION_ID}
          store={store}
          openSession={noop}
        >
          <RealThreadIndexBridge />
        </SessionMessagesDrawer>
      </LivePlainTranscript>
    );
    const streamButton = screen.getByRole("button", { name: "Stream plain prose" });

    // Closed drawer: zero renders on streaming deltas.
    renderCounts.header = 0;
    renderCounts.list = 0;
    renderCounts.mark = 0;
    fireEvent.click(streamButton);
    fireEvent.click(streamButton);
    expect(renderCounts).toEqual({ header: 0, list: 0, mark: 0 });

    // Open drawer on the mark, then stream plain prose deltas.
    const markButton = screen.getByTestId("agent-message-count");
    fireEvent.click(markButton);
    await screen.findByTestId("agent-message-list");

    renderCounts.header = 0;
    renderCounts.list = 0;
    renderCounts.mark = 0;
    fireEvent.click(streamButton);
    fireEvent.click(streamButton);
    fireEvent.click(streamButton);

    expect(renderCounts).toEqual({ header: 0, list: 0, mark: 0 });
  });

  // AM-15 + AM-24 (tail 2): streaming prose after a send in the same assistant message keeps the
  // drawer's full-thread replyIndex and steerProvenance object references identical.
  it("Should keep full-thread replyIndex and steerProvenance stable on prose deltas after a send in the same message (AM-15/AM-24)", () => {
    const opMsg = operatorPrompt("op-tail2", "Coordinate dispatch", 0);
    const sendTool = sentToolCallPart({
      toolCallId: "call-tail2",
      turnId: "turn-tail2",
      message: "Check queue depth",
    });
    const sendData = sentDataPart({
      toolCallId: "call-tail2",
      messageId: "m-tail2",
      turnId: "turn-tail2",
      state: "sent",
      offsetMs: 1_000,
    });
    const makeMixedTail = (text: string) =>
      makeThreadMessage("asst-tail2", "assistant", [sendTool, sendData, { type: "text", text }], {
        offsetMs: 1_500,
        status: { type: "running" },
        custom: { turn_id: "turn-tail2" },
      });

    const store = sessionWindowDrawerLogic.createStore();
    const observed: Array<{
      replyIndex: unknown;
      steerProvenance: unknown;
    }> = [];

    function BodyProbe({ store: probeStore }: { store: SessionWindowDrawerStore }) {
      const body = useSessionMessagesDrawerBody({ store: probeStore, openSession: noop });
      const { replyIndex, steerProvenance } = body as unknown as {
        replyIndex: unknown;
        steerProvenance: unknown;
      };
      return (
        <button
          type="button"
          onClick={() => {
            observed.push({ replyIndex, steerProvenance });
          }}
        >
          Capture indexes
        </button>
      );
    }

    function MixedTailHarness() {
      const [step, setStep] = useState(1);
      const messages = [opMsg, makeMixedTail(`Streaming prose after send ${step}`)];
      return (
        <>
          <button type="button" onClick={() => setStep(current => current + 1)}>
            Stream after send
          </button>
          <RealDrawerHarness messages={messages} store={store} sessionRunning>
            <BodyProbe store={store} />
          </RealDrawerHarness>
        </>
      );
    }

    render(<MixedTailHarness />);
    const capture = screen.getByRole("button", { name: "Capture indexes" });
    const stream = screen.getByRole("button", { name: "Stream after send" });

    fireEvent.click(capture);
    fireEvent.click(stream);
    fireEvent.click(capture);
    fireEvent.click(stream);
    fireEvent.click(capture);

    expect(observed).toHaveLength(3);
    expect(observed[0]?.replyIndex).toBeDefined();
    expect(observed[0]?.steerProvenance).toBeDefined();
    expect(observed[1]?.replyIndex).toBe(observed[0]?.replyIndex);
    expect(observed[2]?.replyIndex).toBe(observed[0]?.replyIndex);
    expect(observed[1]?.steerProvenance).toBe(observed[0]?.steerProvenance);
    expect(observed[2]?.steerProvenance).toBe(observed[0]?.steerProvenance);
  });

  // V4 (#85): drawer title resolves the agent display label rather than the raw slug in both locales.
  it("Should display the resolved agent label instead of the raw slug in the drawer title (V4)", async () => {
    const previousLocale = getLocalePreference();
    const opMsg = operatorPrompt("op-v4", "Review billing", 0);
    const peerMsg = incomingSessionMessage("m-v4-1", "Ledger ready", 1_000);
    const catalog: readonly AgentIdentitySource[] = [
      {
        name: "harbor-lead",
        label: "Billing Captain",
        resolved_appearance: { version: 1, avatar: "emoji", emoji: "🔍", color: "#22a06b" },
      },
    ];

    try {
      setLocalePreference("en");
      const enStore = sessionWindowDrawerLogic.createStore();
      const { unmount } = render(
        <RealDrawerHarness
          messages={[opMsg, peerMsg]}
          store={enStore}
          agentName="harbor-lead"
          agents={catalog}
        />
      );
      fireEvent.click(screen.getByTestId("agent-message-count"));
      expect(
        await screen.findByRole("dialog", { name: /Billing Captain and agents/ })
      ).toBeVisible();
      expect(screen.queryByText(/harbor-lead and agents/)).not.toBeInTheDocument();
      unmount();

      act(() => {
        setLocalePreference("pt-BR");
      });
      const ptStore = sessionWindowDrawerLogic.createStore();
      render(
        <RealDrawerHarness
          messages={[opMsg, peerMsg]}
          store={ptStore}
          agentName="harbor-lead"
          agents={catalog}
        />
      );
      fireEvent.click(screen.getByTestId("agent-message-count"));
      expect(
        await screen.findByRole("dialog", { name: /Billing Captain e agentes/ })
      ).toBeVisible();
      expect(screen.queryByText(/harbor-lead e agentes/)).not.toBeInTheDocument();
    } finally {
      act(() => {
        setLocalePreference(previousLocale);
      });
    }
  });

  // AM-28 + CodeRabbit round 2: a resize past the 960 px breakpoint unmounts the old body and
  // remounts under the other dialog root; header state, reading anchor (both directions), new
  // jumps, live follow at the end, and close reset must all hold across the remount.
  it("Should keep time range, mark navigation, reading anchor, and live follow across breakpoint resizes in both directions (AM-28)", async () => {
    const ROW_H = 120;
    const VIEWPORT_H = 640;
    let hostWidth = 600;
    let rowCount = 21; // 3 marks * (1 moment + 6 items)
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(() => hostWidth);
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      return this.getAttribute("data-testid") === "agent-message-list" ? VIEWPORT_H : 0;
    });
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      return this.getAttribute("data-testid") === "agent-message-list" ? rowCount * ROW_H : 0;
    });
    vi.spyOn(HTMLElement.prototype, "scrollTo").mockImplementation(function (
      this: HTMLElement,
      optionsOrX?: ScrollToOptions | number,
      y?: number
    ) {
      const nextTop =
        typeof optionsOrX === "number" ? (y ?? 0) : (optionsOrX?.top ?? this.scrollTop);
      this.scrollTop = Math.max(0, nextTop);
    });
    const origRect = HTMLElement.prototype.getBoundingClientRect;
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this.getAttribute("data-testid") === "agent-message-list") {
        return {
          top: 0,
          bottom: VIEWPORT_H,
          left: 0,
          right: 540,
          width: 540,
          height: VIEWPORT_H,
          x: 0,
          y: 0,
          toJSON: () => ({}),
        } as DOMRect;
      }
      const vp = this.closest<HTMLElement>('[data-testid="agent-message-list"]');
      const rowEl = this.closest<HTMLElement>("[data-index]");
      if (vp && rowEl) {
        const index = Number(rowEl.dataset.index);
        if (Number.isFinite(index)) {
          const top = index * ROW_H - vp.scrollTop;
          return {
            top,
            bottom: top + ROW_H,
            left: 0,
            right: 540,
            width: 540,
            height: ROW_H,
            x: 0,
            y: top,
            toJSON: () => ({}),
          } as DOMRect;
        }
      }
      return origRect.call(this);
    });

    const observers = new Set<() => void>();
    vi.stubGlobal(
      "ResizeObserver",
      class {
        private readonly notify: () => void;
        constructor(callback: ResizeObserverCallback) {
          this.notify = () => callback([], this as unknown as ResizeObserver);
        }
        observe() {
          observers.add(this.notify);
        }
        unobserve() {}
        disconnect() {
          observers.delete(this.notify);
        }
      }
    );
    const baseMessages = [0, 1, 2].flatMap(mark => [
      operatorPrompt(`op-w-${mark}`, `Question ${mark}`, mark * 60_000),
      ...Array.from({ length: 6 }, (_, idx) =>
        incomingSessionMessage(
          `m-w-${mark}-${idx}`,
          `Peer note ${mark}-${idx}`,
          mark * 60_000 + (idx + 1) * 1_000
        )
      ),
    ]);
    const store = sessionWindowDrawerLogic.createStore();

    try {
      const { rerender } = render(<RealDrawerHarness messages={baseMessages} store={store} />);
      // Open message A from mark 0 in narrow overlay mode (600 px).
      const mark0Button = screen.getAllByTestId("agent-message-count")[0]!;
      const itemA = mark0Button.getAttribute("data-item-key")!;
      fireEvent.click(mark0Button);
      const overlayList1 = await screen.findByTestId("agent-message-list");
      expect(
        document.querySelector('[data-slot="resizable-drawer"][data-mode="inline"]')
      ).toBeNull();
      expect(store.getSnapshot().context.messages.target?.itemKey).toBe(itemA);
      expect(store.getSnapshot().context.messages.target?.seq).toBe(1);

      // Scroll away from A to a middle position in mark 1 (scrollTop = 760 -> row 6 at -40 px).
      overlayList1.scrollTop = 760;
      fireEvent.scroll(overlayList1);
      await waitFor(() => {
        expect(store.getSnapshot().context.messages.visibleKey).not.toBe(itemA);
      });
      const visibleBeforeWiden = store.getSnapshot().context.messages.visibleKey!;
      const anchorBeforeWiden = overlayList1.querySelector<HTMLElement>(
        '[data-testid="agent-message-bubble"][data-item-key]'
      );
      const firstVisibleKeyBeforeWiden = (() => {
        for (const el of overlayList1.querySelectorAll<HTMLElement>(
          '[data-testid="agent-message-bubble"]'
        )) {
          if (el.getBoundingClientRect().bottom > 0) {
            return { key: el.dataset.itemKey!, top: el.getBoundingClientRect().top };
          }
        }
        return anchorBeforeWiden
          ? {
              key: anchorBeforeWiden.dataset.itemKey!,
              top: anchorBeforeWiden.getBoundingClientRect().top,
            }
          : null;
      })();
      expect(firstVisibleKeyBeforeWiden).not.toBeNull();

      // Direction 1: widen 600 px -> 1200 px (overlay -> inline).
      hostWidth = 1200;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="inline"]')
        ).not.toBeNull();
      });

      const inlineList1 = screen.getByTestId("agent-message-list");
      expect(screen.getByRole("dialog")).toHaveAccessibleName(/\d{1,2}:\d{2}/);
      expect(screen.getByRole("button", { name: "Previous mark" })).toBeEnabled();
      expect(screen.getByRole("button", { name: "Next mark" })).toBeEnabled();
      expect(store.getSnapshot().context.messages.target?.itemKey).toBe(itemA);
      expect(store.getSnapshot().context.messages.visibleKey).toBe(visibleBeforeWiden);
      await waitFor(() => {
        const restoredBubble = Array.from(
          inlineList1.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === firstVisibleKeyBeforeWiden!.key);
        expect(restoredBubble).not.toBeUndefined();
        expect(
          Math.abs(restoredBubble!.getBoundingClientRect().top - firstVisibleKeyBeforeWiden!.top)
        ).toBeLessThanOrEqual(1);
      });

      // Scroll further in inline mode (scrollTop = 1040 -> non-end position in mark 1/2).
      inlineList1.scrollTop = 1040;
      fireEvent.scroll(inlineList1);
      await waitFor(() => {
        expect(store.getSnapshot().context.messages.visibleKey).not.toBe(visibleBeforeWiden);
      });
      const visibleBeforeNarrow = store.getSnapshot().context.messages.visibleKey!;
      const firstVisibleKeyBeforeNarrow = (() => {
        for (const el of inlineList1.querySelectorAll<HTMLElement>(
          '[data-testid="agent-message-bubble"]'
        )) {
          if (el.getBoundingClientRect().bottom > 0) {
            return { key: el.dataset.itemKey!, top: el.getBoundingClientRect().top };
          }
        }
        return null;
      })();
      expect(firstVisibleKeyBeforeNarrow).not.toBeNull();

      // Direction 2: narrow 1200 px -> 600 px (inline -> overlay).
      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="inline"]')
        ).toBeNull();
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });

      const overlayList2 = screen.getByTestId("agent-message-list");
      expect(store.getSnapshot().context.messages.visibleKey).toBe(visibleBeforeNarrow);
      await waitFor(() => {
        const restoredBubble = Array.from(
          overlayList2.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === firstVisibleKeyBeforeNarrow!.key);
        expect(restoredBubble).not.toBeUndefined();
        expect(
          Math.abs(restoredBubble!.getBoundingClientRect().top - firstVisibleKeyBeforeNarrow!.top)
        ).toBeLessThanOrEqual(1);
      });

      // A new jump (`seq` advances) still jumps back to message A.
      act(() => {
        store.trigger.messagesShown({ itemKey: itemA, ring: true });
      });
      await waitFor(() => {
        expect(store.getSnapshot().context.messages.target?.seq).toBe(2);
        expect(store.getSnapshot().context.messages.visibleKey).toBe(itemA);
        expect(overlayList2.scrollTop).toBeLessThan(300);
      });

      // Scroll to the bottom (live-follow band), resize 600 px -> 1200 px, then append a new
      // message and verify live follow still follows to the end after the resize.
      const bottomScrollTop = rowCount * ROW_H - VIEWPORT_H;
      overlayList2.scrollTop = bottomScrollTop;
      fireEvent.scroll(overlayList2);

      hostWidth = 1200;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="inline"]')
        ).not.toBeNull();
      });

      const inlineList2 = screen.getByTestId("agent-message-list");
      await waitFor(() => {
        expect(inlineList2.scrollTop).toBeGreaterThanOrEqual(bottomScrollTop - 40);
      });
      const visibleBeforeLiveTail = store.getSnapshot().context.messages.visibleKey;

      const liveTailMsg = incomingSessionMessage("m-w-live-tail", "Fresh live note", 300_000);
      rowCount = 22;
      rerender(<RealDrawerHarness messages={[...baseMessages, liveTailMsg]} store={store} />);
      await waitFor(() => {
        expect(inlineList2.scrollTop).toBeGreaterThanOrEqual(rowCount * ROW_H - VIEWPORT_H - 40);
        expect(store.getSnapshot().context.messages.visibleKey).not.toBe(visibleBeforeLiveTail);
        const tailBubble = Array.from(
          inlineList2.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey?.includes("m-w-live-tail"));
        expect(tailBubble).not.toBeUndefined();
        expect(tailBubble!.getBoundingClientRect().bottom).toBeLessThanOrEqual(VIEWPORT_H + 1);
      });

      // Closing the drawer resets the host reading position so reopening jumps cleanly to A.
      act(() => {
        store.trigger.messagesHidden();
      });
      await waitFor(() => {
        expect(screen.queryByTestId("agent-message-list")).toBeNull();
      });
      act(() => {
        store.trigger.messagesShown({ itemKey: itemA, ring: true });
      });
      const reopenedList = await screen.findByTestId("agent-message-list");
      await waitFor(() => {
        expect(store.getSnapshot().context.messages.visibleKey).toBe(itemA);
        expect(reopenedList.scrollTop).toBeLessThan(300);
      });

      // Switching sessions clears the drawer and resets the host reading position.
      reopenedList.scrollTop = 760;
      fireEvent.scroll(reopenedList);
      rerender(<RealDrawerHarness messages={baseMessages} store={store} sessionId="sess-other" />);
      await waitFor(() => {
        expect(screen.queryByTestId("agent-message-list")).toBeNull();
      });
      act(() => {
        store.trigger.messagesShown({ itemKey: itemA, ring: true });
      });
      const switchedList = await screen.findByTestId("agent-message-list");
      await waitFor(() => {
        expect(store.getSnapshot().context.messages.visibleKey).toBe(itemA);
        expect(switchedList.scrollTop).toBeLessThan(300);
      });
    } finally {
      vi.unstubAllGlobals();
    }
  });

  // CodeRabbit 5099856061: in a multi-window desktop, Find opening a narrow messages drawer
  // overlay must focus its own window's overlay rather than another window's open overlay.
  it("Should scope narrow Find initialFocus to the owning window overlay container (5099856061)", async () => {
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(600);
    const messagesA = [
      operatorPrompt("op-win-a", "Window A start", 0),
      incomingSessionMessage("m-win-a", "Window A alpha note", 1_000),
    ];
    const messagesB = [
      operatorPrompt("op-win-b", "Window B start", 0),
      incomingSessionMessage("m-win-b", "Window B beta note", 2_000),
    ];
    const storeA = sessionWindowDrawerLogic.createStore();
    const storeB = sessionWindowDrawerLogic.createStore();

    function TwoNarrowWindows() {
      const [overlayA, setOverlayA] = useState<HTMLDivElement | null>(null);
      const [overlayB, setOverlayB] = useState<HTMLDivElement | null>(null);
      return (
        <>
          <div data-testid="window-a-overlay" ref={setOverlayA}>
            <OverlayContainerContext value={overlayA}>
              <RealDrawerHarness messages={messagesA} store={storeA} />
            </OverlayContainerContext>
          </div>
          <div data-testid="window-b-overlay" ref={setOverlayB}>
            <OverlayContainerContext value={overlayB}>
              <RealDrawerHarness messages={messagesB} store={storeB}>
                <input aria-label="Window B find" />
              </RealDrawerHarness>
            </OverlayContainerContext>
          </div>
        </>
      );
    }

    render(<TwoNarrowWindows />);

    const overlayHostA = screen.getByTestId("window-a-overlay");
    const overlayHostB = screen.getByTestId("window-b-overlay");
    const findInputB = screen.getByRole("textbox", { name: "Window B find" });
    const markButtons = screen.getAllByTestId("agent-message-count");
    const itemA = markButtons[0]!.getAttribute("data-item-key")!;
    const itemB = markButtons[1]!.getAttribute("data-item-key")!;

    // Window A opens its narrow overlay first (first in document order).
    act(() => {
      storeA.trigger.messagesShown({ itemKey: itemA, ring: false });
    });
    await waitFor(() => {
      expect(
        overlayHostA.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
      ).not.toBeNull();
    });

    // Window B opens a Find result (keepFocus: true) while Window A's overlay remains open.
    findInputB.focus();
    act(() => {
      storeB.trigger.messagesShown({
        itemKey: itemB,
        ring: true,
        needles: ["beta"],
        trigger: findInputB,
        keepFocus: true,
      });
    });

    await waitFor(() => {
      const overlayA = overlayHostA.querySelector(
        '[data-slot="resizable-drawer"][data-mode="overlay"]'
      );
      const overlayB = overlayHostB.querySelector(
        '[data-slot="resizable-drawer"][data-mode="overlay"]'
      );
      expect(overlayA).not.toBeNull();
      expect(overlayB).not.toBeNull();
      expect(overlayB!.contains(document.activeElement)).toBe(true);
      expect(overlayA!.contains(document.activeElement)).toBe(false);
    });
  });
});
