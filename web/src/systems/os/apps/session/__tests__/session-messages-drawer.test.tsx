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
      fireEvent.wheel(overlayList1, { deltaY: 120 });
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
      fireEvent.wheel(inlineList1, { deltaY: 120 });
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

      // Review #173 (1): Tab moving focus out of view arms the reader gesture so the resulting
      // browser scroll updates the lit mark and a resize keeps the new position instead of
      // replaying the jump to A.
      fireEvent.keyDown(overlayList2, { key: "Tab" });
      overlayList2.scrollTop = 760;
      fireEvent.scroll(overlayList2);
      await waitFor(() => {
        expect(store.getSnapshot().context.messages.visibleKey).not.toBe(itemA);
      });
      const visibleAfterTab = store.getSnapshot().context.messages.visibleKey!;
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
      const inlineAfterTab = screen.getByTestId("agent-message-list");
      expect(store.getSnapshot().context.messages.visibleKey).toBe(visibleAfterTab);
      await waitFor(() => {
        expect(Math.abs(inlineAfterTab.scrollTop - 760)).toBeLessThanOrEqual(40);
      });

      // Return to overlay so the live-follow end-resize check runs in the original direction.
      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });
      const overlayList3 = screen.getByTestId("agent-message-list");

      // Scroll to the bottom (live-follow band), resize 600 px -> 1200 px, then append a new
      // message and verify live follow still follows to the end after the resize.
      const bottomScrollTop = rowCount * ROW_H - VIEWPORT_H;
      fireEvent.wheel(overlayList3, { deltaY: 200 });
      overlayList3.scrollTop = bottomScrollTop;
      fireEvent.scroll(overlayList3);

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
      fireEvent.wheel(reopenedList, { deltaY: 120 });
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

  // Review #158/#159 (1): after resizing at the end and settling, expanding a message must not
  // yank the viewport back to the bottom, while a newly appended message still follows.
  it("Should stop end restore after layout settles so expanding a message does not yank to the bottom (#158-1)", async () => {
    const ROW_H = 120;
    const VIEWPORT_H = 640;
    let hostWidth = 600;
    let lastRowExtraHeight = 0;
    let shortMode = false;
    let rowCount = 21; // 3 marks * (1 moment + 6 items)
    const heightOf = (index: number, narrow = hostWidth < 960) => {
      const base = shortMode ? (narrow ? 320 : 100) : ROW_H;
      return index === rowCount - 1 ? base + lastRowExtraHeight : base;
    };
    const startOf = (index: number, narrow = hostWidth < 960) => {
      let y = 0;
      for (let i = 0; i < index; i += 1) y += heightOf(i, narrow);
      return y;
    };
    const totalHeight = (narrow = hostWidth < 960) => startOf(rowCount, narrow);
    const isOverlayElement = (el: HTMLElement) =>
      el.closest('[data-slot="resizable-drawer"]')?.getAttribute("data-mode") === "overlay";

    const origScrollTopDesc = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "scrollTop");
    const baseScrollTopDesc =
      origScrollTopDesc ?? Object.getOwnPropertyDescriptor(Element.prototype, "scrollTop");
    const scrollTopStore = new WeakMap<HTMLElement, number>();
    Object.defineProperty(HTMLElement.prototype, "scrollTop", {
      configurable: true,
      get() {
        if (this.getAttribute("data-testid") === "agent-message-list") {
          return scrollTopStore.get(this) ?? 0;
        }
        return baseScrollTopDesc?.get?.call(this) ?? 0;
      },
      set(value: number) {
        if (this.getAttribute("data-testid") === "agent-message-list") {
          const max = Math.max(0, this.scrollHeight - this.clientHeight);
          scrollTopStore.set(this, Math.min(Math.max(0, Number(value) || 0), max));
          return;
        }
        baseScrollTopDesc?.set?.call(this, value);
      },
    });
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(() => hostWidth);
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      return this.getAttribute("data-testid") === "agent-message-list" ? VIEWPORT_H : 0;
    });
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      return this.getAttribute("data-testid") === "agent-message-list"
        ? totalHeight(isOverlayElement(this))
        : 0;
    });
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this.hasAttribute("data-index")) {
        const index = Number(this.dataset.index);
        if (Number.isFinite(index)) return heightOf(index, isOverlayElement(this));
      }
      return 0;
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
          const narrow = isOverlayElement(vp);
          const h = heightOf(index, narrow);
          const top = startOf(index, narrow) - vp.scrollTop;
          return {
            top,
            bottom: top + h,
            left: 0,
            right: 540,
            width: 540,
            height: h,
            x: 0,
            y: top,
            toJSON: () => ({}),
          } as DOMRect;
        }
      }
      return origRect.call(this);
    });

    const observers = new Set<(entries?: ResizeObserverEntry[]) => void>();
    vi.stubGlobal(
      "ResizeObserver",
      class {
        private readonly callback: ResizeObserverCallback;
        private readonly elements = new Set<Element>();
        private readonly notify: () => void;
        constructor(callback: ResizeObserverCallback) {
          this.callback = callback;
          this.notify = () => {
            const entries = Array.from(this.elements).map(
              target =>
                ({
                  target,
                  contentRect: target.getBoundingClientRect(),
                  borderBoxSize: [
                    {
                      blockSize: target.getBoundingClientRect().height,
                      inlineSize: target.getBoundingClientRect().width,
                    },
                  ],
                }) as unknown as ResizeObserverEntry
            );
            this.callback(entries, this as unknown as ResizeObserver);
          };
        }
        observe(target: Element) {
          this.elements.add(target);
          observers.add(this.notify);
        }
        unobserve(target: Element) {
          this.elements.delete(target);
        }
        disconnect() {
          this.elements.clear();
          observers.delete(this.notify);
        }
      }
    );

    const messages = [0, 1, 2].flatMap(mark => [
      operatorPrompt(`op-e1-${mark}`, `Question ${mark}`, mark * 60_000),
      ...Array.from({ length: 6 }, (_, idx) =>
        incomingSessionMessage(
          `m-e1-${mark}-${idx}`,
          `Peer note ${mark}-${idx}`,
          mark * 60_000 + (idx + 1) * 1_000
        )
      ),
    ]);
    const store = sessionWindowDrawerLogic.createStore();

    try {
      const { rerender } = render(<RealDrawerHarness messages={messages} store={store} />);
      fireEvent.click(screen.getAllByTestId("agent-message-count")[0]!);
      const overlayList = await screen.findByTestId("agent-message-list");

      // Scroll to the bottom, then widen across 960 px so end restore runs.
      const bottomBefore = totalHeight() - VIEWPORT_H;
      fireEvent.wheel(overlayList, { deltaY: 200 });
      overlayList.scrollTop = bottomBefore;
      fireEvent.scroll(overlayList);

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

      const inlineList = screen.getByTestId("agent-message-list");
      await waitFor(() => {
        expect(inlineList.scrollTop).toBeGreaterThanOrEqual(bottomBefore - 40);
      });
      const flushFrames = async (count: number) => {
        for (let frame = 0; frame < count; frame += 1) {
          await new Promise<number>(resolve => requestAnimationFrame(resolve));
        }
      };
      // Advance past the bounded end-restore settle frames while layout is stable at the bottom.
      await flushFrames(6);
      const settledScrollTop = inlineList.scrollTop;

      // Expand the last message by +300 px (simulating clicking "Show more").
      lastRowExtraHeight = 300;
      act(() => {
        observers.forEach(notify => notify());
      });
      await flushFrames(3);

      // The viewport must stay where the reader was instead of yanking +300 px to the bottom.
      expect(Math.abs(inlineList.scrollTop - settledScrollTop)).toBeLessThanOrEqual(1);

      // Scroll back to the bottom, resize back to overlay, wait for end restore to settle,
      // and confirm a newly appended message still follows to the end.
      fireEvent.wheel(inlineList, { deltaY: 200 });
      inlineList.scrollTop = totalHeight() - VIEWPORT_H;
      fireEvent.scroll(inlineList);
      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });
      const overlayList2 = screen.getByTestId("agent-message-list");
      await waitFor(() => {
        expect(overlayList2.scrollTop).toBeGreaterThanOrEqual(totalHeight() - VIEWPORT_H - 40);
      });
      await flushFrames(6);

      const appended = incomingSessionMessage("m-e1-live", "New live arrival", 300_000);
      rowCount = 22;
      rerender(<RealDrawerHarness messages={[...messages, appended]} store={store} />);
      await waitFor(() => {
        expect(overlayList2.scrollTop).toBeGreaterThanOrEqual(totalHeight() - VIEWPORT_H - 40);
      });

      // Review #204 (1): remount into inline at the end (starting an "end" restore), then prepend
      // older rows while bottom measurement height grows before the end restore settles. The end
      // restore must stay active, reach the new end, and save atEnd=true.
      hostWidth = 1200;
      act(() => {
        observers.forEach(notify => notify());
      });
      const inlineListEndPrepend = document.querySelector<HTMLElement>(
        '[data-slot="resizable-drawer"][data-mode="inline"] [data-testid="agent-message-list"]'
      )!;
      expect(inlineListEndPrepend).not.toBeNull();
      const olderBeforeSettle = Array.from({ length: 5 }, (_, idx) =>
        incomingSessionMessage(`m-e1-old-${idx}`, `Older before settle ${idx}`, -(5 - idx) * 1_000)
      );
      rowCount = 27;
      lastRowExtraHeight = 700;
      const messagesWithOlderAndLive = [
        messages[0]!,
        ...olderBeforeSettle,
        ...messages.slice(1),
        appended,
      ];
      rerender(<RealDrawerHarness messages={messagesWithOlderAndLive} store={store} />);
      act(() => {
        observers.forEach(notify => notify());
      });
      await flushFrames(8);
      expect(inlineListEndPrepend.scrollTop).toBeGreaterThanOrEqual(
        totalHeight() - VIEWPORT_H - 40
      );
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
      });

      // Confirm saved atEnd stayed true: both a live append and a subsequent remount stay at end.
      const appended2 = incomingSessionMessage("m-e1-live-2", "Second live arrival", 360_000);
      rowCount = 28;
      rerender(
        <RealDrawerHarness messages={[...messagesWithOlderAndLive, appended2]} store={store} />
      );
      await waitFor(() => {
        expect(inlineListEndPrepend.scrollTop).toBeGreaterThanOrEqual(
          totalHeight() - VIEWPORT_H - 40
        );
      });
      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });
      const overlayList3 = screen.getByTestId("agent-message-list");
      await waitFor(() => {
        expect(overlayList3.scrollTop).toBeGreaterThanOrEqual(totalHeight() - VIEWPORT_H - 40);
      });

      // Review #166 (3): when a live message arrives after a jump while everything still fits
      // (scrollTop stays 0), live follow did not move the list, so narrowing into overflow must
      // replay the jump to A instead of opening at the bottom and losing A.
      act(() => {
        store.trigger.messagesHidden();
      });
      await waitFor(() => {
        expect(screen.queryByTestId("agent-message-list")).toBeNull();
      });

      shortMode = true;
      lastRowExtraHeight = 0;
      hostWidth = 1200;
      const shortMessages = [
        operatorPrompt("op-s", "Short talk", 0),
        incomingSessionMessage("m-s-0", "Target message A", 1_000),
        incomingSessionMessage("m-s-1", "Second short note", 2_000),
      ];
      rowCount = 3; // moment + 2 items = 300 px <= 640 px
      rerender(<RealDrawerHarness messages={shortMessages} store={store} />);
      const targetKeyA = 'in:["","","sess-billing","m-s-0"]';
      act(() => {
        store.trigger.messagesShown({ itemKey: targetKeyA, ring: true });
      });
      const inlineShort = await screen.findByTestId("agent-message-list");
      expect(inlineShort.scrollTop).toBe(0);

      // Append a message that still fits without overflow (400 px <= 640 px; scrollTop stays 0).
      // Review #174 (1): without a real scroll move, neither movedAfterJump nor visibleKey changes.
      const shortLive = incomingSessionMessage("m-s-live", "Still fits", 3_000);
      rowCount = 4;
      rerender(<RealDrawerHarness messages={[...shortMessages, shortLive]} store={store} />);
      await flushFrames(3);
      expect(inlineShort.scrollTop).toBe(0);
      expect(store.getSnapshot().context.messages.visibleKey).toBe(targetKeyA);

      // Narrow 1200 px -> 600 px so rows wrap taller and create overflow (1280 px > 640 px):
      // the jump to A must replay instead of jumping to the bottom (640 px) and losing A.
      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });
      const overlayShort = screen.getByTestId("agent-message-list");
      await flushFrames(4);
      const bubbleA = Array.from(
        overlayShort.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
      ).find(el => el.dataset.itemKey === targetKeyA);
      expect(bubbleA).not.toBeUndefined();
      expect(bubbleA!.getBoundingClientRect().top).toBeGreaterThanOrEqual(0);
      expect(overlayShort.scrollTop).toBeLessThanOrEqual(360);

      // Review #185/#186 (1): scroll away from the end while overflowing at 600 px, then widen
      // to 1200 px where the entire list fits (400 px <= 640 px) so the prior anchor offset is
      // unreachable. After the 30-frame restore budget finishes, the restore must finalize with
      // atEnd=true so a newly appended message that creates overflow is followed into view.
      fireEvent.wheel(overlayShort, { deltaY: 200 });
      overlayShort.scrollTop = 400;
      fireEvent.scroll(overlayShort);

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
      const inlineShort2 = screen.getByTestId("agent-message-list");
      await flushFrames(32);
      expect(inlineShort2.scrollTop).toBe(0);

      const shortOverflow = incomingSessionMessage("m-s-overflow", "Creates overflow", 4_000);
      rowCount = 5;
      lastRowExtraHeight = 300; // 4 * 100 + 400 = 800 px > 640 px -> maxScrollTop = 160 px
      rerender(
        <RealDrawerHarness messages={[...shortMessages, shortLive, shortOverflow]} store={store} />
      );
      await waitFor(() => {
        expect(inlineShort2.scrollTop).toBeGreaterThanOrEqual(totalHeight() - VIEWPORT_H - 40);
      });
    } finally {
      if (origScrollTopDesc) {
        Object.defineProperty(HTMLElement.prototype, "scrollTop", origScrollTopDesc);
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, "scrollTop");
      }
      vi.unstubAllGlobals();
    }
  });

  // Review #158/#161: restoring an anchor deep inside a long message whose height wraps across
  // widths must mount the row first, preserve its height fraction when top < 0, and preserve
  // exact pixel offset when top >= 0.
  it("Should mount long anchors first and preserve height fraction across width changes (#158-2/#161)", async () => {
    const VIEWPORT_H = 640;
    let longRowIndex = 25; // past initial scrollTop=0 overscan window so remount hits the unmounted path
    let totalItems = 60; // enough following rows so naive offset restore overshoots past overscan
    let hostWidth = 1200;
    let listWidthOverride: number | null = null;
    let shortHeightOverride: number | null = null;
    let longHeightOverride: number | null = null;
    let perfNowOffset = 0;

    const STICKY_MOMENT_H = 36;
    const CLAMPED_H = 176;
    const uncappedViewports = new WeakSet<HTMLElement>();
    let viewportScrollHeightCap: number | null = null;
    const listWidth = () => listWidthOverride ?? (hostWidth < 960 ? 390 : 540);
    const shortHeight = () => shortHeightOverride ?? (hostWidth < 960 ? 140 : 120);
    const longHeight = () => longHeightOverride ?? (hostWidth < 960 ? 2600 : 1600);
    const isLongRowClamped = () => {
      const body = document.querySelector<HTMLElement>(
        `[data-index="${longRowIndex}"] [data-testid="agent-message-body"]`
      );
      return body ? body.hasAttribute("data-clamped") : true;
    };
    const rowHeight = (index: number) =>
      index === 0
        ? STICKY_MOMENT_H
        : index === longRowIndex
          ? isLongRowClamped()
            ? CLAMPED_H
            : longHeight()
          : shortHeight();
    const rowStart = (index: number) => {
      let y = 0;
      for (let i = 0; i < index; i += 1) y += rowHeight(i);
      return y;
    };
    const totalHeight = () => rowStart(totalItems + 1);

    const origScrollTopDesc = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "scrollTop");
    const baseScrollTopDesc =
      origScrollTopDesc ?? Object.getOwnPropertyDescriptor(Element.prototype, "scrollTop");
    const scrollTopStore = new WeakMap<HTMLElement, number>();
    Object.defineProperty(HTMLElement.prototype, "scrollTop", {
      configurable: true,
      get() {
        if (this.getAttribute("data-testid") === "agent-message-list") {
          return scrollTopStore.get(this) ?? 0;
        }
        return baseScrollTopDesc?.get?.call(this) ?? 0;
      },
      set(value: number) {
        if (this.getAttribute("data-testid") === "agent-message-list") {
          const max = Math.max(0, this.scrollHeight - this.clientHeight);
          scrollTopStore.set(this, Math.min(Math.max(0, Number(value) || 0), max));
          return;
        }
        baseScrollTopDesc?.set?.call(this, value);
      },
    });
    const origPerfNow = performance.now.bind(performance);
    vi.spyOn(performance, "now").mockImplementation(() => origPerfNow() + perfNowOffset);
    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      return this.getAttribute("data-testid") === "agent-message-list" ? listWidth() : hostWidth;
    });
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      return this.getAttribute("data-testid") === "agent-message-list" ? VIEWPORT_H : 0;
    });
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this.getAttribute("data-testid") === "agent-message-list") {
        const full = totalHeight();
        return viewportScrollHeightCap === null || uncappedViewports.has(this)
          ? full
          : Math.min(full, viewportScrollHeightCap);
      }
      if (this.getAttribute("data-testid") === "agent-message-body") {
        const rowEl = this.closest<HTMLElement>("[data-index]");
        if (rowEl && Number(rowEl.dataset.index) === longRowIndex) return longHeight();
      }
      return 0;
    });
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this.hasAttribute("data-index")) {
        const index = Number(this.dataset.index);
        if (Number.isFinite(index)) return rowHeight(index);
      }
      return 0;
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
    const rowLayoutTop = (rowEl: HTMLElement): number => {
      const content = rowEl.parentElement;
      const index = Number(rowEl.dataset.index);
      if (!content) return rowStart(index);
      let y = Number.parseFloat(content.style.paddingTop) || 0;
      for (const child of Array.from(content.children)) {
        if (child === rowEl) return y;
        if (!(child instanceof HTMLElement)) continue;
        if (child.dataset.testid === "agent-message-virtual-gap") {
          y += Number.parseFloat(child.style.height) || 0;
        } else if (child.hasAttribute("data-index")) {
          const childIndex = Number(child.dataset.index);
          if (Number.isFinite(childIndex)) y += rowHeight(childIndex);
        }
      }
      return rowStart(index);
    };
    const origRect = HTMLElement.prototype.getBoundingClientRect;
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this.getAttribute("data-testid") === "agent-message-list") {
        const w = listWidth();
        return {
          top: 0,
          bottom: VIEWPORT_H,
          left: 0,
          right: w,
          width: w,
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
          const h = rowHeight(index);
          const w = listWidth();
          const rawTop = rowLayoutTop(rowEl) - vp.scrollTop;
          const top = index === 0 ? Math.max(0, rawTop) : rawTop;
          return {
            top,
            bottom: top + h,
            left: 0,
            right: w,
            width: w,
            height: h,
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
        private readonly callback: ResizeObserverCallback;
        private readonly elements = new Set<Element>();
        private readonly notify: () => void;
        constructor(callback: ResizeObserverCallback) {
          this.callback = callback;
          this.notify = () => {
            const entries = Array.from(this.elements).map(target => {
              const rect = target.getBoundingClientRect();
              return {
                target,
                contentRect: rect,
                borderBoxSize: [{ blockSize: rect.height, inlineSize: rect.width }],
              } as unknown as ResizeObserverEntry;
            });
            this.callback(entries, this as unknown as ResizeObserver);
          };
        }
        observe(target: Element) {
          this.elements.add(target);
          observers.add(this.notify);
          queueMicrotask(() => {
            if (!this.elements.has(target)) return;
            const rect = target.getBoundingClientRect();
            this.callback(
              [
                {
                  target,
                  contentRect: rect,
                  borderBoxSize: [{ blockSize: rect.height, inlineSize: rect.width }],
                } as unknown as ResizeObserverEntry,
              ],
              this as unknown as ResizeObserver
            );
          });
        }
        unobserve(target: Element) {
          this.elements.delete(target);
        }
        disconnect() {
          this.elements.clear();
          observers.delete(this.notify);
        }
      }
    );

    const messages = [
      operatorPrompt("op-long", "Inspect long note", 0),
      ...Array.from({ length: totalItems }, (_, idx) =>
        incomingSessionMessage(
          `m-long-${idx}`,
          idx === longRowIndex - 1
            ? "Long report start\n".repeat(35) + "Deep match line near bottom"
            : `Short follow note ${idx}`,
          (idx + 1) * 1_000
        )
      ),
    ];
    const store = sessionWindowDrawerLogic.createStore();

    try {
      const { rerender } = render(<RealDrawerHarness messages={messages} store={store} />);
      const mark0Button = screen.getAllByTestId("agent-message-count")[0]!;
      fireEvent.click(mark0Button);
      const inlineList1 = await screen.findByTestId("agent-message-list");

      // First bring the long message into view without Find: it starts clamped at 176 px.
      fireEvent.wheel(inlineList1, { deltaY: 200 });
      inlineList1.scrollTop = 1700;
      fireEvent.scroll(inlineList1);
      let longItemKey = "";
      await waitFor(() => {
        const longBubble = Array.from(
          inlineList1.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey?.includes(`m-long-${longRowIndex - 1}`));
        expect(longBubble).not.toBeUndefined();
        longItemKey = longBubble!.dataset.itemKey!;
        const body = longBubble!.querySelector<HTMLElement>('[data-testid="agent-message-body"]');
        expect(body).toHaveAttribute("data-clamped", "true");
      });

      // Review #166 (1): open "Show more" without Find so the bubble expands to 1600 px.
      const expandButton = Array.from(
        inlineList1.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
      )
        .find(el => el.dataset.itemKey === longItemKey)!
        .querySelector<HTMLElement>('[data-testid="agent-message-clamp-toggle"]')!;
      fireEvent.click(expandButton);
      await waitFor(() => {
        const longBubble = Array.from(
          inlineList1.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === longItemKey)!;
        expect(
          longBubble.querySelector<HTMLElement>('[data-testid="agent-message-body"]')
        ).not.toHaveAttribute("data-clamped");
      });
      act(() => {
        observers.forEach(notify => notify());
      });

      // Now scroll to 80% down the expanded 1600 px message so its top sits at -1280 px.
      const expandedLongBubble = Array.from(
        inlineList1.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
      ).find(el => el.dataset.itemKey === longItemKey)!;
      const expandedLongRow = expandedLongBubble.closest<HTMLElement>("[data-index]")!;
      const deepScrollTop = rowLayoutTop(expandedLongRow) + 1280;
      fireEvent.wheel(inlineList1, { deltaY: 200 });
      inlineList1.scrollTop = deepScrollTop;
      fireEvent.scroll(inlineList1);

      await waitFor(() => {
        const longBubble = Array.from(
          inlineList1.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === longItemKey);
        expect(longBubble).not.toBeUndefined();
        expect(longBubble!.getBoundingClientRect().top).toBe(-1280);
      });

      // Review #188: before the host crosses 960 px and unmounts the inline body, the viewport
      // narrows, the expanded bubble grows taller, and virtualizer/browser adjustments shift
      // scrollTop without a reader gesture. Neither layout effects nor gesture-less scrolls at a
      // different width may overwrite the saved 0.80 height fraction.
      perfNowOffset += 1_000;
      listWidthOverride = 272;
      longHeightOverride = 4000;
      inlineList1.scrollTop += 140;
      fireEvent.scroll(inlineList1);
      act(() => {
        observers.forEach(notify => notify());
      });
      expect(screen.getByTestId("agent-message-list")).toBe(inlineList1);

      // Narrow 1200 px -> 600 px (inline -> overlay, height 1600 -> 2600): simulate real browser
      // clamping while scrollHeight is still pre-measurement (4200 px -> maxScrollTop 3560 < 5476)
      // for several frames after mount. The bubble must stay expanded, keep restore pending without
      // consuming passes or committing the clamped position, and land at 0.80 (-2080 px) once
      // scrollHeight grows (#179/#180).
      listWidthOverride = null;
      longHeightOverride = null;
      uncappedViewports.add(inlineList1);
      viewportScrollHeightCap = 4200;
      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });

      const flushFrames = async (count: number) => {
        for (let frame = 0; frame < count; frame += 1) {
          await new Promise<number>(resolve => requestAnimationFrame(resolve));
        }
      };

      const overlayList = screen.getByTestId("agent-message-list");
      await flushFrames(2);
      expect(overlayList.scrollTop).toBe(4200 - VIEWPORT_H);

      // Review #185/#186 (2): older history arriving while the anchor restore is still pending
      // must keep the pending anchor and its 0.80 height fraction rather than falling back to the
      // old width's -1280 px pixel offset (49% of 2600 px).
      const olderPage = Array.from({ length: 6 }, (_, idx) =>
        incomingSessionMessage(`m-long-older-${idx}`, `Older context ${idx}`, -(6 - idx) * 1_000)
      );
      longRowIndex += olderPage.length;
      totalItems += olderPage.length;
      const messagesWithOlder = [messages[0]!, ...olderPage, ...messages.slice(1)];
      rerender(<RealDrawerHarness messages={messagesWithOlder} store={store} />);
      await flushFrames(2);
      expect(overlayList.scrollTop).toBe(4200 - VIEWPORT_H);

      viewportScrollHeightCap = null;
      await waitFor(() => {
        const restored = Array.from(
          overlayList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === longItemKey);
        expect(restored).not.toBeUndefined();
        expect(
          restored!.querySelector<HTMLElement>('[data-testid="agent-message-body"]')
        ).not.toHaveAttribute("data-clamped");
        expect(Math.abs(restored!.getBoundingClientRect().top - -2080)).toBeLessThanOrEqual(2);
      });

      // Review #188 (reverse direction): before the overlay unmounts on widening, its viewport
      // widens, the expanded bubble shrinks, and scrollTop shifts without a reader gesture. The
      // saved 0.80 height fraction must survive untouched.
      perfNowOffset += 1_000;
      listWidthOverride = 1335;
      longHeightOverride = 1100;
      overlayList.scrollTop = Math.max(0, overlayList.scrollTop - 90);
      fireEvent.scroll(overlayList);
      act(() => {
        observers.forEach(notify => notify());
      });
      expect(screen.getByTestId("agent-message-list")).toBe(overlayList);

      // Widen 600 px -> 1200 px (overlay -> inline, height 2600 -> 1600): also cap scrollHeight
      // below rowStart(25) for 3 frames so initial mount-to-start is clamped too; stays open and
      // lands at 0.80 (-1280 px) once scrollHeight grows.
      listWidthOverride = null;
      longHeightOverride = null;
      uncappedViewports.add(overlayList);
      viewportScrollHeightCap = 2400;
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
      await flushFrames(3);
      expect(inlineList2.scrollTop).toBe(2400 - VIEWPORT_H);

      viewportScrollHeightCap = null;
      await waitFor(() => {
        const restored = Array.from(
          inlineList2.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === longItemKey);
        expect(restored).not.toBeUndefined();
        expect(
          restored!.querySelector<HTMLElement>('[data-testid="agent-message-body"]')
        ).not.toHaveAttribute("data-clamped");
        expect(Math.abs(restored!.getBoundingClientRect().top - -1280)).toBeLessThanOrEqual(2);
      });

      // When the first visible anchor top sits at or below the viewport top (>= 0, here +24 px
      // under the 36 px sticky moment so row 24 is hidden behind it), keep the exact pixel offset.
      const restoredInlineBubble = Array.from(
        inlineList2.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
      ).find(el => el.dataset.itemKey === longItemKey)!;
      const restoredInlineRow = restoredInlineBubble.closest<HTMLElement>("[data-index]")!;
      fireEvent.wheel(inlineList2, { deltaY: -120 });
      inlineList2.scrollTop = rowLayoutTop(restoredInlineRow) - 24;
      fireEvent.scroll(inlineList2);
      await waitFor(() => {
        const longBubble = Array.from(
          inlineList2.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === longItemKey);
        expect(longBubble).not.toBeUndefined();
        expect(longBubble!.getBoundingClientRect().top).toBe(24);
      });

      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });

      const overlayList2 = screen.getByTestId("agent-message-list");
      await waitFor(() => {
        const restored = Array.from(
          overlayList2.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === longItemKey);
        expect(restored).not.toBeUndefined();
        expect(Math.abs(restored!.getBoundingClientRect().top - 24)).toBeLessThanOrEqual(2);
      });

      // Closing the drawer resets its disclosure choices so reopening starts clamped again.
      act(() => {
        store.trigger.messagesHidden();
      });
      await waitFor(() => {
        expect(screen.queryByTestId("agent-message-list")).toBeNull();
      });
      act(() => {
        store.trigger.messagesShown({ itemKey: longItemKey, ring: false });
      });
      const reopenedList = await screen.findByTestId("agent-message-list");
      await waitFor(() => {
        expect(reopenedList.scrollTop).toBeGreaterThan(0);
      });
      fireEvent.scroll(reopenedList);
      await waitFor(() => {
        const reopenedBubble = Array.from(
          reopenedList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === longItemKey);
        expect(reopenedBubble).not.toBeUndefined();
        expect(
          reopenedBubble!.querySelector<HTMLElement>('[data-testid="agent-message-body"]')
        ).toHaveAttribute("data-clamped", "true");
      });

      // Expand again and switch session: switching session also resets drawer disclosure choices.
      fireEvent.click(
        Array.from(
          reopenedList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        )
          .find(el => el.dataset.itemKey === longItemKey)!
          .querySelector<HTMLElement>('[data-testid="agent-message-clamp-toggle"]')!
      );
      rerender(
        <RealDrawerHarness messages={messagesWithOlder} store={store} sessionId="sess-other" />
      );
      await waitFor(() => {
        expect(screen.queryByTestId("agent-message-list")).toBeNull();
      });
      act(() => {
        store.trigger.messagesShown({ itemKey: longItemKey, ring: false });
      });
      const switchedList = await screen.findByTestId("agent-message-list");
      await waitFor(() => {
        expect(switchedList.scrollTop).toBeGreaterThan(0);
      });
      fireEvent.scroll(switchedList);
      await waitFor(() => {
        const switchedBubble = Array.from(
          switchedList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === longItemKey);
        expect(switchedBubble).not.toBeUndefined();
        expect(
          switchedBubble!.querySelector<HTMLElement>('[data-testid="agent-message-body"]')
        ).toHaveAttribute("data-clamped", "true");
      });

      // Review #194/#195: while staying inline at the end of a short list, dragging the divider
      // changes only the drawer width. Opening "Show more" via pointer press or keyboard Enter
      // must accept the new width so atEnd recalculates to false and a live append does not yank
      // the reader to the bottom.
      const runInlineWidthExpandFlow = async (activation: "pointer" | "keyboard") => {
        act(() => {
          store.trigger.messagesHidden();
        });
        await waitFor(() => {
          expect(screen.queryByTestId("agent-message-list")).toBeNull();
        });

        hostWidth = 1200;
        listWidthOverride = 540;
        longRowIndex = 1;
        totalItems = 2;
        const shortInlineMessages = [
          operatorPrompt(`op-short-${activation}`, "Short inline talk", 0),
          incomingSessionMessage(
            `m-short-long-${activation}`,
            "Long report start\n".repeat(35) + "Tail line below fold",
            1_000
          ),
          incomingSessionMessage(`m-short-tail-${activation}`, "Short follow note", 2_000),
        ];
        const shortLongKey = `in:["","","sess-billing","m-short-long-${activation}"]`;
        rerender(
          <RealDrawerHarness
            messages={shortInlineMessages}
            store={store}
            sessionId={`sess-inline-${activation}`}
          />
        );
        act(() => {
          store.trigger.messagesShown({ itemKey: shortLongKey, ring: false });
        });

        const inlineList = await screen.findByTestId("agent-message-list");
        await waitFor(() => {
          expect(
            document.querySelector('[data-slot="resizable-drawer"][data-mode="inline"]')
          ).not.toBeNull();
          const longBubble = Array.from(
            inlineList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
          ).find(el => el.dataset.itemKey === shortLongKey);
          expect(longBubble).not.toBeUndefined();
          expect(
            longBubble!.querySelector<HTMLElement>('[data-testid="agent-message-body"]')
          ).toHaveAttribute("data-clamped", "true");
        });
        expect(inlineList.scrollTop).toBe(0);

        // Change only the inline drawer width (simulating dragging the divider without crossing 960 px).
        listWidthOverride = activation === "pointer" ? 420 : 460;
        act(() => {
          observers.forEach(notify => notify());
        });
        expect(screen.getByTestId("agent-message-list")).toBe(inlineList);

        const toggleBtn = Array.from(
          inlineList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        )
          .find(el => el.dataset.itemKey === shortLongKey)!
          .querySelector<HTMLElement>('[data-testid="agent-message-clamp-toggle"]')!;

        if (activation === "pointer") {
          fireEvent.pointerDown(toggleBtn);
          fireEvent.click(toggleBtn);
        } else {
          toggleBtn.focus();
          fireEvent.keyDown(toggleBtn, { key: "Enter" });
          fireEvent.click(toggleBtn);
        }

        await waitFor(() => {
          const longBubble = Array.from(
            inlineList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
          ).find(el => el.dataset.itemKey === shortLongKey)!;
          expect(
            longBubble.querySelector<HTMLElement>('[data-testid="agent-message-body"]')
          ).not.toHaveAttribute("data-clamped");
        });
        act(() => {
          observers.forEach(notify => notify());
        });
        await flushFrames(2);
        expect(inlineList.scrollTop).toBe(0);

        const liveArrival = incomingSessionMessage(
          `m-short-live-${activation}`,
          "New arrival while reading expanded message",
          3_000
        );
        totalItems = 3;
        rerender(
          <RealDrawerHarness
            messages={[...shortInlineMessages, liveArrival]}
            store={store}
            sessionId={`sess-inline-${activation}`}
          />
        );
        await flushFrames(2);
        expect(inlineList.scrollTop).toBe(0);
      };

      await runInlineWidthExpandFlow("pointer");
      await runInlineWidthExpandFlow("keyboard");

      // Review #199 (2) + #204 (2): reader is above the end in a narrower inline drawer; widening
      // while staying inline makes the full list fit. Adding a message that STILL fits must NOT
      // overwrite saved atEnd=true (so crossing 960 px restores the earlier anchor), while keeping
      // nearEndNow=true so a later overflowing message is still followed.
      act(() => {
        store.trigger.messagesHidden();
      });
      await waitFor(() => {
        expect(screen.queryByTestId("agent-message-list")).toBeNull();
      });
      hostWidth = 1200;
      listWidthOverride = 360;
      shortHeightOverride = 220;
      longRowIndex = -1;
      totalItems = 4; // 36 + 4 * 220 = 916 px > 640 px
      const inlineWidenMessages = [
        operatorPrompt("op-widen", "Widen inline talk", 0),
        ...Array.from({ length: 4 }, (_, idx) =>
          incomingSessionMessage(`m-widen-${idx}`, `Widen note ${idx}`, (idx + 1) * 1_000)
        ),
      ];
      const widenAnchorKey = 'in:["","","sess-billing","m-widen-0"]';
      rerender(
        <RealDrawerHarness
          messages={inlineWidenMessages}
          store={store}
          sessionId="sess-inline-widen"
        />
      );
      act(() => {
        store.trigger.messagesShown({
          itemKey: widenAnchorKey,
          ring: false,
        });
      });
      const inlineWidenList = await screen.findByTestId("agent-message-list");
      fireEvent.wheel(inlineWidenList, { deltaY: 100 });
      inlineWidenList.scrollTop = 100;
      fireEvent.scroll(inlineWidenList);
      await waitFor(() => {
        const bubble = Array.from(
          inlineWidenList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === widenAnchorKey);
        expect(bubble).not.toBeUndefined();
        expect(bubble!.getBoundingClientRect().top).toBe(STICKY_MOMENT_H - 100);
      });

      // Widen inline so all 4 messages now fit (36 + 4 * 110 = 476 px <= 640 px).
      perfNowOffset += 1_000;
      listWidthOverride = 580;
      shortHeightOverride = 110;
      inlineWidenList.scrollTop = 0;
      fireEvent.scroll(inlineWidenList);
      act(() => {
        observers.forEach(notify => notify());
      });
      await flushFrames(2);
      expect(screen.getByTestId("agent-message-list")).toBe(inlineWidenList);
      expect(inlineWidenList.scrollTop).toBe(0);

      // Append a message that STILL fits (36 + 5 * 110 = 586 px <= 640 px): list does not move,
      // so saved atEnd must stay false while nearEndNow stays true.
      const widenFit = incomingSessionMessage("m-widen-fit", "Still fits", 9_000);
      totalItems = 5;
      const inlineWidenWithFit = [...inlineWidenMessages, widenFit];
      rerender(
        <RealDrawerHarness
          messages={inlineWidenWithFit}
          store={store}
          sessionId="sess-inline-widen"
        />
      );
      await flushFrames(2);
      expect(inlineWidenList.scrollTop).toBe(0);

      // Cross 960 px into overlay where rows overflow again (36 + 5 * 220 = 1136 px > 640 px):
      // must restore the earlier m-widen-0 anchor (~100 px) instead of jumping to the end (496 px).
      hostWidth = 600;
      listWidthOverride = null;
      shortHeightOverride = 220;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });
      const overlayWidenList = screen.getByTestId("agent-message-list");
      await waitFor(() => {
        const bubble = Array.from(
          overlayWidenList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === widenAnchorKey);
        expect(bubble).not.toBeUndefined();
        expect(Math.abs(overlayWidenList.scrollTop - 100)).toBeLessThanOrEqual(4);
      });

      // Return to narrow inline (overflowing, atEnd=false), widen inline so all 5 fit, append
      // another fitting message, then append an overflowing message: must still follow to the end.
      hostWidth = 1200;
      listWidthOverride = 360;
      shortHeightOverride = 220;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="inline"]')
        ).not.toBeNull();
      });
      const inlineWidenList2 = screen.getByTestId("agent-message-list");
      await waitFor(() => {
        expect(Math.abs(inlineWidenList2.scrollTop - 100)).toBeLessThanOrEqual(4);
      });

      perfNowOffset += 1_000;
      listWidthOverride = 580;
      shortHeightOverride = 100; // 36 + 5 * 100 = 536 px <= 640 px
      inlineWidenList2.scrollTop = 0;
      fireEvent.scroll(inlineWidenList2);
      act(() => {
        observers.forEach(notify => notify());
      });
      await flushFrames(2);
      expect(inlineWidenList2.scrollTop).toBe(0);

      const widenFit2 = incomingSessionMessage("m-widen-fit-2", "Also fits", 9_500);
      totalItems = 6; // 36 + 6 * 100 = 636 px <= 640 px
      const inlineWidenWithFit2 = [...inlineWidenWithFit, widenFit2];
      rerender(
        <RealDrawerHarness
          messages={inlineWidenWithFit2}
          store={store}
          sessionId="sess-inline-widen"
        />
      );
      await flushFrames(2);
      expect(inlineWidenList2.scrollTop).toBe(0);

      const widenLive = incomingSessionMessage("m-widen-live", "Creates overflow", 10_000);
      totalItems = 7; // 36 + 7 * 100 = 736 px > 640 px
      rerender(
        <RealDrawerHarness
          messages={[...inlineWidenWithFit2, widenLive]}
          store={store}
          sessionId="sess-inline-widen"
        />
      );
      expect(totalHeight()).toBe(736);
      await waitFor(() => {
        expect(inlineWidenList2.scrollTop).toBeGreaterThanOrEqual(totalHeight() - VIEWPORT_H - 40);
      });

      // Review #199 (3): while the reader holds the scrollbar pointer and older messages arrive
      // with delayed measurements, a browser scroll event at the restore's own scrollTop must not
      // cancel the pending restore; a later scroll at a different value must cancel it.
      act(() => {
        store.trigger.messagesHidden();
      });
      await waitFor(() => {
        expect(screen.queryByTestId("agent-message-list")).toBeNull();
      });
      hostWidth = 1200;
      listWidthOverride = 540;
      shortHeightOverride = null;
      longHeightOverride = null;
      longRowIndex = -1;
      totalItems = 15; // 36 + 15 * 120 = 1836 px
      const holdBaseMessages = [
        operatorPrompt("op-hold", "Hold scrollbar talk", 0),
        ...Array.from({ length: 15 }, (_, idx) =>
          incomingSessionMessage(`m-hold-${idx}`, `Hold note ${idx}`, (idx + 1) * 1_000)
        ),
      ];
      const holdAnchorKey = 'in:["","","sess-billing","m-hold-4"]';
      rerender(
        <RealDrawerHarness messages={holdBaseMessages} store={store} sessionId="sess-hold" />
      );
      act(() => {
        store.trigger.messagesShown({
          itemKey: 'in:["","","sess-billing","m-hold-0"]',
          ring: false,
        });
      });
      const holdList = await screen.findByTestId("agent-message-list");
      fireEvent.wheel(holdList, { deltaY: 200 });
      holdList.scrollTop = rowStart(5); // 516 px -> m-hold-4 at top = 0
      fireEvent.scroll(holdList);
      await waitFor(() => {
        const anchorBubble = Array.from(
          holdList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === holdAnchorKey);
        expect(anchorBubble).not.toBeUndefined();
        expect(anchorBubble!.getBoundingClientRect().top).toBe(0);
      });

      // Hold the scrollbar pointer, delay measurements, prepend 5 older messages, and deliver the
      // browser's delayed scroll event at the exact scrollTop written by the restore (660 px).
      fireEvent.pointerDown(holdList);
      viewportScrollHeightCap = 1300; // maxScrollTop = 660 < rowStart(10) = 1116
      const holdOlder1 = Array.from({ length: 5 }, (_, idx) =>
        incomingSessionMessage(`m-hold-old1-${idx}`, `Older batch 1 #${idx}`, -(5 - idx) * 1_000)
      );
      totalItems = 20;
      const holdWithOlder1 = [holdBaseMessages[0]!, ...holdOlder1, ...holdBaseMessages.slice(1)];
      rerender(<RealDrawerHarness messages={holdWithOlder1} store={store} sessionId="sess-hold" />);
      expect(holdList.scrollTop).toBe(1300 - VIEWPORT_H);
      fireEvent.scroll(holdList); // restore echo while pointerHeld === true

      // Release delayed measurements: restore must still complete and keep m-hold-4 at top = 0.
      viewportScrollHeightCap = null;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        const anchorBubble = Array.from(
          holdList.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
        ).find(el => el.dataset.itemKey === holdAnchorKey);
        expect(anchorBubble).not.toBeUndefined();
        expect(Math.abs(anchorBubble!.getBoundingClientRect().top)).toBeLessThanOrEqual(2);
      });

      // Second prepend while pointer is still held: echo scroll stays ignored, then a reader
      // scroll to a different scrollTop (20 px) must cancel the pending restore.
      viewportScrollHeightCap = 1900; // maxScrollTop = 1260 < rowStart(15) = 1716
      const holdOlder2 = Array.from({ length: 5 }, (_, idx) =>
        incomingSessionMessage(`m-hold-old2-${idx}`, `Older batch 2 #${idx}`, -(10 - idx) * 1_000)
      );
      totalItems = 25;
      const holdWithOlder2 = [holdBaseMessages[0]!, ...holdOlder2, ...holdWithOlder1.slice(1)];
      rerender(<RealDrawerHarness messages={holdWithOlder2} store={store} sessionId="sess-hold" />);
      expect(holdList.scrollTop).toBe(1900 - VIEWPORT_H);
      fireEvent.scroll(holdList); // echo ignored
      holdList.scrollTop = 20;
      fireEvent.scroll(holdList); // real reader drag at different value -> cancels restore

      viewportScrollHeightCap = null;
      act(() => {
        observers.forEach(notify => notify());
      });
      await flushFrames(5);
      expect(holdList.scrollTop).toBe(20);
      fireEvent.pointerUp(document.body);
    } finally {
      if (origScrollTopDesc) {
        Object.defineProperty(HTMLElement.prototype, "scrollTop", origScrollTopDesc);
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, "scrollTop");
      }
      vi.unstubAllGlobals();
    }
  });

  // Review #161/#163: when the reader has not moved after a jump, remounting across the
  // breakpoint replays Find alignment (whether pending or finished) so the match stays in view
  // at both widths; once the reader scrolls, remount preserves their scrolled position instead.
  it("Should replay pending or finished Find across resizes until the reader scrolls (#158-3/#161)", async () => {
    const SHORT_H = 120;
    const CLAMPED_H = 176;
    const VIEWPORT_H = 640;
    const TARGET_ROW_INDEX = 2; // moment (0), item 0 (1), long target item 1 (2)
    let hostWidth = 600;
    let rangeReady = false;

    const longHeight = () => (hostWidth < 960 ? 2600 : 1600);
    const matchAbsTop = () => SHORT_H + SHORT_H + (hostWidth < 960 ? 2200 : 1300);
    const isTargetRowClamped = () => {
      const body = document.querySelector<HTMLElement>(
        `[data-index="${TARGET_ROW_INDEX}"] [data-testid="agent-message-body"]`
      );
      return body ? body.hasAttribute("data-clamped") : false;
    };
    const rowHeight = (index: number) =>
      index === TARGET_ROW_INDEX ? (isTargetRowClamped() ? CLAMPED_H : longHeight()) : SHORT_H;
    const rowStart = (index: number) => {
      let y = 0;
      for (let i = 0; i < index; i += 1) y += rowHeight(i);
      return y;
    };
    const totalHeight = () => rowStart(15);

    vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockImplementation(() => hostWidth);
    vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      return this.getAttribute("data-testid") === "agent-message-list" ? VIEWPORT_H : 0;
    });
    vi.spyOn(HTMLElement.prototype, "scrollHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this.getAttribute("data-testid") === "agent-message-list") return totalHeight();
      if (this.getAttribute("data-testid") === "agent-message-body") {
        const rowEl = this.closest<HTMLElement>("[data-index]");
        if (rowEl && Number(rowEl.dataset.index) === TARGET_ROW_INDEX) return longHeight();
      }
      return 0;
    });
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(function (
      this: HTMLElement
    ) {
      if (this.hasAttribute("data-index")) {
        const index = Number(this.dataset.index);
        if (Number.isFinite(index)) return rowHeight(index);
      }
      return 0;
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
          const h = rowHeight(index);
          const top = rowStart(index) - vp.scrollTop;
          return {
            top,
            bottom: top + h,
            left: 0,
            right: 540,
            width: 540,
            height: h,
            x: 0,
            y: top,
            toJSON: () => ({}),
          } as DOMRect;
        }
      }
      return origRect.call(this);
    });
    vi.spyOn(Range.prototype, "getBoundingClientRect").mockImplementation(() => {
      if (!rangeReady) {
        return {
          top: 0,
          bottom: 0,
          left: 0,
          right: 0,
          width: 0,
          height: 0,
          x: 0,
          y: 0,
          toJSON: () => ({}),
        } as DOMRect;
      }
      const list = document.querySelector<HTMLElement>('[data-testid="agent-message-list"]');
      const top = matchAbsTop() - (list?.scrollTop ?? 0);
      return {
        top,
        bottom: top + 16,
        left: 20,
        right: 180,
        width: 160,
        height: 16,
        x: 20,
        y: top,
        toJSON: () => ({}),
      } as DOMRect;
    });

    const observers = new Set<() => void>();
    vi.stubGlobal(
      "ResizeObserver",
      class {
        private readonly callback: ResizeObserverCallback;
        private readonly elements = new Set<Element>();
        private readonly notify: () => void;
        constructor(callback: ResizeObserverCallback) {
          this.callback = callback;
          this.notify = () => {
            const entries = Array.from(this.elements).map(target => {
              const rect = target.getBoundingClientRect();
              return {
                target,
                contentRect: rect,
                borderBoxSize: [{ blockSize: rect.height, inlineSize: rect.width }],
              } as unknown as ResizeObserverEntry;
            });
            this.callback(entries, this as unknown as ResizeObserver);
          };
        }
        observe(target: Element) {
          this.elements.add(target);
          observers.add(this.notify);
          queueMicrotask(() => {
            if (!this.elements.has(target)) return;
            const rect = target.getBoundingClientRect();
            this.callback(
              [
                {
                  target,
                  contentRect: rect,
                  borderBoxSize: [{ blockSize: rect.height, inlineSize: rect.width }],
                } as unknown as ResizeObserverEntry,
              ],
              this as unknown as ResizeObserver
            );
          });
        }
        unobserve(target: Element) {
          this.elements.delete(target);
        }
        disconnect() {
          this.elements.clear();
          observers.delete(this.notify);
        }
      }
    );

    const messages = [
      operatorPrompt("op-find-remount", "Find across resize", 0),
      incomingSessionMessage("m-fr-0", "Leading note", 1_000),
      incomingSessionMessage(
        "m-fr-1",
        "Intro line\n".repeat(30) + "Verify quasarbudget threshold",
        2_000
      ),
      ...Array.from({ length: 12 }, (_, idx) =>
        incomingSessionMessage(`m-fr-tail-${idx}`, `Trailing note ${idx}`, (idx + 3) * 1_000)
      ),
    ];
    const store = sessionWindowDrawerLogic.createStore();

    try {
      render(<RealDrawerHarness messages={messages} store={store} />);
      const targetItemKey = 'in:["","","sess-billing","m-fr-1"]';

      // Open Find on m-fr-1 while range measurements are not ready yet (height 0).
      act(() => {
        store.trigger.messagesShown({
          itemKey: targetItemKey,
          ring: true,
          needles: ["quasarbudget"],
        });
      });
      await screen.findByTestId("agent-message-list");

      // Resize 600 px -> 1200 px before the first valid Find measurement completes.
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

      // Now range geometry becomes ready: the remounted body replays pending Find into view.
      rangeReady = true;
      const inlineList1 = screen.getByTestId("agent-message-list");
      await waitFor(() => {
        const matchTop = matchAbsTop() - inlineList1.scrollTop;
        expect(matchTop).toBeGreaterThanOrEqual(0);
        expect(matchTop + 16).toBeLessThanOrEqual(VIEWPORT_H);
      });

      const flushFrames = async (count: number) => {
        for (let frame = 0; frame < count; frame += 1) {
          await new Promise<number>(resolve => requestAnimationFrame(resolve));
        }
      };
      // Let Find alignment finish without any reader scroll.
      await flushFrames(8);

      // Resize 1200 px -> 600 px: bubble wraps taller (match moves to 2440 px). While the
      // remounted overlay is still measuring the long row, simulate the browser clamping scrollTop
      // to a limited pre-measurement scrollHeight and firing a native scroll event with NO reader
      // gesture (#168/#169). Find replay must survive the clamp and still land on the match.
      rangeReady = false;
      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });
      const overlayList1 = screen.getByTestId("agent-message-list");
      const innerButton = overlayList1.querySelector<HTMLElement>("button");
      if (innerButton) fireEvent.pointerDown(innerButton);
      // Review #173 (2) + #199 (1): pointercancel ending outside the list clears pointerHeld via
      // ownerDocument so a later browser clamp scroll is not treated as a reader scroll.
      fireEvent.pointerDown(overlayList1.firstElementChild!);
      fireEvent.pointerCancel(document.body);
      overlayList1.scrollTop = 900;
      fireEvent.scroll(overlayList1);
      rangeReady = true;
      await waitFor(() => {
        const matchTop = matchAbsTop() - overlayList1.scrollTop;
        expect(matchTop).toBeGreaterThanOrEqual(0);
        expect(matchTop + 16).toBeLessThanOrEqual(VIEWPORT_H);
      });
      await flushFrames(8);

      // Resize back 600 px -> 1200 px: finished Find replays again and keeps the match in view.
      // Review #199 (1): a press that starts inside the list and ends outside it (on the drawer
      // header) must clear pointerHeld immediately via ownerDocument without any pointermove.
      rangeReady = false;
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
      const drawerHeader =
        screen.getByTestId("session-messages-drawer").querySelector<HTMLElement>("header") ??
        document.body;
      expect(inlineList2.contains(drawerHeader)).toBe(false);
      fireEvent.pointerDown(inlineList2.firstElementChild!);
      fireEvent.pointerUp(drawerHeader);
      inlineList2.scrollTop = 500;
      fireEvent.scroll(inlineList2);
      rangeReady = true;
      await waitFor(() => {
        const matchTop = matchAbsTop() - inlineList2.scrollTop;
        expect(matchTop).toBeGreaterThanOrEqual(0);
        expect(matchTop + 16).toBeLessThanOrEqual(VIEWPORT_H);
      });
      await flushFrames(8);

      // Once the reader scrolls away, resizing back 1200 px -> 600 px must NOT replay Find.
      fireEvent.wheel(inlineList2, { deltaY: -120 });
      inlineList2.scrollTop = 180;
      fireEvent.scroll(inlineList2);
      hostWidth = 600;
      act(() => {
        observers.forEach(notify => notify());
      });
      await waitFor(() => {
        expect(screen.getAllByTestId("session-messages-drawer")).toHaveLength(1);
        expect(
          document.querySelector('[data-slot="resizable-drawer"][data-mode="overlay"]')
        ).not.toBeNull();
      });

      const overlayList2 = screen.getByTestId("agent-message-list");
      await flushFrames(5);
      expect(Math.abs(overlayList2.scrollTop - 180)).toBeLessThanOrEqual(2);

      // Review #166 (2): scroll manually to the middle of m-fr-1 while Find is still open,
      // then close Find at the same width so m-fr-1 collapses to 176 px and m-fr-tail-2 moves
      // to the top without changing scrollTop. The next resize must keep m-fr-tail-2 instead
      // of jumping back to the stale m-fr-1 anchor.
      fireEvent.wheel(overlayList2, { deltaY: 120 });
      overlayList2.scrollTop = 700;
      fireEvent.scroll(overlayList2);
      act(() => {
        store.trigger.messagesHighlighted({ needles: null });
      });
      await waitFor(() => {
        const body = document.querySelector<HTMLElement>(
          `[data-index="${TARGET_ROW_INDEX}"] [data-testid="agent-message-body"]`
        );
        expect(body).toHaveAttribute("data-clamped", "true");
      });
      act(() => {
        observers.forEach(notify => notify());
      });
      await flushFrames(3);
      expect(overlayList2.scrollTop).toBe(700);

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
      const inlineList3 = screen.getByTestId("agent-message-list");
      await flushFrames(4);
      const tail2Bubble = Array.from(
        inlineList3.querySelectorAll<HTMLElement>('[data-testid="agent-message-bubble"]')
      ).find(el => el.dataset.itemKey?.includes("m-fr-tail-2"));
      expect(tail2Bubble).not.toBeUndefined();
      expect(Math.abs(inlineList3.scrollTop - 700)).toBeLessThanOrEqual(5);
    } finally {
      vi.unstubAllGlobals();
    }
  });
});
