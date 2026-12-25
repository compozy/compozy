import { afterEach, describe, expect, it, vi } from "vitest";

import { ShutdownSteps } from "../shutdown-steps";

// Invariant: a shutdown runs every step and adds one line to desktop.log, plus one line for each
// step that fails or does not end. Owner: desktop shutdown. Canonical suite: this file.
describe("ShutdownSteps", () => {
  afterEach(() => vi.useRealTimers());

  function log() {
    const lines: string[] = [];
    const logger = {
      info: (message: string, fields: Record<string, unknown> = {}) =>
        void lines.push(`${message}: ${String(fields.step ?? fields.failed)}`),
      error: (message: string, error: unknown, fields: Record<string, unknown> = {}) =>
        void lines.push(`${message}: ${String(fields.step)}: ${String(error)}`),
      flush: async () => void lines.push("flushed"),
    };
    return { lines, steps: new ShutdownSteps(logger) };
  }

  it("Should write only the summary when each step ends in time", async () => {
    const { lines, steps } = log();
    expect(await steps.run("window state", async () => {})).toBe(true);
    expect(await steps.run("update consumer", () => undefined)).toBe(true);
    await steps.finish();
    expect(lines).toEqual(["desktop shutdown completed: ", "flushed"]);
  });

  it("Should continue after a failed step and reject when all steps ended", async () => {
    const { lines, steps } = log();
    const refused = new Error("the socket is gone");
    const failed = await steps.run("control server", () => {
      throw refused;
    });
    expect(failed).toBe(false);
    expect(await steps.run("product window", async () => {})).toBe(true);
    await expect(steps.finish()).rejects.toBe(refused);
    expect(lines).toEqual([
      "desktop shutdown step failed: control server: Error: the socket is gone",
      "desktop shutdown completed: control server",
      "flushed",
    ]);
  });

  it("Should name a step that still runs after one second", async () => {
    vi.useFakeTimers();
    const { lines, steps } = log();
    const closed = Promise.withResolvers<void>();
    const step = steps.run("product window", async () => await closed.promise);
    await vi.advanceTimersByTimeAsync(999);
    expect(lines).toEqual([]);
    await vi.advanceTimersByTimeAsync(1);
    expect(lines).toEqual(["desktop shutdown step still running: product window"]);
    closed.resolve();
    expect(await step).toBe(true);
  });
});
