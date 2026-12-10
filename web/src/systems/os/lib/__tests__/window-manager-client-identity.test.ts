// Suite: window-manager client identity
// Invariant: two live documents cannot claim the same persisted desktop client ID.
// Owning layer: unit — the identity helper.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  claimWindowManagerClientId,
  claimedWindowManagerClientId,
  windowManagerDocumentId,
  WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY,
  WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY,
} from "../window-manager-client-identity";

beforeEach(() => {
  Reflect.deleteProperty(globalThis, WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY);
  window.sessionStorage.clear();
  window.localStorage.clear();
});

afterEach(() => {
  Reflect.deleteProperty(globalThis, WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY);
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("window manager document identity", () => {
  it("Should use one fresh ID per document when it cannot claim a stored ID", async () => {
    vi.stubGlobal("navigator", {});
    vi.stubGlobal("crypto", { randomUUID: () => "generated" });
    window.localStorage.setItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY, "client:other-tab");
    window.sessionStorage.setItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY, "client:persisted");

    expect(await claimWindowManagerClientId()).toBe("web-generated");
    expect(windowManagerDocumentId()).toBe("web-generated");
    expect(window.sessionStorage.getItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY)).toBe(
      "web-generated"
    );
  });

  it("Should reuse the identity handed off by the document being reloaded", () => {
    vi.stubGlobal("navigator", {});
    const navigation = vi
      .spyOn(window.performance, "getEntriesByType")
      .mockReturnValue([{ type: "navigate" } as PerformanceNavigationTiming]);
    const first = windowManagerDocumentId();
    window.dispatchEvent(new Event("pagehide"));
    const handoffKey = `${WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY}.reload`;
    expect(window.sessionStorage.getItem(handoffKey)).toBe(first);

    Reflect.deleteProperty(globalThis, WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY);
    expect(windowManagerDocumentId()).not.toBe(first);
    window.dispatchEvent(new Event("pagehide"));

    window.sessionStorage.setItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY, first);
    window.sessionStorage.setItem(handoffKey, first);
    navigation.mockReturnValue([{ type: "reload" } as PerformanceNavigationTiming]);
    Reflect.deleteProperty(globalThis, WINDOW_MANAGER_CLIENT_ID_MEMORY_KEY);
    expect(windowManagerDocumentId()).toBe(first);
    expect(window.sessionStorage.getItem(handoffKey)).toBeNull();
    window.dispatchEvent(new Event("pagehide"));
  });

  it("Should keep one fallback id when storage throws", () => {
    vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
      throw new Error("storage disabled");
    });
    vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
      throw new Error("storage disabled");
    });

    const first = windowManagerDocumentId();
    const second = windowManagerDocumentId();
    expect(first).toMatch(/^web-/);
    expect(second).toBe(first);
  });

  it("Should replace a copied ID that another document already holds", async () => {
    const request = vi.fn().mockImplementation(async (name, _options, callback) => {
      return callback(name.endsWith(":client:copied") ? null : { name });
    });
    vi.stubGlobal("navigator", { locks: { request } });
    vi.stubGlobal("crypto", { randomUUID: () => "different" });
    window.sessionStorage.setItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY, "client:copied");

    const identity = await claimWindowManagerClientId();
    expect(identity).toBe("web-different");
    expect(claimedWindowManagerClientId()).toBe(identity);
    expect(window.sessionStorage.getItem(WINDOW_MANAGER_CLIENT_ID_STORAGE_KEY)).toBe(identity);
    expect(request).toHaveBeenCalledTimes(2);
    window.dispatchEvent(new Event("pagehide"));
  });
});
