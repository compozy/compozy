// Suite: desktop shell palette handoff
// Invariant: a successful new-tab open forwards the focused window as
// afterWindowId, closes the command palette, and publishes the returned
// window as destination intent; invoke identity is the registered client.
// Owning layer: use-desktop-shell-body.ts. Canonical suite: this file.
import { afterEach, describe, expect, it, vi } from "vitest";

import { windowManagerStore } from "../../stores/window-manager-store";
import { sessionRowKey } from "@/systems/session";

import type { OsDesktopRuntimeStore } from "../../lib/os-types";
import {
  completePaletteNewTabOpen,
  completePaletteSplitOpen,
  focusedSessionRowKey,
  paletteInvokeIdentity,
} from "../use-desktop-shell-body";

afterEach(() => {
  windowManagerStore.trigger.paletteIntentCleared();
});

describe("desktop shell palette new-tab handoff", () => {
  it("Should forward the focused window, close the palette, and publish destination [RA0288]", async () => {
    const closePalette = vi.fn();
    const userOpen = vi.fn(async () => "window:new-tab");

    await completePaletteNewTabOpen({
      closePalette,
      afterWindowId: "w-focused",
      userOpen,
    });

    expect(closePalette).toHaveBeenCalledOnce();
    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "new-tab",
      afterWindowId: "w-focused",
    });
    expect(windowManagerStore.getSnapshot().context.paletteIntent).toEqual({
      kind: "destination",
      windowId: "window:new-tab",
    });
  });

  it("Should omit afterWindowId and skip destination when open returns null [RA0288]", async () => {
    const closePalette = vi.fn();
    const userOpen = vi.fn(async () => null);

    await completePaletteNewTabOpen({
      closePalette,
      afterWindowId: null,
      userOpen,
    });

    expect(closePalette).toHaveBeenCalledOnce();
    expect(userOpen).toHaveBeenCalledExactlyOnceWith({ app: "new-tab" });
    expect(windowManagerStore.getSnapshot().context.paletteIntent).toBeNull();
  });
});

describe("desktop shell palette split handoff", () => {
  it("Should open a fresh New tab pane on the edge and publish its destination", async () => {
    const closePalette = vi.fn();
    const userOpen = vi.fn(async () => "window:split");

    await completePaletteSplitOpen({ closePalette, splitEdge: "bottom", userOpen });

    expect(closePalette).toHaveBeenCalledOnce();
    // A new instance every time, so a pending or existing New tab is never reused.
    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "new-tab",
      forceNewInstance: true,
      placement: "split",
      splitEdge: "bottom",
    });
    expect(windowManagerStore.getSnapshot().context.paletteIntent).toEqual({
      kind: "destination",
      windowId: "window:split",
    });
  });
});

describe("desktop shell palette invoke identity", () => {
  it("Should thread registered client id and token together [RD0082]", () => {
    expect(
      paletteInvokeIdentity({
        clientId: "client-web",
        attachmentToken: "attachment-token",
      })
    ).toEqual({
      clientId: "client-web",
      attachmentToken: "attachment-token",
    });
    expect(paletteInvokeIdentity(null)).toEqual({});
  });
});

// Invariant: the Previous/Next session walk names the focused session by the row key the list
// renders, so a focused remote subagent keeps its row in a filtered, folded thread.
describe("desktop shell focused session row key", () => {
  const focused = (window: { app: string; instanceKey: string | null; computer?: string }) =>
    ({
      focusedId: "w-1",
      windows: {
        "w-1": {
          app: window.app,
          instanceKey: window.instanceKey,
          route: window.computer ? { search: { computer: window.computer } } : undefined,
        },
      },
    }) as unknown as OsDesktopRuntimeStore;

  it("Should key a remote session window the way the list keys its row", () => {
    expect(
      focusedSessionRowKey(
        focused({ app: "session", instanceKey: "cmp_remote:sess-1", computer: "cmp_remote" })
      )
    ).toBe(sessionRowKey({ computerId: "cmp_remote", sessionId: "sess-1" }));
    expect(focusedSessionRowKey(focused({ app: "session", instanceKey: "sess-1" }))).toBe("sess-1");
    expect(focusedSessionRowKey(focused({ app: "files", instanceKey: "sess-1" }))).toBeUndefined();
  });
});
