// Suite: transcript component actions in a session (transcript-components S6, `_uiux.md` S4, S5)
// Invariant: a card's host-run action reaches the daemon action route once per press while it
// runs (UT-040), and a prompt_session action sends nothing until the operator confirms the exact
// text (UT-039). On a live card, actions address the current frame: the action route gets the
// frame's view_session and revision, a stale refusal re-asks with the current text, and a
// handler action goes to the live event route (S7 frame authority).
// Owning layer: ComponentBlockRow with its action scope over MSW at the fetch boundary.
// Canonical suite: this file.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { UIProvider, type TranscriptBlock } from "@compozy/ui";
import type { StreamEventSource } from "@/lib/ticketed-event-source";
import { createStreamEventSource } from "@/lib/ticketed-event-source";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { createMswFetch } from "@/test/msw-fetch";

import type { SessionComponentPart } from "../../lib/component-part";
import { sessionDetailOptions } from "../../lib/query-options";
import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { OpenSessionComponentLiveResponse } from "../../adapters/session-component-live-api";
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

function actionHandlers(calls: ActionCall[], gate: Promise<void> = Promise.resolve()) {
  return [
    compozyApiMock.get("/api/workspaces", () => HttpResponse.json({ workspaces: [] })),
    compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}", () =>
      HttpResponse.json({ session: primarySessionFixture })
    ),
    compozyApiMock.get("/api/sessions/{session_id}/components/{block_id}/actions", () =>
      HttpResponse.json({ available_action_ids: ["assign", "fix"] })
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

const liveOpened: OpenSessionComponentLiveResponse = {
  view_session: "vs_1",
  stream_token: "vst_1",
  live_token: "vlt_1",
  first_frame: {
    view_session: "vs_1",
    revision: "vr_1",
    generation: 0,
    block: liveBlock(1),
    handlers: ["handler_1"],
  },
};

/** The action route refuses the first live action as stale; the live routes record events. */
function liveHandlers(calls: ActionCall[], events: unknown[]) {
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
      HttpResponse.json(liveOpened)
    ),
    compozyApiMock.post(
      "/api/sessions/{session_id}/components/{block_id}/live/{view_session}/events",
      async ({ request }) => {
        events.push(await request.json());
        return HttpResponse.json({ accepted: true }, { status: 202 });
      }
    ),
    compozyApiMock.delete(
      "/api/sessions/{session_id}/components/{block_id}/live/{view_session}",
      () => HttpResponse.json({ closed: true })
    ),
  ];
}

function renderRow(row: SessionComponentPart = part) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(
    sessionDetailOptions(WORKSPACE_ID, SESSION_ID).queryKey,
    primarySessionFixture
  );
  render(
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        <SessionRuntimeRenderProvider sessionId={SESSION_ID} workspaceId={WORKSPACE_ID}>
          <ComponentBlockRow part={row} />
        </SessionRuntimeRenderProvider>
      </UIProvider>
    </QueryClientProvider>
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

    const row = screen.getByTestId("component-block-row");
    await waitFor(() => expect(observed.callback).not.toBeNull());
    act(() => {
      observed.callback?.(
        [{ isIntersecting: true, target: row } as unknown as IntersectionObserverEntry],
        {} as IntersectionObserver
      );
    });

    await user.click(await screen.findByRole("button", { name: /Refresh/ }));
    await waitFor(() => expect(events).toHaveLength(1));
    expect(events[0]).toMatchObject({ handler: "handler_1", revision: "vr_1", seq: 1 });

    await user.click(screen.getByRole("button", { name: /Ask agent to fix/ }));
    const message = await screen.findByTestId("send-to-session-message");
    expect(message).toHaveTextContent("Live revision 1");
    act(() => {
      stream.emit("component.live.frame", {
        view_session: "vs_1",
        revision: "vr_2",
        generation: 0,
        block: liveBlock(2),
        handlers: ["handler_1"],
      });
    });
    expect(screen.getByTestId("send-to-session-message")).toHaveTextContent("Live revision 1");

    await user.click(screen.getByTestId("send-to-session-confirm"));
    await waitFor(() =>
      expect(screen.getByTestId("send-to-session-message")).toHaveTextContent("Live revision 2")
    );
    expect(
      screen.getByText("The card changed. Check the message and send it again.", { exact: false })
    ).toBeVisible();

    await user.click(screen.getByTestId("send-to-session-confirm"));
    await waitFor(() => expect(screen.queryByTestId("send-to-session-message")).toBeNull());
    expect(calls).toEqual([
      { actionId: "fix", body: { view_session: "vs_1", revision: "vr_1" } },
      { actionId: "fix", body: { view_session: "vs_1", revision: "vr_2" } },
    ]);
  });
});
