import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { timingEvents } from "../../../e2e/_electron/content-trace";
import { monitorProcessPerformance } from "../process-performance";

const origin = "http://127.0.0.1:2123";
const usage = {
  type: "Tab",
  pid: 1234,
  name: "private",
  serviceName: "private",
  cpu: { percentCPUUsage: 12.5 },
  memory: { workingSetSize: 512 },
} as const;
const send = vi.fn<(url: string, init: RequestInit) => Promise<Response>>();
let stop: () => void;
beforeEach(() => {
  vi.useFakeTimers();
  send.mockResolvedValue(new Response(null, { status: 204 }));
  vi.stubGlobal("fetch", send);
});
afterEach(() => {
  stop?.();
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe("desktop process performance", () => {
  it("Should retain only timing fields and known names in the developer trace", () => {
    const timing = { cat: "cc", ph: "X", ts: 10, pid: 3, tid: 2, dur: 6 };
    const event = { ...timing, args: { url: "file:///private" }, name: "DrawFrame" };
    expect(
      timingEvents([
        event,
        { ...event, name: "private" },
        { ...event, ph: "M" },
        { ...event, cat: "private" },
        { ...event, pid: "private" },
      ])
    ).toEqual([
      { ...timing, name: "DrawFrame" },
      { ...timing, name: "cc" },
    ]);
  });

  it("Should prime CPU and send only one minute of local per-process usage in bytes", async () => {
    const read = vi.fn(() => [usage, usage, { ...usage, type: "GPU" as const }]);
    stop = monitorProcessPerformance(origin, read);
    expect(read).toHaveBeenCalledOnce();
    expect(send).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(read).toHaveBeenCalledTimes(2);
    expect(send).toHaveBeenCalledWith(
      origin + "/api/client-performance",
      expect.objectContaining({ method: "POST", redirect: "error" })
    );
    expect(JSON.parse(String(send.mock.calls[0]?.[1].body))).toEqual({
      processes: [
        { process_type: "renderer", cpu_percent: 12.5, memory_bytes: 524288 },
        { process_type: "renderer", cpu_percent: 12.5, memory_bytes: 524288 },
        { process_type: "gpu", cpu_percent: 12.5, memory_bytes: 524288 },
      ],
    });
    stop();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(read).toHaveBeenCalledTimes(2);
    expect(send.mock.calls[0]?.[1].signal?.aborted).toBe(true);
  });

  it("Should rotate bounded batches and stop silently on an older daemon", async () => {
    const read = () => [
      ...Array.from({ length: 64 }, () => usage),
      { ...usage, type: "Browser" as const },
    ];
    send
      .mockResolvedValueOnce(new Response(null, { status: 204 }))
      .mockResolvedValueOnce(new Response(null, { status: 404 }));
    stop = monitorProcessPerformance(origin, read);
    await vi.advanceTimersByTimeAsync(180_000);
    expect(send).toHaveBeenCalledTimes(2);
    expect(JSON.parse(String(send.mock.calls[0]?.[1].body)).processes).toHaveLength(64);
    expect(JSON.parse(String(send.mock.calls[1]?.[1].body)).processes[0].process_type).toBe(
      "browser"
    );
  });

  it("Should ignore a remote endpoint", () => {
    const read = vi.fn(() => [usage]);
    stop = monitorProcessPerformance("https://localhost.example.org", read);
    expect(read).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(0);
  });
});
