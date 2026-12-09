// Suite: useComponentLiveSession
// Invariants: a live transcript card holds a live session only while it is visible or for 10 s
// after it leaves the viewport; at most 8 cards hold sessions (least-recently-visible closed
// first); a stream that ends without a client close shows the snapshot and reopens after the
// reconnect delay; an open that fails in transport keeps retrying with a growing delay while the
// card holds a slot, and a refused open does not retry; a broken circuit shows the snapshot with
// "Live updates paused"; two mounts of one block hold separate slots and sessions.
// Owning layer: session live-component hook. Canonical suite: this file.
// Boundary IN: viewport intersections, live open responses, and live stream events.
// Boundary OUT: the live HTTP adapter (mocked) and the card visuals (`@compozy/ui`).
import type { TranscriptBlock } from "@compozy/ui";
import { act, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import type { StreamEventSource } from "@/lib/ticketed-event-source";

import { SessionApiError } from "../../adapters/session-api-errors";
import {
  closeSessionComponentLive,
  openSessionComponentLive,
  openSessionComponentLiveStream,
  type OpenSessionComponentLiveResponse,
} from "../../adapters/session-component-live-api";
import { createComponentLivePool } from "../../lib/component-live-pool";
import { ComponentLivePoolContext } from "../../lib/component-live-pool-context";
import {
  COMPONENT_LIVE_RECONNECT_MS,
  componentLiveReconnectDelay,
} from "../component-live-session-store";
import { useComponentLiveSession } from "../use-component-live-session";

vi.mock("../../adapters/session-component-live-api", async importOriginal => ({
  ...(await importOriginal<typeof import("../../adapters/session-component-live-api")>()),
  openSessionComponentLive: vi.fn(),
  openSessionComponentLiveStream: vi.fn(),
  admitSessionComponentLiveEvent: vi.fn(),
  closeSessionComponentLive: vi.fn(),
}));

function cardBlock(title: string): TranscriptBlock {
  return { block: "v1", footer: "From Fixture", root: { type: "card", props: { title } } };
}

const SNAPSHOT = cardBlock("Run 42");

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

const observers = new Map<Element, IntersectionObserverCallback>();

class FakeIntersectionObserver {
  constructor(private readonly callback: IntersectionObserverCallback) {}
  observe(target: Element) {
    observers.set(target, this.callback);
  }
  disconnect() {
    for (const [target, callback] of observers) {
      if (callback === this.callback) observers.delete(target);
    }
  }
}

let streams: FakeStream[] = [];

function opened(blockId: string): OpenSessionComponentLiveResponse {
  return {
    view_session: `vs_${blockId}`,
    stream_token: "vst_1",
    live_token: "vlt_1",
    first_frame: {
      view_session: `vs_${blockId}`,
      revision: "vr_1",
      generation: 0,
      block: cardBlock("Run 42 live"),
      handlers: [],
      available_action_ids: [],
    },
  };
}

function LiveProbe({ blockId, testId = blockId }: { blockId: string; testId?: string }) {
  const view = useComponentLiveSession({ sessionId: "sess-1", blockId }, SNAPSHOT);
  const title = (view.block?.root.props as { title?: string } | undefined)?.title ?? "";
  return (
    <div data-live={view.live.status} data-testid={testId} data-title={title} ref={view.ref} />
  );
}

function renderProbes(blockIds: readonly string[]) {
  render(
    <ComponentLivePoolContext value={createComponentLivePool()}>
      {blockIds.map(blockId => (
        <LiveProbe blockId={blockId} key={blockId} />
      ))}
    </ComponentLivePoolContext>
  );
}

async function setVisible(blockId: string, visible: boolean) {
  const target = screen.getByTestId(blockId);
  await act(async () => {
    observers.get(target)?.(
      [{ isIntersecting: visible, target } as unknown as IntersectionObserverEntry],
      {} as IntersectionObserver
    );
    await vi.advanceTimersByTimeAsync(0);
  });
}

async function advance(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

function closedBlocks(): string[] {
  return vi.mocked(closeSessionComponentLive).mock.calls.map(([target]) => target.blockId);
}

beforeEach(() => {
  vi.clearAllMocks();
  vi.useFakeTimers();
  observers.clear();
  streams = [];
  vi.stubGlobal("IntersectionObserver", FakeIntersectionObserver);
  vi.mocked(openSessionComponentLive).mockImplementation(async target => opened(target.blockId));
  vi.mocked(openSessionComponentLiveStream).mockImplementation(() => {
    const stream = new FakeStream();
    streams.push(stream);
    return stream as unknown as StreamEventSource;
  });
  vi.mocked(closeSessionComponentLive).mockResolvedValue(undefined);
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

describe("useComponentLiveSession", () => {
  // UT-038
  it("opens one session when visible and closes it 10 s after the card leaves", async () => {
    renderProbes(["cb_1"]);

    await setVisible("cb_1", true);
    expect(openSessionComponentLive).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "connected");
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-title", "Run 42 live");

    await setVisible("cb_1", false);
    await advance(9_999);
    expect(closeSessionComponentLive).not.toHaveBeenCalled();
    await advance(1);
    expect(closedBlocks()).toEqual(["cb_1"]);
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "none");
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-title", "Run 42");
    expect(openSessionComponentLive).toHaveBeenCalledTimes(1);
  });

  // UT-038
  it("keeps sessions for only the 8 most recently visible cards", async () => {
    const blockIds = Array.from({ length: 9 }, (_, index) => `cb_${index + 1}`);
    renderProbes(blockIds);

    for (const blockId of blockIds) await setVisible(blockId, true);

    expect(openSessionComponentLive).toHaveBeenCalledTimes(9);
    expect(closedBlocks()).toEqual(["cb_1"]);
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "none");
    expect(screen.getByTestId("cb_9")).toHaveAttribute("data-live", "connected");
  });

  // UT-055
  it("shows the snapshot when the stream drops and reopens after the reconnect delay", async () => {
    renderProbes(["cb_1"]);
    await setVisible("cb_1", true);
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "connected");

    await act(async () => {
      streams[0]?.onerror?.(new Event("error"));
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "none");
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-title", "Run 42");
    expect(screen.queryByText("Live updates paused")).not.toBeInTheDocument();
    expect(openSessionComponentLive).toHaveBeenCalledTimes(1);

    await advance(COMPONENT_LIVE_RECONNECT_MS);
    expect(openSessionComponentLive).toHaveBeenCalledTimes(2);
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "connected");
  });

  // US-008.EC-4 (TC-A03)
  it("keeps reopening after a failed reopen while the link is down", async () => {
    renderProbes(["cb_1"]);
    await setVisible("cb_1", true);
    vi.mocked(openSessionComponentLive).mockRejectedValue(new TypeError("Failed to fetch"));

    await act(async () => {
      streams[0]?.onerror?.(new Event("error"));
      await vi.advanceTimersByTimeAsync(0);
    });
    await advance(COMPONENT_LIVE_RECONNECT_MS);
    expect(openSessionComponentLive).toHaveBeenCalledTimes(2);
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "none");

    await advance(componentLiveReconnectDelay(1));
    expect(openSessionComponentLive).toHaveBeenCalledTimes(3);

    vi.mocked(openSessionComponentLive).mockImplementation(async target => opened(target.blockId));
    await advance(componentLiveReconnectDelay(2));
    expect(openSessionComponentLive).toHaveBeenCalledTimes(4);
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "connected");
  });

  it("does not reopen after the daemon refuses the open", async () => {
    vi.mocked(openSessionComponentLive).mockRejectedValue(
      new SessionApiError("The component is unavailable for live updates.", 409)
    );
    renderProbes(["cb_1"]);
    await setVisible("cb_1", true);

    await advance(COMPONENT_LIVE_RECONNECT_MS * 4);
    expect(openSessionComponentLive).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "none");
  });

  // Business Rule 13 (OPUS-06)
  it("keeps one mount live when another mount of the same block unmounts", async () => {
    const pool = createComponentLivePool();
    const view = render(
      <ComponentLivePoolContext value={pool}>
        <LiveProbe blockId="cb_1" testId="left" />
        <LiveProbe blockId="cb_1" testId="right" />
      </ComponentLivePoolContext>
    );
    await setVisible("left", true);
    await setVisible("right", true);
    expect(openSessionComponentLive).toHaveBeenCalledTimes(2);
    expect(pool.getSnapshot().context.granted).toHaveLength(2);

    view.rerender(
      <ComponentLivePoolContext value={pool}>
        <LiveProbe blockId="cb_1" testId="right" />
      </ComponentLivePoolContext>
    );
    await advance(0);

    expect(closedBlocks()).toEqual(["cb_1"]);
    expect(pool.getSnapshot().context.granted).toHaveLength(1);
    expect(screen.getByTestId("right")).toHaveAttribute("data-live", "connected");
  });

  // US-008.EC-1: the hook side of UT-042.
  it("pauses on a broken circuit with the snapshot and does not reopen", async () => {
    renderProbes(["cb_1"]);
    await setVisible("cb_1", true);

    await act(async () => {
      streams[0]?.emit("component.live.closed", { reason: "circuit_broken" });
      await vi.advanceTimersByTimeAsync(0);
    });

    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-live", "paused");
    expect(screen.getByTestId("cb_1")).toHaveAttribute("data-title", "Run 42");
    await advance(COMPONENT_LIVE_RECONNECT_MS);
    expect(openSessionComponentLive).toHaveBeenCalledTimes(1);
  });
});
