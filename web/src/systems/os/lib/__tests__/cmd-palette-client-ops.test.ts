// Suite: cmd-palette client-op lookup table
// Invariant: the table resolves tab, focus, desktop and layout ids to exactly
// one controller or shell call; tab ops walk the active desktop's tab bar.
// Owning layer: web/src/systems/os/lib/cmd-palette-client-ops.ts
// Canonical suite: this file (split from the dispatch seam suite).
import { describe, expect, it, vi } from "vitest";

import {
  subscribeSessionSideToggle,
  subscribeSessionTerminalToggle,
  subscribeWindowSessionRewindPicker,
} from "@/systems/session";
import { subscribeSessionPanelToggle } from "@/systems/session-panels/right-region";

import { registerBrowserWindowCommands } from "../browser-window-commands";
import { paletteClientOp } from "../cmd-palette-client-ops";
import { registerWindowCloseHandler } from "../window-close-handlers";
import { opContext, tabBarFixture } from "./cmd-palette-dispatch-fixtures";

function run(op: string, context: ReturnType<typeof opContext>, payload: unknown = {}) {
  const handler = paletteClientOp(op);
  if (handler === null) throw new Error(`no handler for ${op}`);
  return handler(
    {
      manager: context.manager,
      shell: context.shell,
      navigate: context.navigate,
      openUrl: context.openUrl,
    },
    payload
  );
}

describe("cmd-palette client-op table — Browser", () => {
  it("Should send both actions only to the focused Browser tab", async () => {
    const context = opContext(tabBarFixture(), "w-2");
    const route = { pathname: "/browser/brw_12", search: {} };
    Object.assign(context.state.windows["w-2"], { app: "browser", route });
    const listener = vi.fn();
    const toggleDevTools = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("compozyShell", { browser: { toggleDevTools } });
    window.addEventListener("compozy:browser-annotate", listener);
    try {
      await run("browser.annotate", context);
      await run("browser.toggle_devtools", context);
      route.pathname = "/browser/journal";
      await run("browser.annotate", context);
      await run("browser.toggle_devtools", context);
      expect(listener).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ detail: { tabId: "brw_12" } })
      );
      expect(toggleDevTools).toHaveBeenCalledExactlyOnceWith("brw_12");
    } finally {
      window.removeEventListener("compozy:browser-annotate", listener);
      vi.unstubAllGlobals();
    }
  });
});

describe("cmd-palette client-op table — tabs", () => {
  it("Should let the app close its own part first, and close the window when nothing is left", () => {
    const closeInside = vi.fn(() => true);
    const release = registerWindowCloseHandler("w-2", closeInside);
    const context = opContext(tabBarFixture(), "w-2");
    try {
      void run("window.close", context);
      expect(closeInside).toHaveBeenCalledOnce();
      expect(context.manager.closeWindow).not.toHaveBeenCalled();
      closeInside.mockReturnValueOnce(false);
      void run("window.close", context);
      expect(context.manager.closeWindow).toHaveBeenCalledExactlyOnceWith("w-2");
    } finally {
      release();
    }
    void run("window.close", context);
    expect(closeInside).toHaveBeenCalledTimes(2);
    expect(context.manager.closeWindow).toHaveBeenCalledTimes(2);
  });

  it("Should open a page in the focused Browser, and a tab when that Browser cannot open one", () => {
    const newPage = vi.fn(() => true);
    const release = registerBrowserWindowCommands("w-2", {
      newPage,
      closePage: () => false,
      reopenPage: vi.fn(),
    });
    try {
      const context = opContext(tabBarFixture(), "w-2");
      void run("window.tab.new", context);
      expect(newPage).toHaveBeenCalledOnce();
      expect(context.shell.openNewTab).not.toHaveBeenCalled();
      newPage.mockReturnValueOnce(false);
      void run("window.tab.new", context);
      expect(context.shell.openNewTab).toHaveBeenCalledExactlyOnceWith("w-2");
    } finally {
      release();
    }
  });

  it("Should jump positionally, wrap next/previous from the active tab, and land last [UT-050]", () => {
    const bar = tabBarFixture();
    const jump = opContext(bar, "w-2");
    void run("window.tab.jump.3", jump);
    expect(jump.shell.activateWindow).toHaveBeenCalledExactlyOnceWith("w-3");

    const next = opContext(bar, "w-2");
    void run("window.tab.next", next);
    expect(next.shell.activateWindow).toHaveBeenCalledExactlyOnceWith("w-3");

    const wrap = opContext(tabBarFixture({ activeWindowId: "w-3" }), "w-3");
    void run("window.tab.next", wrap);
    expect(wrap.shell.activateWindow).toHaveBeenCalledExactlyOnceWith("w-1");

    const previous = opContext(tabBarFixture({ activeWindowId: "w-1" }), "w-1");
    void run("window.tab.previous", previous);
    expect(previous.shell.activateWindow).toHaveBeenCalledExactlyOnceWith("w-3");

    const last = opContext(bar, "w-2");
    void run("window.tab.last", last);
    expect(last.shell.activateWindow).toHaveBeenCalledExactlyOnceWith("w-3");
  });

  it("Should no-op jumps and cycling on a single-tab bar while ⌘T still opens a new tab [UT-052]", () => {
    const solo = tabBarFixture({ tabs: ["w-1"], activeWindowId: "w-1" });
    for (const op of [
      "window.tab.next",
      "window.tab.previous",
      "window.tab.last",
      "window.tab.jump.2",
    ]) {
      const context = opContext(solo, "w-1");
      void run(op, context);
      expect(context.shell.activateWindow).not.toHaveBeenCalled();
    }

    const newTab = opContext(solo, "w-1");
    void run("window.tab.new", newTab);
    expect(newTab.shell.openNewTab).toHaveBeenCalledExactlyOnceWith("w-1");
  });

  it("Should open a standalone new tab when no window is focused [UT-082]", () => {
    const context = opContext(null, null);
    void run("window.tab.new", context);
    expect(context.shell.openNewTab).toHaveBeenCalledExactlyOnceWith(null);
  });

  it("Should split right and down through the shell, with or without a focused window", () => {
    for (const focusedId of ["w-1", null]) {
      const context = opContext(tabBarFixture({ activeWindowId: "w-1" }), focusedId);
      void run("window.split.right", context);
      void run("window.split.down", context);
      expect(vi.mocked(context.shell.openSplit).mock.calls).toEqual([["right"], ["bottom"]]);
    }
  });

  it("Should dispatch reopen without requiring a focused window [UT-052]", () => {
    const context = opContext(null, null);
    void run("window.tab.reopen", context);
    expect(context.shell.reopenClosed).toHaveBeenCalledExactlyOnceWith(null);
  });

  it("Should ignore a jump slot beyond the bar's tabs", () => {
    const context = opContext(tabBarFixture(), "w-2");
    void run("window.tab.jump.8", context);
    expect(context.shell.activateWindow).not.toHaveBeenCalled();
  });
});

describe("cmd-palette client-op table — splits", () => {
  it.each(["w-2", "w-3"])(
    "Should route split commands to the latest focus %s [US-012]",
    focusedId => {
      const context = opContext(tabBarFixture(), "w-2");
      // The shown client view can still name w-2 while a directional focus to w-3 awaits its answer.
      vi.mocked(context.manager.directionalFocusId).mockReturnValue(focusedId);
      void run("window.unsplit", context);
      void run("window.tab.move_left", context);
      void run("window.tab.move_right", context);
      for (const edge of ["left", "right", "top", "bottom"])
        void run(`window.tile.${edge}`, context);

      expect(context.manager.unsplitWindow).toHaveBeenCalledExactlyOnceWith(focusedId);
      expect(vi.mocked(context.manager.moveTab).mock.calls).toEqual([
        [focusedId, "left"],
        [focusedId, "right"],
      ]);
      expect(vi.mocked(context.manager.tileWindow).mock.calls).toEqual([
        [focusedId, "left"],
        [focusedId, "right"],
        [focusedId, "top"],
        [focusedId, "bottom"],
      ]);
    }
  );

  it("Should route each swap direction to the controller's directional swap [#1658]", () => {
    const context = opContext(tabBarFixture(), "w-2");
    for (const direction of ["left", "right", "up", "down"]) {
      void run(`window.swap.${direction}`, context);
    }
    expect(vi.mocked(context.manager.swapDirection).mock.calls).toEqual([
      ["left"],
      ["right"],
      ["up"],
      ["down"],
    ]);
  });

  it("Should no-op split ops without a focused window and keep retired ids unhandled [US-018]", () => {
    const context = opContext(null, null);
    void run("window.unsplit", context);
    void run("window.tile.left", context);
    expect(context.manager.unsplitWindow).not.toHaveBeenCalled();
    expect(context.manager.tileWindow).not.toHaveBeenCalled();
    for (const retired of [
      "window.minimize",
      "window.zoom",
      "window.toggle_floating",
      "window.tile.top-left",
      "window.merge_all",
      "window.tab.detach",
    ]) {
      expect(paletteClientOp(retired)).toBeNull();
    }
  });
});

describe("cmd-palette client-op table — navigation v2", () => {
  it("Should focus the previous MRU window and skip entries that no longer exist [UT-072]", () => {
    const context = opContext(null, "w-2");
    context.state.client.focusOrder = ["w-2", "w-closed", "w-1"];

    void run("window.focus.last", context);

    expect(context.shell.activateWindow).toHaveBeenCalledExactlyOnceWith("w-1");
  });

  it("Should share stable desktop order with numeric switching and no-op missing slots [UT-073]", () => {
    const context = opContext(null, null);
    context.state.desktops = [
      { id: "desktop:c", order: 1 },
      { id: "desktop:b", order: 0 },
      { id: "desktop:a", order: 0 },
    ];

    void run("desktop.switch.2", context);
    expect(context.manager.switchDesktop).toHaveBeenCalledExactlyOnceWith("desktop:b");

    void run("desktop.switch.9", context);
    expect(context.manager.switchDesktop).toHaveBeenCalledOnce();
  });

  it("Should move the focused window to a desktop slot in switcher order and no-op onto its own desktop", () => {
    const context = opContext(null, "w-2");
    context.state.desktops = [
      { id: "desktop:c", order: 1 },
      { id: "desktop:b", order: 0 },
      { id: "desktop:a", order: 0 },
    ];

    void run("window.move_to_desktop.3", context);
    expect(context.manager.moveWindowToDesktop).toHaveBeenCalledExactlyOnceWith("w-2", "desktop:c");

    void run("window.move_to_desktop.1", context);
    void run("window.move_to_desktop.9", context);
    expect(context.manager.moveWindowToDesktop).toHaveBeenCalledOnce();

    const unfocused = opContext(null, null);
    unfocused.state.desktops = [{ id: "desktop:b", order: 0 }];
    void run("window.move_to_desktop.1", unfocused);
    expect(unfocused.manager.moveWindowToDesktop).not.toHaveBeenCalled();
  });

  it("Should route session and attention actions through their shared shell owners [UT-074]", () => {
    const context = opContext(null, null);
    void run("session.cycle.next", context);
    void run("session.focus.attention", context);

    expect(context.shell.cycleSession).toHaveBeenCalledExactlyOnceWith("next");
    expect(context.shell.focusAttention).toHaveBeenCalledOnce();
  });

  it("Should toggle side chats in the focused session window only [UT-054]", () => {
    const focused = vi.fn();
    const other = vi.fn();
    const stopFocused = subscribeSessionSideToggle("w-2", focused);
    const stopOther = subscribeSessionSideToggle("w-3", other);
    try {
      void run("session.side.toggle", opContext(tabBarFixture(), "w-2"));
      void run("session.side.toggle", opContext(null, null));

      expect(focused).toHaveBeenCalledOnce();
      expect(other).not.toHaveBeenCalled();
    } finally {
      stopFocused();
      stopOther();
    }
  });

  it("Should open the checkpoint rewind picker in the focused session window only [S5]", () => {
    const focused = vi.fn();
    const other = vi.fn();
    const stopFocused = subscribeWindowSessionRewindPicker("w-2", focused);
    const stopOther = subscribeWindowSessionRewindPicker("w-3", other);
    try {
      void run("session.rewind", opContext(tabBarFixture(), "w-2"));
      void run("session.rewind", opContext(null, null));

      expect(focused).toHaveBeenCalledOnce();
      expect(other).not.toHaveBeenCalled();
    } finally {
      stopFocused();
      stopOther();
    }
  });

  it("Should toggle the session panel in the focused session window only", () => {
    const focused = vi.fn();
    const other = vi.fn();
    const stopFocused = subscribeSessionPanelToggle("w-2", focused);
    const stopOther = subscribeSessionPanelToggle("w-3", other);
    try {
      void run("session.panel.toggle", opContext(tabBarFixture(), "w-2"));
      void run("session.panel.toggle", opContext(null, null));

      expect(focused).toHaveBeenCalledOnce();
      expect(other).not.toHaveBeenCalled();
    } finally {
      stopFocused();
      stopOther();
    }
  });

  it("Should toggle the terminal of the session that has the focus, also from that terminal", () => {
    const first = vi.fn();
    const second = vi.fn();
    const stopFirst = subscribeSessionTerminalToggle("w-1", {
      toggle: first,
      showList: vi.fn(),
      holds: () => false,
    });
    const stopSecond = subscribeSessionTerminalToggle("w-3", {
      toggle: second,
      showList: vi.fn(),
      holds: windowId => windowId === "w-2",
    });
    try {
      void run("session.terminal.toggle", opContext(tabBarFixture(), "w-1"));
      expect(first).toHaveBeenCalledOnce();
      expect(second).not.toHaveBeenCalled();

      void run("session.terminal.toggle", opContext(tabBarFixture(), "w-2"));
      expect(first).toHaveBeenCalledOnce();
      expect(second).toHaveBeenCalledOnce();

      void run("session.terminal.toggle", opContext(null, null));
      expect(first).toHaveBeenCalledOnce();
      expect(second).toHaveBeenCalledOnce();
    } finally {
      stopFirst();
      stopSecond();
    }
  });
});

describe("cmd-palette client-op table — absorbed palette rows", () => {
  it("Should raise the sessions catalog through its shell owner", () => {
    const context = opContext(null, null);
    void run("shell.sessions.toggle", context);
    expect(context.shell.toggleSessions).toHaveBeenCalledOnce();
  });

  it("Should route directional focus through the shell, which hands it the keyboard [#1655]", () => {
    const context = opContext(null, null);
    void run("window.focus.right", context);
    expect(context.shell.focusDirection).toHaveBeenCalledExactlyOnceWith("right");
    expect(context.manager.focusDirection).not.toHaveBeenCalled();
  });

  it("Should open Processes left running through its shell owner", () => {
    const context = opContext(null, null);
    void run("processes.left_running", context);
    expect(context.shell.openLeftRunning).toHaveBeenCalledOnce();
  });
});

describe("cmd-palette client-op table — daemon view/navigate/url", () => {
  it("Should switch to the profile supplied by a daemon client command", () => {
    // Invariant: delegated profile selection uses the daemon's merged arguments.
    // Owner: client-command dispatch; canonical suite: this client-op table suite.
    const context = opContext(null, null);
    void run("profile.use", context, {
      action: { kind: "client_op", op: "profile.use" },
      args: { profile: "  research  " },
    });
    expect(context.shell.useProfile).toHaveBeenCalledExactlyOnceWith("research");
  });

  it("Should open a palette view from the daemon view.open payload [RD0022]", () => {
    const context = opContext(null, null);
    void run("view.open", context, {
      action: { kind: "view", view: "sessions" },
      args: {},
    });
    expect(context.shell.openPaletteView).toHaveBeenCalledExactlyOnceWith("sessions");
  });

  it("Should navigate through the same port local dispatch uses [RD0022]", () => {
    // Invariant: daemon navigation preserves the command's lifecycle intent and arguments.
    // Owner: client-command dispatch; canonical suite: this existing navigation case.
    const context = opContext(null, null);
    void run("navigate", context, {
      action: { kind: "navigate", app: "settings" },
      args: { pathname: "/settings/profiles", flow: "create", name: "dispatch-palette" },
    });
    expect(context.navigate).toHaveBeenCalledExactlyOnceWith("settings", "/settings/profiles", {
      flow: "create",
      name: "dispatch-palette",
    });
  });

  it("Should open a URL through the same port local dispatch uses [RD0022]", () => {
    const context = opContext(null, null);
    void run("url.open", context, {
      action: { kind: "url", url: "https://example.com/docs" },
      args: {},
    });
    expect(context.openUrl).toHaveBeenCalledExactlyOnceWith("https://example.com/docs");
  });

  it("Should refuse malformed daemon payloads for view, navigate, and url [RD0022]", () => {
    const context = opContext(null, null);
    expect(() => run("view.open", context, { action: { kind: "view" } })).toThrow(
      "malformed view.open payload"
    );
    expect(() => run("navigate", context, { action: { kind: "tool", app: "loops" } })).toThrow(
      "malformed navigate payload"
    );
    expect(() => run("url.open", context, null)).toThrow("malformed url.open payload");
    expect(context.shell.openPaletteView).not.toHaveBeenCalled();
    expect(context.navigate).not.toHaveBeenCalled();
    expect(context.openUrl).not.toHaveBeenCalled();
  });
});
