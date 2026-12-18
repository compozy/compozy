import { EventEmitter } from "node:events";
import type { WebContents } from "electron";
import { expect, it, vi } from "vitest";

import { GuestDriver } from "../guest-driver";

function makeGuest(sendCommand: (method: string, params: unknown) => Promise<unknown>) {
  const contents = Object.assign(new EventEmitter(), {
    debugger: Object.assign(new EventEmitter(), {
      attach: vi.fn(),
      detach: vi.fn(),
      isAttached: () => true,
      sendCommand,
    }),
    isDestroyed: () => false,
    isDevToolsOpened: () => false,
    close: vi.fn(),
  });
  const emit = vi.fn();
  const driver = new GuestDriver(contents as unknown as WebContents, emit);
  return { contents, emit, driver };
}

const command = {
  type: "cdp_call",
  request_id: "r",
  tab_id: "tab",
  driver_gen: 1,
  expected_epoch: 1,
  method: "Input.dispatchKeyEvent",
  params: { type: "keyDown", code: "ShiftLeft" },
};

it("releases held keys before fence acknowledgement and rejects stale commands", async () => {
  const events: string[] = [];
  const { driver, emit } = makeGuest(async (_method, params) => {
    events.push((params as { type: string }).type);
  });
  await driver.call(command);
  await driver.drain(2);
  expect(emit).toHaveBeenLastCalledWith("fence_drained", { epoch: 2 });
  await driver.call(command);
  expect(events).toEqual(["keyDown", "keyUp"]);
  expect(emit).toHaveBeenLastCalledWith(
    "cdp_reply",
    expect.objectContaining({ error: expect.any(String) })
  );
});

it("invalidates a stalled guest without acknowledging a timed out fence", async () => {
  vi.useFakeTimers();
  try {
    let release: () => void = () => {};
    const { driver, contents, emit } = makeGuest(
      () =>
        new Promise<void>(resolve => {
          release = resolve;
        })
    );
    const call = driver.call(command);
    const drain = driver.drain(2);
    await vi.advanceTimersByTimeAsync(250);
    expect(contents.close).toHaveBeenCalledOnce();
    release();
    await Promise.all([call, drain]);
    expect(emit).not.toHaveBeenCalledWith("fence_drained", expect.anything());
  } finally {
    vi.useRealTimers();
  }
});
