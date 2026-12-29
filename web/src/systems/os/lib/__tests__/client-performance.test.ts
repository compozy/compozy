// The OS document owns bounded delivery and all privacy filtering before serialization.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { onINP, type INPMetricWithAttribution } from "web-vitals/attribution";
import { installClientPerformance } from "../client-performance";

const api = vi.hoisted(() => ({
  apiBaseUrl: "http://127.0.0.1:2123",
  daemonFetch: vi.fn<(url: string, init: RequestInit) => Promise<Response>>(),
}));
vi.mock("@/lib/api-client", () => api);
vi.mock("@/lib/hosted-browser-auth", () => ({ isHostedBrowserMode: () => false }));
vi.mock("web-vitals/attribution", () => ({ onINP: vi.fn() }));

let frames: (entries: unknown[]) => void;
let stop: () => void;
const disconnect = vi.fn();
const unsubscribe = vi.fn();
const origin = api.apiBaseUrl;
function start() {
  let changed = () => {};
  const match = { fullPath: "/session/$id", pathname: "/session/private" };
  const router = {
    state: { matches: [match] },
    routesByPath: { "/session/$id": {}, "/settings": {} },
  };
  stop = installClientPerformance(router, listener => {
    changed = listener;
    return unsubscribe;
  });
  return (next: string) => {
    match.fullPath = next;
    changed();
  };
}
function report(value: number) {
  vi.mocked(onINP).mock.calls[0][0]({
    value,
    attribution: {
      interactionTime: 0,
      interactionTarget: "private",
      interactionType: "pointer",
      totalScriptDuration: 120,
      totalStyleAndLayoutDuration: 20,
      longAnimationFrameEntries: [{ sourceURL: "private" }],
    },
  } as unknown as INPMetricWithAttribution);
}
const frame = {
  duration: 110,
  startTime: 10,
  styleAndLayoutStart: 115,
  scripts: [
    { duration: 3, forcedStyleAndLayoutDuration: 0, invokerType: "event-listener" },
    {
      duration: 50,
      forcedStyleAndLayoutDuration: 5,
      invokerType: "user-callback",
      invoker: "private",
      sourceURL: "file:///private",
      sourceFunctionName: "private",
    },
  ],
};
function sentTimings() {
  return JSON.parse(String(api.daemonFetch.mock.calls[0][1].body)).timings;
}

beforeEach(() => {
  vi.useFakeTimers();
  api.apiBaseUrl = origin;
  api.daemonFetch.mockResolvedValue(new Response(null, { status: 204 }));
  vi.stubGlobal("document", new EventTarget());
  vi.stubGlobal(
    "PerformanceObserver",
    class {
      static supportedEntryTypes = ["long-animation-frame"];
      disconnect = disconnect;
      observe() {}
      constructor(listener: (list: { getEntries: () => unknown[] }) => void) {
        frames = entries => listener({ getEntries: () => entries });
      }
    }
  );
});
afterEach(() => {
  stop?.();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
  vi.useRealTimers();
});

describe("client performance", () => {
  it("Should retain only static attribution for slow samples across navigation", async () => {
    const navigate = start();
    await vi.advanceTimersByTimeAsync(5);
    navigate("/settings/");
    report(199);
    report(200);
    frames([{ ...frame, duration: 99 }, frame]);
    navigate("/session/private?secret");
    frames([{ ...frame, scripts: [], styleAndLayoutStart: 0 }]);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(api.daemonFetch).toHaveBeenCalledWith(
      origin + "/api/client-performance",
      expect.objectContaining({
        method: "POST",
        redirect: "error",
        mode: "same-origin",
        referrerPolicy: "no-referrer",
      })
    );
    expect(sentTimings()).toEqual([
      {
        kind: "interaction",
        duration_ms: 200,
        script_ms: 120,
        layout_ms: 20,
        route: "/session/$id",
        source: "pointer",
      },
      {
        kind: "long_frame",
        duration_ms: 110,
        script_ms: 48,
        layout_ms: 10,
        route: "/settings",
        source: "user-callback",
      },
      {
        kind: "long_frame",
        duration_ms: 110,
        script_ms: 0,
        layout_ms: 0,
        route: "other",
        source: "other",
      },
    ]);
  });

  it("Should bound bursts, retain INP and retire an unsupported endpoint", async () => {
    api.daemonFetch.mockResolvedValueOnce(new Response(null, { status: 404 }));
    start();
    frames(Array.from({ length: 40 }, () => frame));
    report(250);
    expect(api.daemonFetch).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(30_000);
    expect(sentTimings()).toHaveLength(8);
    expect(sentTimings()[7].kind).toBe("interaction");
    expect(disconnect).toHaveBeenCalledOnce();
    expect(unsubscribe).toHaveBeenCalledOnce();
    report(500);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(api.daemonFetch).toHaveBeenCalledOnce();
  });

  it("Should send the next batch on schedule after a late timer tick", async () => {
    let now = 0;
    vi.stubGlobal("performance", { now: () => now });
    start();
    report(250);
    now = 30_015;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(api.daemonFetch).toHaveBeenCalledOnce();
    report(300);
    now = 60_000;
    await vi.advanceTimersByTimeAsync(30_000);
    expect(api.daemonFetch).toHaveBeenCalledTimes(2);
    expect(JSON.parse(String(api.daemonFetch.mock.calls[1][1].body)).timings).toMatchObject([
      { duration_ms: 300 },
    ]);
  });

  it("Should limit visibility flushes and cancel the old timer after an early send", async () => {
    start();
    Object.defineProperty(document, "visibilityState", { value: "hidden" });
    report(250);
    await vi.advanceTimersByTimeAsync(20_000);
    document.dispatchEvent(new Event("visibilitychange"));
    expect(api.daemonFetch).toHaveBeenCalledOnce();
    report(300);
    document.dispatchEvent(new Event("visibilitychange"));
    await vi.advanceTimersByTimeAsync(10_000);
    expect(api.daemonFetch).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(20_000);
    expect(api.daemonFetch).toHaveBeenCalledTimes(2);
  });

  it("Should skip remote origins", () => {
    api.apiBaseUrl = "https://127.0.0.1.example.org";
    start();
    expect(onINP).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
  });
});
