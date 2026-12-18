// Suite: transcript component actions in a session (transcript-components S6, `_uiux.md` S4, S5)
// Invariant: a card's host-run action reaches the daemon action route once per press while it
// runs (UT-040), and a prompt_session action sends nothing until the operator confirms the exact
// text (UT-039). On a live card, actions address the current frame: the action route gets the
// frame's view_session and revision, a stale refusal re-asks with the current text, and a
// handler action goes to the live event route and stays pending until the next frame or its
// refusal. A live card shows the host-run actions its current frame lists, also ones its
// snapshot lacks (S7 frame authority). In a read-only transcript a card runs only the actions
// that write nothing to the session (`url`, `copy`, `navigate`); it still shows live frames.
// Owning layer: ComponentBlockRow with its action scope over MSW at the fetch boundary.
// Canonical suite: this file.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  type RenderOptions,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { UIProvider, type TranscriptBlock } from "@compozy/ui";
import { SessionThreadReadOnlyProvider } from "@/components/assistant-ui/session-thread-read-only-provider";
import type { StreamEventSource } from "@/lib/ticketed-event-source";
import { createStreamEventSource } from "@/lib/ticketed-event-source";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { createMswFetch } from "@/test/msw-fetch";

import {
  SESSION_COMPONENT_PART_NAME,
  sessionComponentPart,
  type SessionComponentPart,
} from "../../lib/component-part";
import { sessionDetailOptions } from "../../lib/query-options";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { primarySessionFixture } from "../../mocks/fixtures";
import type {
  OpenSessionComponentLiveResponse,
  SessionComponentLiveFrame,
} from "../../adapters/session-component-live-api";
import { ComponentBlockRow } from "../component-block-row";

vi.mock("@/lib/ticketed-event-source", async importOriginal => ({
  ...(await importOriginal<typeof import("@/lib/ticketed-event-source")>()),
  createStreamEventSource: vi.fn(),
}));

const WORKSPACE_ID = primarySessionFixture.workspace_id ?? "";
const SESSION_ID = primarySessionFixture.id;
const MESSAGE = "Investigate and fix ENG-142: Fix login redirect";

const part: SessionComponentPart = {
  blockId: "cb_1",
  origin: "tool",
  componentId: "ext.fixture.issue_card",
  title: "Fixture issue",
  extension: "fixture",
  toolCallId: "tc-1",
  openuiName: "",
  fenceIndex: 0,
  nodePath: "",
  status: "ok",
  errorCode: "",
  live: false,
  block: {
    block: "v1",
    footer: "From Fixture",
    root: {
      type: "card",
      props: { title: "ENG-142 Fix login redirect" },
      children: [
        {
          type: "actions",
          props: {
            items: [
              { id: "assign", title: "Assign to me", kind: "tool", tool: "assign_issue" },
              { id: "fix", title: "Ask agent to fix", kind: "prompt_session", content: MESSAGE },
            ],
          },
        },
      ],
    },
  },
};

interface ActionCall {
  actionId: string;
  body: unknown;
}

let handlers: HttpHandler[] = [];

function actionHandlers(
  calls: ActionCall[],
  gate: Promise<void> = Promise.resolve(),
  availableIds: readonly string[] = ["assign", "fix"]
) {
  return [
    compozyApiMock.get("/api/workspaces", () => HttpResponse.json({ workspaces: [] })),
    compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}", () =>
      HttpResponse.json({ session: primarySessionFixture })
    ),
    compozyApiMock.get("/api/sessions/{session_id}/components/{block_id}/actions", () =>
      HttpResponse.json({ available_action_ids: [...availableIds] })
    ),
    compozyApiMock.post(
      "/api/sessions/{session_id}/components/{block_id}/actions/{action_id}",
      async ({ params, request }) => {
        calls.push({ actionId: String(params.action_id), body: await request.json() });
        await gate;
        return HttpResponse.json(
          params.action_id === "fix"
            ? { result: { kind: "prompt_session", input_id: "in_1" } }
            : { result: { kind: "tool", tool_call: { status: "completed" } } }
        );
      }
    ),
  ];
}

class FakeStream {
  readonly listeners = new Map<string, EventListener>();
  onerror: ((event: Event) => void) | null = null;
  onmessage = null;
  onopen = null;
  readonly close = vi.fn();
  addEventListener(type: string, listener: EventListener) {
    this.listeners.set(type, listener);
  }
  removeEventListener(type: string) {
    this.listeners.delete(type);
  }
  emit(type: string, data: unknown) {
    this.listeners.get(type)?.(new MessageEvent(type, { data: JSON.stringify(data) }));
  }
}

const observed: { callback: IntersectionObserverCallback | null } = { callback: null };

class FakeIntersectionObserver {
  constructor(private readonly callback: IntersectionObserverCallback) {}
  observe() {
    observed.callback = this.callback;
  }
  disconnect() {}
}

function liveBlock(revision: number): TranscriptBlock {
  return {
    block: "v1",
    footer: "From Fixture",
    root: {
      type: "card",
      props: { title: "ENG-142 Fix login redirect" },
      children: [
        {
          type: "actions",
          props: {
            items: [
              {
                id: "fix",
                title: "Ask agent to fix",
                kind: "prompt_session",
                content: `Live revision ${revision}`,
              },
              { id: "refresh", title: "Refresh", kind: "handler", handler: "handler_1" },
            ],
          },
        },
      ],
    },
  };
}

/** A live frame of `liveBlock(revision)` that allows the `fix` action. */
function liveFrame(revision: number, block: TranscriptBlock = liveBlock(revision)) {
  const frame: SessionComponentLiveFrame = {
    view_session: "vs_1",
    revision: `vr_${revision}`,
    generation: 0,
    block,
    handlers: ["handler_1"],
    available_action_ids: ["fix"],
  };
  return frame;
}

function liveOpened(firstFrame: SessionComponentLiveFrame): OpenSessionComponentLiveResponse {
  return {
    view_session: "vs_1",
    stream_token: "vst_1",
    live_token: "vlt_1",
    first_frame: firstFrame,
  };
}

/**
 * The action route refuses the first live action as stale; the live routes record events. The
 * event route refuses events while `refuse.next` is set.
 */
function liveHandlers(
  calls: ActionCall[],
  events: unknown[],
  firstFrame: SessionComponentLiveFrame = liveFrame(1),
  refuse: { next: boolean } = { next: false }
) {
  return [
    ...actionHandlers(calls).slice(0, 3),
    compozyApiMock.post(
      "/api/sessions/{session_id}/components/{block_id}/actions/{action_id}",
      async ({ params, request }) => {
        calls.push({ actionId: String(params.action_id), body: await request.json() });
        if (calls.length === 1) {
          return HttpResponse.json(
            { code: "component_action_stale", error: "The card changed." },
            { status: 409 }
          );
        }
        return HttpResponse.json({ result: { kind: "prompt_session", input_id: "in_1" } });
      }
    ),
    compozyApiMock.post("/api/sessions/{session_id}/components/{block_id}/live", () =>
      HttpResponse.json(liveOpened(firstFrame))
    ),
    compozyApiMock.post(
      "/api/sessions/{session_id}/components/{block_id}/live/{view_session}/events",
      async ({ request }) => {
        events.push(await request.json());
        if (refuse.next) {
          return HttpResponse.json(
            { code: "component_live_busy", error: "A live event is already in flight." },
            { status: 409 }
          );
        }
        return HttpResponse.json({ accepted: true }, { status: 202 });
      }
    ),
    compozyApiMock.delete(
      "/api/sessions/{session_id}/components/{block_id}/live/{view_session}",
      () => HttpResponse.json({ closed: true })
    ),
  ];
}

function showRow() {
  const row = screen.getByTestId("component-block-row");
  act(() => {
    observed.callback?.(
      [{ isIntersecting: true, target: row } as unknown as IntersectionObserverEntry],
      {} as IntersectionObserver
    );
  });
}

function renderRow(row: SessionComponentPart = part, readOnly = false, options?: RenderOptions) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(
    sessionDetailOptions(WORKSPACE_ID, SESSION_ID).queryKey,
    primarySessionFixture
  );
  render(
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        <SessionRuntimeRenderProvider sessionId={SESSION_ID} workspaceId={WORKSPACE_ID}>
          <SessionThreadReadOnlyProvider readOnly={readOnly}>
            <ComponentBlockRow part={row} />
          </SessionThreadReadOnlyProvider>
        </SessionRuntimeRenderProvider>
      </UIProvider>
    </QueryClientProvider>,
    options
  );
}

describe("ComponentBlockRow actions", () => {
  beforeEach(() => {
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => handlers)
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    observed.callback = null;
  });

  it("Should request a visible image through the local daemon without a direct fallback", async () => {
    const url = "https://images.example/room.png?variant=small";
    const requests: unknown[] = [];
    handlers = [
      ...actionHandlers([]),
      compozyApiMock.post("/api/session-components/image", async ({ request }) => {
        requests.push(await request.json());
        return new HttpResponse("pixels", { headers: { "Content-Type": "image/png" } });
      }),
    ];
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    vi.stubGlobal(
      "URL",
      class extends URL {
        static override createObjectURL() {
          return "blob:image";
        }
        static override revokeObjectURL() {}
      }
    );
    renderRow({
      ...part,
      block: {
        block: "v1",
        root: {
          type: "card",
          props: { title: "Room" },
          children: [{ type: "image", props: { url, alt: "Room photo" } }],
        },
      },
    });
    const image = screen.getByAltText("Room photo");
    expect(image).not.toHaveAttribute("src");
    expect(requests).toEqual([]);
    showRow();
    await waitFor(() => expect(image).toHaveAttribute("src", "blob:image"));
    expect(requests).toEqual([{ url }]);
  });

  it("renders a saved card with the extension name when its footer is invalid", () => {
    const snapshot = sessionComponentPart(SESSION_COMPONENT_PART_NAME, {
      block_id: part.blockId,
      origin: "tool",
      status: "ok",
      extension: "fixture",
      block: {
        block: "v1",
        root: { type: "card", props: { title: "Saved issue" } },
        footer: 42,
      },
    });
    if (!snapshot) throw new Error("Could not decode the fixture component.");

    renderRow(snapshot);

    expect(screen.getByRole("heading", { name: "Saved issue" })).toBeVisible();
    expect(screen.getByRole("button", { name: "fixture" })).toBeVisible();
  });

  it("keeps an unexpected action scope failure inside the component row", () => {
    const block = {
      block: "v1",
      root: { type: "actions", props: {} },
    } as unknown as TranscriptBlock;
    const onCaughtError = vi.fn();
    renderRow({ ...part, block }, false, { onCaughtError });

    expect(onCaughtError).toHaveBeenCalled();
    expect(screen.getByTestId("component-block-row")).toHaveTextContent(
      "Could not show this component."
    );
  });

  // UT-040
  it("Should post a tool action once for two quick presses and stay pending until it resolves", async () => {
    const calls: ActionCall[] = [];
    let release = () => {};
    const gate = new Promise<void>(resolve => {
      release = resolve;
    });
    handlers = actionHandlers(calls, gate);
    renderRow();

    const assign = await screen.findByRole("button", { name: /Assign to me/ });
    fireEvent.click(assign);
    fireEvent.click(assign);

    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toEqual({ actionId: "assign", body: {} });
    expect(assign).toHaveAttribute("aria-busy", "true");

    release();
    await waitFor(() => expect(assign).not.toHaveAttribute("aria-busy"));
    expect(calls).toHaveLength(1);
  });

  // UT-039
  it("Should show the exact message, send nothing on Cancel, and post once on Send", async () => {
    const user = userEvent.setup();
    const calls: ActionCall[] = [];
    handlers = actionHandlers(calls);
    renderRow();

    await user.click(await screen.findByRole("button", { name: /Ask agent to fix/ }));
    expect(await screen.findByTestId("send-to-session-message")).toHaveTextContent(MESSAGE);
    expect(
      screen.getByText("From the Fixture issue card. CompozyOS sends it as you.")
    ).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByTestId("send-to-session-message")).toBeNull());
    expect(calls).toHaveLength(0);

    await user.click(screen.getByRole("button", { name: /Ask agent to fix/ }));
    await user.click(await screen.findByTestId("send-to-session-confirm"));
    await waitFor(() => expect(screen.queryByTestId("send-to-session-message")).toBeNull());
    expect(calls).toEqual([{ actionId: "fix", body: {} }]);
  });
  // S7 frame authority (US-008 with US-006, US-007)
  it("Should run a live card's actions against its current frame and re-ask after a stale refusal", async () => {
    const user = userEvent.setup();
    const calls: ActionCall[] = [];
    const events: unknown[] = [];
    const stream = new FakeStream();
    handlers = liveHandlers(calls, events);
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    vi.mocked(createStreamEventSource).mockReturnValue(stream as unknown as StreamEventSource);
    renderRow({ ...part, live: true });
    await waitFor(() => expect(observed.callback).not.toBeNull());
    showRow();

    const refresh = await screen.findByRole("button", { name: /Refresh/ });
    await user.click(refresh);
    await waitFor(() => expect(events).toHaveLength(1));
    expect(events[0]).toMatchObject({ handler: "handler_1", revision: "vr_1", seq: 1 });
    expect(refresh).toHaveAttribute("aria-busy", "true");
    act(() => stream.emit("component.live.frame", liveFrame(2)));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /Refresh/ })).not.toHaveAttribute("aria-busy")
    );

    await user.click(screen.getByRole("button", { name: /Ask agent to fix/ }));
    const message = await screen.findByTestId("send-to-session-message");
    expect(message).toHaveTextContent("Live revision 2");
    act(() => stream.emit("component.live.frame", liveFrame(3)));
    expect(screen.getByTestId("send-to-session-message")).toHaveTextContent("Live revision 2");

    await user.click(screen.getByTestId("send-to-session-confirm"));
    await waitFor(() =>
      expect(screen.getByTestId("send-to-session-message")).toHaveTextContent("Live revision 3")
    );
    expect(
      screen.getByText("The card changed. Check the message and send it again.", { exact: false })
    ).toBeVisible();

    await user.click(screen.getByTestId("send-to-session-confirm"));
    await waitFor(() => expect(screen.queryByTestId("send-to-session-message")).toBeNull());
    expect(calls).toEqual([
      { actionId: "fix", body: { view_session: "vs_1", revision: "vr_2" } },
      { actionId: "fix", body: { view_session: "vs_1", revision: "vr_3" } },
    ]);
  });

  // S7 frame authority (TC-A02, OPUS-01): a frame can add an action its snapshot lacks.
  it("Should show and run a tool action that a live frame adds to a snapshot without actions", async () => {
    const user = userEvent.setup();
    const calls: ActionCall[] = [];
    const stream = new FakeStream();
    const snapshot: TranscriptBlock = {
      block: "v1",
      footer: "From Fixture",
      root: { type: "card", props: { title: "CI run 42" } },
    };
    const withRerun: TranscriptBlock = {
      ...snapshot,
      root: {
        type: "card",
        props: { title: "CI run 42" },
        children: [
          {
            type: "actions",
            props: {
              items: [
                { id: "rerun", title: "Re-run failed", kind: "tool", tool: "rerun_failed" },
                { id: "hidden", title: "Cancel run", kind: "tool", tool: "cancel_run" },
              ],
            },
          },
        ],
      },
    };
    handlers = liveHandlers(calls, [], {
      ...liveFrame(1, withRerun),
      available_action_ids: ["rerun"],
    });
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    vi.mocked(createStreamEventSource).mockReturnValue(stream as unknown as StreamEventSource);
    renderRow({ ...part, live: true, block: snapshot });
    await waitFor(() => expect(observed.callback).not.toBeNull());
    showRow();

    await user.click(await screen.findByRole("button", { name: /Re-run failed/ }));
    expect(screen.queryByRole("button", { name: /Cancel run/ })).toBeNull();
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]).toEqual({
      actionId: "rerun",
      body: { view_session: "vs_1", revision: "vr_1" },
    });
  });

  // OPUS-05: a refused handler event ends the pending state, and the operator can press again.
  it("Should end a handler action's pending state when the daemon refuses the event", async () => {
    const user = userEvent.setup();
    const events: unknown[] = [];
    const refuse = { next: true };
    const stream = new FakeStream();
    handlers = liveHandlers([], events, liveFrame(1), refuse);
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    vi.mocked(createStreamEventSource).mockReturnValue(stream as unknown as StreamEventSource);
    renderRow({ ...part, live: true });
    await waitFor(() => expect(observed.callback).not.toBeNull());
    showRow();

    await user.click(await screen.findByRole("button", { name: /Refresh/ }));
    await waitFor(() => expect(events).toHaveLength(1));
    await waitFor(() =>
      expect(screen.getByRole("button", { name: /Refresh/ })).not.toHaveAttribute("aria-busy")
    );

    refuse.next = false;
    await user.click(screen.getByRole("button", { name: /Refresh/ }));
    await waitFor(() => expect(events).toHaveLength(2));
    expect(events[1]).toMatchObject({ handler: "handler_1", revision: "vr_1", seq: 2 });
  });

  // Greptile P1 on PR #2219: an inherited conversation or a subagent's activity is read-only.
  it("Should run only non-writing actions and show static choices in a read-only transcript", async () => {
    const user = userEvent.setup();
    const calls: ActionCall[] = [];
    handlers = actionHandlers(calls, Promise.resolve(), ["assign", "fix", "open"]);
    renderRow(
      {
        ...part,
        block: {
          block: "v1",
          footer: "From Fixture",
          root: {
            type: "card",
            props: { title: "ENG-142 Fix login redirect" },
            children: [
              {
                type: "choice",
                props: {
                  question: "Which fix?",
                  options: [
                    { id: "a", title: "Patch the redirect" },
                    { id: "b", title: "Revert the change" },
                  ],
                },
              },
              {
                type: "actions",
                props: {
                  items: [
                    { id: "assign", title: "Assign to me", kind: "tool", tool: "assign_issue" },
                    {
                      id: "fix",
                      title: "Ask agent to fix",
                      kind: "prompt_session",
                      content: MESSAGE,
                    },
                    { id: "open", title: "Open in Files", kind: "navigate", app: "files" },
                    { id: "copy", title: "Copy ID", kind: "copy", content: "ENG-142" },
                  ],
                },
              },
            ],
          },
        },
      },
      true
    );

    expect(await screen.findByRole("button", { name: /Open in Files/ })).toBeVisible();
    expect(screen.getByRole("button", { name: /Copy ID/ })).toBeVisible();
    expect(screen.queryByRole("button", { name: /Assign to me/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Ask agent to fix/ })).toBeNull();
    expect(screen.getByText("Patch the redirect")).toBeVisible();
    expect(screen.queryByRole("button", { name: /Patch the redirect/ })).toBeNull();

    await user.click(screen.getByRole("button", { name: /Open in Files/ }));
    await waitFor(() => expect(calls).toEqual([{ actionId: "open", body: {} }]));
  });

  it("Should show a read-only transcript's live frames without its handler or prompt actions", async () => {
    const calls: ActionCall[] = [];
    const events: unknown[] = [];
    const stream = new FakeStream();
    const live = liveBlock(1);
    const deployed = { ...live, root: { ...live.root, props: { title: "ENG-142 Deployed" } } };
    handlers = liveHandlers(calls, events, liveFrame(1, deployed as TranscriptBlock));
    vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
    vi.mocked(createStreamEventSource).mockReturnValue(stream as unknown as StreamEventSource);
    renderRow({ ...part, live: true }, true);
    await waitFor(() => expect(observed.callback).not.toBeNull());
    showRow();

    expect(await screen.findByText("ENG-142 Deployed")).toBeVisible();
    expect(screen.queryByRole("button", { name: /Refresh/ })).toBeNull();
    expect(screen.queryByRole("button", { name: /Ask agent to fix/ })).toBeNull();
    expect(calls).toHaveLength(0);
    expect(events).toHaveLength(0);
  });
});
