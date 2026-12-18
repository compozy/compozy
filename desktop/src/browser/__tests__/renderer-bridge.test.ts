import { describe, expect, it, vi } from "vitest";

import { createBrowserBridge } from "../renderer-bridge";

describe("product browser IPC", () => {
  it("returns only a blank guest URL and the bound partition", async () => {
    const src = "about:blank#tab=tab_1&gen=3&nonce=" + "a".repeat(48);
    const partition = "persist:browser-0123456789abcdef0123";
    const invoke = vi.fn().mockResolvedValue({ src, partition, hidden: "private" });
    const bridge = createBrowserBridge({ invoke, on: vi.fn(), removeListener: vi.fn() });
    await expect(bridge.authorize("tab_1")).resolves.toEqual({ src, partition });
    expect(invoke).toHaveBeenCalledWith("browser:authorize", "tab_1");
    await expect(bridge.authorize("tab_2")).rejects.toThrow();
    await expect(bridge.authorize("../tab")).rejects.toThrow();
    expect(invoke).toHaveBeenCalledTimes(2);
  });

  it("filters invalid picks and removes the listener", () => {
    const on = vi.fn();
    const removeListener = vi.fn();
    const bridge = createBrowserBridge({ invoke: vi.fn(), on, removeListener });
    const listener = vi.fn();
    const unsubscribe = bridge.on("pick", listener);
    const receive = on.mock.calls[0]?.[1] as (event: unknown, data: unknown) => void;
    const pick = { tab_id: "tab_1", annotation_session_id: "bas_1", x: 5, y: 9 };
    receive({}, { ...pick, x: NaN });
    receive({}, pick);
    expect(listener).toHaveBeenCalledExactlyOnceWith(pick);
    unsubscribe();
    expect(removeListener).toHaveBeenCalledWith("browser:pick", receive);
  });
});
