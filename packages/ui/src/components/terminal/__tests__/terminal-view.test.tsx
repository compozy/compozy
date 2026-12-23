import { act, render, screen, waitFor } from "@testing-library/react";
import * as React from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { TERMINAL_FONT_BUDGET_MS } from "../terminal-fonts";
import { destroyTerminalInstances } from "../terminal-registry";
import { TERMINAL_SCROLLBAR_HIDE_MS } from "../terminal-scrollbar";
import { TerminalView, type TerminalViewHandle } from "../terminal-view";
import { createFakeFontFaceSet, installFakeFontFaceSet } from "./fake-font-face-set";
import { createFakeEngine, type FakeEngine } from "./fake-terminal-engine";

function cssFontFamily(stack: string): string {
  const style = document.createElement("span").style;
  style.fontFamily = stack;
  return style.fontFamily;
}

/**
 * Canonical suite for the `TerminalView` primitive (UT-080, UT-081, UT-082).
 *
 * Invariant: one emulator per identity survives mount and unmount without
 * disposal and rebinds to whichever view is showing it; its palette comes from
 * the terminal tokens and follows a theme change; read-only suppresses local
 * input; renderer fallback is scoped to a single instance; a proposed size
 * never mutates the emulator; a live font change is written only once its
 * stack is resident, never by a superseded change, and re-proposes the fit; a
 * row is as tall as its CSS line height; the alternate screen changes the
 * padding and the fit once; the scrollbar follows a person, not the output; and
 * the keyboard stays with the view while input closes and opens again.
 */

/**
 * The canonical ramp as `tokens.css` declares it, installed where production
 * puts it.
 *
 * These are the `--terminal-*` names, not the `--color-terminal-*` utility
 * adapters: the bridge resolves the canonical identity, and an adapter that
 * stopped pointing at it must not be able to hide behind a passing test.
 */
const TERMINAL_TOKENS: Record<string, string> = {
  "--terminal-bg": "#131211",
  "--terminal-fg": "#e3e1de",
  "--terminal-cursor": "#f7f6f4",
  "--terminal-selection": "rgba(255, 255, 255, 0.16)",
  "--terminal-ansi-0": "#2a2927",
  "--terminal-ansi-1": "#e0635a",
  "--terminal-ansi-9": "#ef837b",
  "--terminal-ansi-15": "#f7f6f4",
};

let instanceCounter = 0;

function nextInstanceId(): string {
  instanceCounter += 1;
  return `term-fixture-${instanceCounter}`;
}

function loaderFor(engine: FakeEngine) {
  return () => Promise.resolve(engine);
}

/**
 * jsdom performs no layout, so the DOM boundary models it: every element has a
 * rendered box unless a test collapses it, the way a hidden ancestor would.
 */
function modelLayout(rendered: boolean): void {
  Object.defineProperty(HTMLElement.prototype, "getClientRects", {
    configurable: true,
    writable: true,
    value: () => (rendered ? [new DOMRect(0, 0, 840, 600)] : []) as unknown as DOMRectList,
  });
}

const nativeGetClientRects = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  "getClientRects"
);

beforeEach(() => {
  modelLayout(true);
  for (const [token, value] of Object.entries(TERMINAL_TOKENS)) {
    document.documentElement.style.setProperty(token, value);
  }
});

let restoreFonts: (() => void) | null = null;

afterEach(() => {
  destroyTerminalInstances(() => true);
  restoreFonts?.();
  restoreFonts = null;
  if (nativeGetClientRects) {
    Object.defineProperty(HTMLElement.prototype, "getClientRects", nativeGetClientRects);
  } else {
    Reflect.deleteProperty(HTMLElement.prototype, "getClientRects");
  }
  for (const token of Object.keys(TERMINAL_TOKENS)) {
    document.documentElement.style.removeProperty(token);
  }
  document.documentElement.classList.remove("theme-switched");
  document.documentElement.style.removeProperty("--font-mono");
});

/**
 * Restyles the view's container, then touches the root the way the Code font
 * setter does. jsdom resolves no `var()`, so the family is set on the container
 * directly; the root mutation is what the emulator actually listens to.
 */
function changeCodeFont(
  rerender: (ui: React.ReactElement) => void,
  view: (fontFamily: string) => React.ReactElement,
  fontFamily: string
): void {
  rerender(view(fontFamily));
  document.documentElement.style.setProperty("--font-mono", fontFamily);
}

describe("TerminalView", () => {
  it("Should bind search results and navigation only to the mounted buffer", async () => {
    const engine = createFakeEngine();
    const addon = engine.createSearchAddon();
    const dispose = vi.fn();
    let publish: (event: { resultCount: number; resultIndex: number }) => void = () => undefined;
    vi.spyOn(addon, "onDidChangeResults").mockImplementation(listener => {
      publish = event => listener(event);
      return { dispose };
    });
    const find = vi.spyOn(addon, "findNext").mockReturnValue(true);
    const previous = vi.spyOn(addon, "findPrevious");
    const clear = vi.spyOn(addon, "clearDecorations");
    engine.createSearchAddon = () => addon;
    const ref = React.createRef<TerminalViewHandle>();
    const view = render(
      <TerminalView
        aria-label="Terminal"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        handleRef={ref}
      />
    );
    const results = vi.fn();
    const unsubscribe = ref.current!.onSearchResults(results);
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    expect(terminal.options.allowProposedApi).toBe(true);
    const scroll = vi.spyOn(terminal, "scrollPages");
    expect(ref.current!.findNext("build", { caseSensitive: true, incremental: true })).toBe(true);
    expect(find).toHaveBeenCalledWith(
      "build",
      expect.objectContaining({
        caseSensitive: true,
        incremental: true,
        decorations: expect.any(Object),
      })
    );
    publish({ resultIndex: 2, resultCount: 12 });
    expect(results).toHaveBeenLastCalledWith({ current: 3, total: 12, limited: false });
    ref.current!.findPrevious("build", { caseSensitive: true });
    expect(previous).toHaveBeenCalledOnce();
    ref.current!.scrollPages(-1);
    expect(scroll).toHaveBeenCalledWith(-1);
    ref.current!.clearSearch();
    expect(clear).toHaveBeenCalledOnce();
    find.mockImplementationOnce(() => {
      throw new SyntaxError("invalid expression");
    });
    expect(ref.current!.findNext("[", { regex: true })).toBe(false);
    expect(results).toHaveBeenLastCalledWith(expect.objectContaining({ invalidRegex: true }));
    const notifications = results.mock.calls.length;
    publish({ resultIndex: -1, resultCount: 0 });
    expect(results).toHaveBeenCalledTimes(notifications);
    expect(results).toHaveBeenLastCalledWith(expect.objectContaining({ invalidRegex: true }));
    ref.current!.findNext("ready", { regex: true });
    publish({ resultIndex: 0, resultCount: 1 });
    expect(results).toHaveBeenLastCalledWith({ current: 1, total: 1, limited: false });
    clear.mockClear();
    terminal.acceptKeyEvent(
      new KeyboardEvent("keydown", { key: "K", ctrlKey: true, shiftKey: true })
    );
    expect(clear).toHaveBeenCalledOnce();
    expect(results).toHaveBeenLastCalledWith({ current: null, total: 0, limited: false });
    unsubscribe();
    view.unmount();
    expect(dispose).toHaveBeenCalledOnce();
  });

  it("Should report new output above the bottom even when the scrollback ring stays full", async () => {
    const engine = createFakeEngine();
    const ref = React.createRef<TerminalViewHandle>();
    render(
      <TerminalView
        aria-label="Terminal"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        handleRef={ref}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    const active = terminal.buffer.active;
    Object.assign(active, { viewportY: 3, baseY: 12 });
    let parsed: () => void = vi.fn();
    vi.spyOn(terminal, "onWriteParsed").mockImplementation(listener => {
      parsed = () => listener();
      return { dispose: vi.fn() };
    });
    const positions = vi.fn();
    const stop = ref.current!.onScrollPosition(positions);
    parsed();
    parsed();
    await waitFor(() =>
      expect(positions).toHaveBeenCalledWith({
        viewportY: 3,
        baseY: 12,
        atBottom: false,
        output: true,
      })
    );
    expect(positions).toHaveBeenCalledOnce();
    stop();
  });

  it("Should keep one emulator across mounts and build its palette from terminal tokens", async () => {
    const engine = createFakeEngine();
    const instanceId = nextInstanceId();
    const first = render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={instanceId}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    terminal.write("first screen");

    first.unmount();
    expect(terminal.disposed).toBe(false);

    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={instanceId}
      />
    );
    await waitFor(() => expect(engine.lastTerminal().openedIn).toHaveLength(1));
    expect(engine.terminals).toHaveLength(1);
    expect(engine.lastTerminal().writes).toEqual(["first screen"]);

    const theme = terminal.options.theme ?? {};
    expect(theme.background).toBe("#131211");
    expect(theme.foreground).toBe("#e3e1de");
    expect(theme.black).toBe("#2a2927");
    expect(theme.brightRed).toBe("#ef837b");
    expect(theme.brightWhite).toBe("#f7f6f4");
  });

  it("Should resolve the palette from the canonical tokens, not the utility aliases", async () => {
    const engine = createFakeEngine();
    // The utility adapters are what Tailwind generates; they are not the
    // bridge's source. Pointing one somewhere else must not change the screen.
    document.documentElement.style.setProperty("--color-terminal-bg", "#ff0000");
    document.documentElement.style.setProperty("--color-terminal-ansi-1", "#ff0000");

    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));

    const theme = engine.lastTerminal().options.theme ?? {};
    expect(theme.background).toBe("#131211");
    expect(theme.red).toBe("#e0635a");

    document.documentElement.style.removeProperty("--color-terminal-bg");
    document.documentElement.style.removeProperty("--color-terminal-ansi-1");
  });

  it("Should rebind input, selection and renderer callbacks to the view that reattached", async () => {
    const engine = createFakeEngine();
    const instanceId = nextInstanceId();
    const firstData = vi.fn();
    const firstSelection = vi.fn();
    const secondData = vi.fn();
    const secondSelection = vi.fn();
    const secondRenderer = vi.fn();

    const first = render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={instanceId}
        onData={firstData}
        onSelectionChange={firstSelection}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    first.unmount();

    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={instanceId}
        onData={secondData}
        onRendererChange={secondRenderer}
        onSelectionChange={secondSelection}
      />
    );
    await waitFor(() => expect(secondRenderer).toHaveBeenCalledWith("webgl"));

    terminal.emitData("ls\r");
    terminal.emitSelectionChange("expected 201, received 500");

    expect(secondData).toHaveBeenCalledWith("ls\r");
    expect(secondSelection).toHaveBeenCalledWith("expected 201, received 500");
    // The unmounted view is gone, not merely quiet: a binding left on the first
    // mount would deliver a live terminal's keystrokes to a dead component.
    expect(firstData).not.toHaveBeenCalled();
    expect(firstSelection).not.toHaveBeenCalled();
    expect(engine.terminals).toHaveLength(1);
    expect(terminal.disposed).toBe(false);
  });

  it("Should reconfigure a reattached buffer for the view now showing it", async () => {
    const engine = createFakeEngine();
    const instanceId = nextInstanceId();
    const writableData = vi.fn();
    const watcherData = vi.fn();

    const writable = render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={instanceId}
        onData={writableData}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    expect(terminal.options.disableStdin).toBe(false);
    writable.unmount();

    render(
      <TerminalView
        aria-label="Terminal output — watching"
        engineLoader={loaderFor(engine)}
        instanceId={instanceId}
        onData={watcherData}
        readOnly
      />
    );
    await waitFor(() => expect(terminal.options.disableStdin).toBe(true));

    terminal.emitData("rm -rf /\r");

    expect(watcherData).not.toHaveBeenCalled();
    expect(writableData).not.toHaveBeenCalled();
    expect(terminal.options.cursorBlink).toBe(false);
  });

  it("Should keep following theme changes after a reattach", async () => {
    const engine = createFakeEngine();
    const instanceId = nextInstanceId();
    const first = render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={instanceId}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    first.unmount();

    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={instanceId}
      />
    );
    await waitFor(() => expect(terminal.options.theme?.background).toBe("#131211"));

    document.documentElement.style.setProperty("--terminal-bg", "#050403");
    document.documentElement.classList.add("theme-switched");

    await waitFor(() => expect(terminal.options.theme?.background).toBe("#050403"));
  });

  it("Should repaint when only the root data-theme flips", async () => {
    const engine = createFakeEngine();
    const style = document.createElement("style");
    style.textContent = ':root[data-theme="light"] { --terminal-bg: #ffffff; }';
    document.head.append(style);
    document.documentElement.style.removeProperty("--terminal-bg");
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();

    document.documentElement.dataset.theme = "light";
    try {
      await waitFor(() => expect(terminal.options.theme?.background).toBe("#ffffff"));
      expect(terminal.options.minimumContrastRatio).toBe(4.5);
      document.documentElement.dataset.theme = "dark";
      await waitFor(() => expect(terminal.options.minimumContrastRatio).toBe(1));
    } finally {
      delete document.documentElement.dataset.theme;
      style.remove();
    }
  });

  it("Should apply cursor and scrollback preferences to the same live buffer and preserve a static viewer", async () => {
    const engine = createFakeEngine();
    const instanceId = nextInstanceId();
    const loader = loaderFor(engine);
    const view = (readOnly: boolean) => (
      <TerminalView
        aria-label="Terminal output"
        instanceId={instanceId}
        engineLoader={loader}
        cursorStyle="underline"
        cursorBlink={false}
        scrollbackLines={50000}
        minimumContrastRatio={7}
        readOnly={readOnly}
      />
    );
    const { rerender } = render(view(false));
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    expect(terminal.options).toMatchObject({
      cursorStyle: "underline",
      cursorBlink: false,
      scrollback: 50000,
      minimumContrastRatio: 7,
    });
    rerender(view(true));
    expect(terminal.options).toMatchObject({
      cursorStyle: "block",
      cursorInactiveStyle: "outline",
      cursorBlink: false,
      disableStdin: true,
    });
    rerender(view(false));
    expect(terminal.options.cursorStyle).toBe("underline");
    expect(engine.terminals).toHaveLength(1);
  });

  it.each(["MacIntel", "Linux x86_64"])(
    "Should zoom only the focused buffer on %s and reset to the current theme",
    async platform => {
      const platformSpy = vi.spyOn(navigator, "platform", "get").mockReturnValue(platform);
      try {
        const engine = createFakeEngine();
        const loader = loaderFor(engine);
        const handle = React.createRef<TerminalViewHandle>();
        render(
          <>
            <TerminalView aria-label="First" instanceId={nextInstanceId()} engineLoader={loader} />
            <TerminalView
              aria-label="Second"
              instanceId={nextInstanceId()}
              engineLoader={loader}
              handleRef={handle}
            />
          </>
        );
        await waitFor(() => expect(engine.terminals).toHaveLength(2));
        const terminal = engine.lastTerminal();
        const base = terminal.options.fontSize ?? 0;
        const press = (key: string) =>
          terminal.acceptKeyEvent(
            new KeyboardEvent("keydown", {
              key,
              ctrlKey: platform !== "MacIntel",
              metaKey: platform === "MacIntel",
            })
          );
        expect(press("=")).toBe(false);
        await waitFor(() => expect(terminal.options.fontSize).toBe(base + 1));
        expect(engine.terminals[0]?.options.fontSize).toBe(base);
        expect(press("0")).toBe(false);
        await waitFor(() => expect(terminal.options.fontSize).toBe(base));
        expect(press("-")).toBe(false);
        await waitFor(() => expect(terminal.options.fontSize).toBe(base - 1));
        handle.current?.resetZoom();
        await waitFor(() => expect(terminal.options.fontSize).toBe(base));
      } finally {
        platformSpy.mockRestore();
      }
    }
  );

  it("Should resolve the write promise only after the emulator reports the parse", async () => {
    const engine = createFakeEngine();
    const handleRef = React.createRef<TerminalViewHandle>();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        handleRef={handleRef}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));

    const parsed = vi.fn();
    void handleRef.current?.write("output").then(parsed);
    await Promise.resolve();
    expect(parsed).not.toHaveBeenCalled();

    engine.lastTerminal().completeWrite(0);
    await waitFor(() => expect(parsed).toHaveBeenCalledOnce());
  });

  it("Should suppress local input and still the cursor when read-only", async () => {
    const engine = createFakeEngine();
    const onData = vi.fn();
    render(
      <TerminalView
        aria-label="Terminal output — watching"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        onData={onData}
        readOnly
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();

    terminal.emitData("rm -rf /\r");

    expect(onData).not.toHaveBeenCalled();
    expect(terminal.options.disableStdin).toBe(true);
    expect(terminal.options.cursorBlink).toBe(false);
    expect(terminal.options.cursorInactiveStyle).toBe("outline");
  });

  it("Should forward local input when the view is writable", async () => {
    const engine = createFakeEngine();
    const onData = vi.fn();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        onData={onData}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));

    engine.lastTerminal().emitData("ls\r");

    expect(onData).toHaveBeenCalledWith("ls\r");
    expect(engine.lastTerminal().options.disableStdin).toBe(false);
    // An idle writable pane keeps the solid block; only a watching view is hollow.
    expect(engine.lastTerminal().options.cursorInactiveStyle).toBe("block");
  });

  it("Should fall back to the DOM renderer per pane when WebGL cannot start", async () => {
    const failing = createFakeEngine({ rendererFailure: "activate" });
    const healthy = createFakeEngine();
    const onFailingRenderer = vi.fn();
    const onHealthyRenderer = vi.fn();

    render(
      <TerminalView
        aria-label="Failing pane"
        engineLoader={loaderFor(failing)}
        instanceId={nextInstanceId()}
        onRendererChange={onFailingRenderer}
      />
    );
    await waitFor(() => expect(onFailingRenderer).toHaveBeenCalledWith("dom"));

    render(
      <TerminalView
        aria-label="Healthy pane"
        engineLoader={loaderFor(healthy)}
        instanceId={nextInstanceId()}
        onRendererChange={onHealthyRenderer}
      />
    );

    // The second pane still tries WebGL: one pane's failure is never a
    // process-global latch.
    await waitFor(() => expect(onHealthyRenderer).toHaveBeenCalledWith("webgl"));
    expect(healthy.rendererAddons).toHaveLength(1);
  });

  it("Should fall back to the DOM renderer per pane when the addon cannot be built", async () => {
    const failing = createFakeEngine({ rendererFailure: "construct" });
    const onRendererChange = vi.fn();
    render(
      <TerminalView
        aria-label="Failing pane"
        engineLoader={loaderFor(failing)}
        instanceId={nextInstanceId()}
        onRendererChange={onRendererChange}
      />
    );

    await waitFor(() => expect(onRendererChange).toHaveBeenCalledWith("dom"));
    expect(failing.rendererAddons).toHaveLength(0);
    expect(failing.lastTerminal().disposed).toBe(false);
  });

  it("Should fall back for that pane alone when a live renderer loses its context", async () => {
    const engine = createFakeEngine();
    const onRendererChange = vi.fn();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        onRendererChange={onRendererChange}
      />
    );
    await waitFor(() => expect(onRendererChange).toHaveBeenCalledWith("webgl"));

    act(() => engine.rendererAddons[0].loseContext());

    await waitFor(() => expect(onRendererChange).toHaveBeenLastCalledWith("dom"));
    expect(engine.rendererAddons[0].disposed).toBe(true);
    expect(engine.lastTerminal().disposed).toBe(false);
  });

  it("Should suspend only the hidden renderer and restore its existing buffer and fit", async () => {
    const engine = createFakeEngine({ proposedDimensions: { cols: 90, rows: 31 } });
    const propose = vi.fn();
    const loader = loaderFor(engine);
    const id = nextInstanceId();
    const view = (visible: boolean) => (
      <TerminalView
        aria-label="Terminal"
        instanceId={id}
        engineLoader={loader}
        visible={visible}
        onProposeDimensions={propose}
      />
    );
    const { rerender } = render(view(true));
    await waitFor(() => expect(engine.rendererAddons).toHaveLength(1));
    const terminal = engine.lastTerminal();
    expect(terminal.options.scrollback).toBe(5000);
    vi.useFakeTimers();
    try {
      rerender(view(false));
      expect(terminal.options.cursorBlink).toBe(false);
      act(() => {
        vi.advanceTimersByTime(14_999);
      });
      expect(engine.rendererAddons[0].disposed).toBe(false);
      act(() => {
        vi.advanceTimersByTime(1);
      });
      expect(engine.rendererAddons[0].disposed).toBe(true);
      expect(terminal.disposed).toBe(false);
      rerender(view(true));
      expect(terminal.options.cursorBlink).toBe(true);
      expect(engine.rendererAddons).toHaveLength(2);
      expect(engine.terminals).toHaveLength(1);
      expect(propose).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should retry one context loss and keep DOM rendering after a second loss", async () => {
    const engine = createFakeEngine();
    const change = vi.fn();
    render(
      <TerminalView
        aria-label="Terminal"
        instanceId={nextInstanceId()}
        engineLoader={loaderFor(engine)}
        onRendererChange={change}
      />
    );
    await waitFor(() => expect(engine.rendererAddons).toHaveLength(1));
    vi.useFakeTimers();
    try {
      act(() => engine.rendererAddons[0].loseContext());
      expect(change).toHaveBeenLastCalledWith("dom");
      act(() => {
        vi.advanceTimersByTime(1000);
      });
      expect(change).toHaveBeenLastCalledWith("webgl");
      act(() => engine.rendererAddons[1].loseContext());
      act(() => {
        vi.advanceTimersByTime(5000);
      });
      expect(change).toHaveBeenLastCalledWith("dom");
      expect(engine.rendererAddons).toHaveLength(2);
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should report a proposed size without resizing, and resize only when told", async () => {
    const engine = createFakeEngine({ proposedDimensions: { cols: 132, rows: 44 } });
    const onProposeDimensions = vi.fn();
    const handleRef = React.createRef<TerminalViewHandle>();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        handleRef={handleRef}
        instanceId={nextInstanceId()}
        onProposeDimensions={onProposeDimensions}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    await waitFor(() => expect(onProposeDimensions).toHaveBeenCalledWith({ cols: 132, rows: 44 }));

    expect(engine.lastTerminal().resizes).toEqual([]);

    handleRef.current?.applyDimensions({ cols: 96, rows: 28 });

    expect(engine.lastTerminal().resizes).toEqual([{ cols: 96, rows: 28 }]);
  });

  it("Should measure once per frame and skip unchanged resize proposals", async () => {
    let notify: () => void = vi.fn();
    const dimensions = { cols: 96, rows: 32 };
    const engine = createFakeEngine({ proposedDimensions: dimensions });
    const proposal = vi.fn();
    const disconnect = vi.fn();
    const pending = new Map<number, FrameRequestCallback>();
    let next = 0;
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(callback: () => void) {
          notify = callback;
        }
        observe = vi.fn();
        disconnect = disconnect;
      }
    );
    vi.stubGlobal("requestAnimationFrame", (callback: FrameRequestCallback) => {
      pending.set(++next, callback);
      return next;
    });
    vi.stubGlobal("cancelAnimationFrame", (id: number) => pending.delete(id));
    function frame() {
      const callbacks = Array.from(pending.values());
      pending.clear();
      for (const callback of callbacks) callback(0);
    }
    try {
      const view = render(
        <TerminalView
          aria-label="Terminal"
          instanceId={nextInstanceId()}
          engineLoader={loaderFor(engine)}
          onProposeDimensions={proposal}
        />
      );
      await waitFor(() => expect(proposal).toHaveBeenCalledOnce());
      notify();
      notify();
      expect(pending.size).toBe(1);
      act(frame);
      expect(proposal).toHaveBeenCalledOnce();
      dimensions.cols = 112;
      notify();
      notify();
      act(frame);
      expect(proposal).toHaveBeenCalledTimes(2);
      expect(proposal).toHaveBeenLastCalledWith({ cols: 112, rows: 32 });
      notify();
      view.unmount();
      expect(disconnect).toHaveBeenCalledOnce();
      expect(pending.size).toBe(0);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("Should drop the padding on the alternate screen and ask for one new fit per switch", async () => {
    const dimensions = { cols: 96, rows: 32 };
    const engine = createFakeEngine({ proposedDimensions: dimensions });
    const proposal = vi.fn();
    render(
      <TerminalView
        aria-label="Terminal"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        onProposeDimensions={proposal}
        style={{ paddingLeft: 12 }}
      />
    );
    await waitFor(() => expect(proposal).toHaveBeenCalledOnce());
    const view = screen.getByRole("log", { name: "Terminal" });
    const terminal = engine.lastTerminal();
    expect(view).toHaveAttribute("data-screen", "normal");
    // The gutter is the right-hand padding, so it matches the left one.
    expect(terminal.options.overviewRuler).toEqual({ width: 12 });

    Object.assign(dimensions, { cols: 99, rows: 34 });
    view.style.paddingLeft = "0px";
    terminal.emitBufferChange("alternate");
    expect(view).toHaveAttribute("data-screen", "alternate");
    await waitFor(() => expect(proposal).toHaveBeenCalledTimes(2));
    expect(proposal).toHaveBeenLastCalledWith({ cols: 99, rows: 34 });
    expect(terminal.options.overviewRuler).toEqual({ width: 1 });

    // The daemon answers with a resize. It is not a second switch.
    terminal.resize(99, 34);
    await new Promise(resolve => requestAnimationFrame(resolve));
    expect(proposal).toHaveBeenCalledTimes(2);
  });

  it("Should make a row as tall as the CSS line height, whatever the face measures", async () => {
    // A face whose own content height is 1.3 times its size, like the product mono.
    let contentRatio = 1.3;
    vi.stubGlobal(
      "OffscreenCanvas",
      class {
        getContext() {
          return {
            font: "",
            measureText(this: { font: string }) {
              const size = Number.parseFloat(this.font);
              return {
                fontBoundingBoxAscent: size * (contentRatio - 0.3),
                fontBoundingBoxDescent: size * 0.3,
              };
            },
          };
        }
      }
    );
    try {
      const view = (instanceId: string, engine: FakeEngine) => (
        <TerminalView
          aria-label="Terminal"
          engineLoader={loaderFor(engine)}
          instanceId={instanceId}
          style={{ fontFamily: "monospace", fontSize: "10px", lineHeight: "1.3" }}
        />
      );
      const tall = createFakeEngine();
      render(view(nextInstanceId(), tall));
      await waitFor(() => expect(tall.terminals).toHaveLength(1));
      expect(tall.lastTerminal().options.lineHeight).toBeCloseTo(1);

      contentRatio = 1;
      const short = createFakeEngine();
      render(view(nextInstanceId(), short));
      await waitFor(() => expect(short.terminals).toHaveLength(1));
      expect(short.lastTerminal().options.lineHeight).toBeCloseTo(1.3);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("Should show the scrollbar while a person scrolls and hide it after the last scroll", async () => {
    const engine = createFakeEngine();
    render(
      <TerminalView
        aria-label="Terminal"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const view = screen.getByRole("log", { name: "Terminal" });
    const terminal = engine.lastTerminal();
    await waitFor(() => expect(view).toHaveAttribute("data-screen"));

    vi.useFakeTimers();
    try {
      terminal.emitScroll({ viewportY: 40, baseY: 40 });
      expect(view).not.toHaveAttribute("data-scrolling");

      terminal.emitScroll({ viewportY: 30, baseY: 40 });
      expect(view).toHaveAttribute("data-scrolling");
      vi.advanceTimersByTime(TERMINAL_SCROLLBAR_HIDE_MS - 1);
      terminal.emitScroll({ viewportY: 20, baseY: 40 });
      vi.advanceTimersByTime(TERMINAL_SCROLLBAR_HIDE_MS - 1);
      expect(view).toHaveAttribute("data-scrolling");
      vi.advanceTimersByTime(1);
      expect(view).not.toHaveAttribute("data-scrolling");
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should keep the keyboard on the view while input closes and give it back when input opens", async () => {
    const engine = createFakeEngine();
    const engineLoader = loaderFor(engine);
    const instanceId = nextInstanceId();
    const view = (readOnly: boolean) => (
      <TerminalView
        aria-label="Terminal"
        engineLoader={engineLoader}
        instanceId={instanceId}
        readOnly={readOnly}
      />
    );
    const { rerender } = render(view(false));
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const grid = screen.getByRole("log", { name: "Terminal" });
    await waitFor(() => expect(grid).toHaveAttribute("data-screen"));
    const { textarea } = engine.lastTerminal();
    act(() => textarea?.focus());

    rerender(view(true));
    expect(grid).toHaveFocus();
    // Focus that lands in the grid comes back to the view, never to a dead cursor.
    act(() => textarea?.focus());
    expect(grid).toHaveFocus();
    expect(textarea?.tabIndex).toBe(-1);

    rerender(view(false));
    expect(textarea).toHaveFocus();
  });

  it("Should not propose a size for a view whose layout produced no box", async () => {
    modelLayout(false);
    const engine = createFakeEngine({ proposedDimensions: { cols: 12, rows: 4 } });
    const onProposeDimensions = vi.fn();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        onProposeDimensions={onProposeDimensions}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    await waitFor(() => expect(engine.lastTerminal().openedIn).toHaveLength(1));

    expect(onProposeDimensions).not.toHaveBeenCalled();
    expect(engine.lastTerminal().resizes).toEqual([]);
  });

  it("Should not propose a size for a view the visibility API reports hidden", async () => {
    const engine = createFakeEngine({ proposedDimensions: { cols: 12, rows: 4 } });
    const onProposeDimensions = vi.fn();
    const checkVisibility = vi.fn(() => false);
    const original = Object.getOwnPropertyDescriptor(HTMLElement.prototype, "checkVisibility");
    Object.defineProperty(HTMLElement.prototype, "checkVisibility", {
      configurable: true,
      value: checkVisibility,
      writable: true,
    });
    try {
      render(
        <TerminalView
          aria-label="Terminal output"
          engineLoader={loaderFor(engine)}
          instanceId={nextInstanceId()}
          onProposeDimensions={onProposeDimensions}
        />
      );
      await waitFor(() => expect(engine.terminals).toHaveLength(1));
      await waitFor(() => expect(checkVisibility).toHaveBeenCalled());
    } finally {
      if (original) Object.defineProperty(HTMLElement.prototype, "checkVisibility", original);
      else Reflect.deleteProperty(HTMLElement.prototype, "checkVisibility");
    }

    expect(onProposeDimensions).not.toHaveBeenCalled();
    expect(engine.lastTerminal().resizes).toEqual([]);
  });

  it("Should expose the selected scrollback range for quoting", async () => {
    const engine = createFakeEngine();
    const handleRef = React.createRef<TerminalViewHandle>();
    const onSelectionChange = vi.fn();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        handleRef={handleRef}
        instanceId={nextInstanceId()}
        onSelectionChange={onSelectionChange}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));

    engine.lastTerminal().emitSelectionChange("expected 201, received 500");

    expect(onSelectionChange).toHaveBeenCalledWith("expected 201, received 500");
    // The emulator counts rows from zero; the quote block, `--lines A-B` and
    // the journal all count from one, so the conversion happens here, once.
    expect(handleRef.current?.getSelectionRange()).toEqual({
      startLine: 13,
      endLine: 15,
      text: "expected 201, received 500",
    });
  });

  it("Should normalize an upward selection into an ordered quote range", async () => {
    const engine = createFakeEngine({
      selectionPosition: {
        start: { x: 4, y: 14 },
        end: { x: 0, y: 12 },
      },
    });
    const handleRef = React.createRef<TerminalViewHandle>();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        handleRef={handleRef}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));

    engine.lastTerminal().emitSelectionChange("expected 201, received 500");

    expect(handleRef.current?.getSelectionRange()).toEqual({
      startLine: 13,
      endLine: 15,
      text: "expected 201, received 500",
    });
  });

  it("Should hold what is written before the emulator exists, in order", async () => {
    const engine = createFakeEngine();
    const engineLoad: { land?: () => void } = {};
    const handleRef = React.createRef<TerminalViewHandle>();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={() =>
          new Promise(resolve => {
            engineLoad.land = () => resolve(engine);
          })
        }
        handleRef={handleRef}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engineLoad.land).toBeDefined());

    // A stream that starts painting immediately writes into nothing until the
    // engine lands — and none of it may be lost.
    const parsed = vi.fn();
    handleRef.current?.applyDimensions({ cols: 40, rows: 10 });
    void handleRef.current?.write("first").then(parsed);
    handleRef.current?.reset();
    void handleRef.current?.write("second").then(parsed);

    engineLoad.land?.();
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    // The size applied before the first byte is applied first here too.
    expect(terminal.resizes).toEqual([{ cols: 40, rows: 10 }]);
    expect(parsed).not.toHaveBeenCalled();

    terminal.completeWrite(0);
    await waitFor(() => expect(parsed).toHaveBeenCalledTimes(1));
    // Serialized: the second write only starts once the first has been parsed.
    expect(terminal.writes).toEqual(["first", "second"]);
    terminal.completeWrite(1);
    await waitFor(() => expect(parsed).toHaveBeenCalledTimes(2));
  });

  it("Should keep live operations behind a startup write still being parsed", async () => {
    const engine = createFakeEngine();
    const engineLoad: { land?: () => void } = {};
    const handleRef = React.createRef<TerminalViewHandle>();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={() =>
          new Promise(resolve => {
            engineLoad.land = () => resolve(engine);
          })
        }
        handleRef={handleRef}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engineLoad.land).toBeDefined());

    void handleRef.current?.write("startup");
    engineLoad.land?.();
    await waitFor(() => expect(engine.lastTerminal().writes).toEqual(["startup"]));

    handleRef.current?.applyDimensions({ cols: 120, rows: 36 });
    handleRef.current?.reset();
    void handleRef.current?.write("live");
    expect(engine.lastTerminal().resizes).toEqual([]);
    expect(engine.lastTerminal().resetCount).toBe(0);
    expect(engine.lastTerminal().writes).toEqual(["startup"]);

    engine.lastTerminal().completeWrite(0);
    await waitFor(() => expect(engine.lastTerminal().writes).toEqual(["startup", "live"]));
    expect(engine.lastTerminal().resizes).toEqual([{ cols: 120, rows: 36 }]);
    expect(engine.lastTerminal().resetCount).toBe(1);
    engine.lastTerminal().completeWrite(1);
  });

  it("Should reject queued writes when loading fails and retry on a later mount", async () => {
    const engine = createFakeEngine();
    const loadFailure = new Error("terminal chunk unavailable");
    let attempts = 0;
    const retryingLoader = () => {
      attempts += 1;
      return attempts === 1 ? Promise.reject(loadFailure) : Promise.resolve(engine);
    };
    const handleRef = React.createRef<TerminalViewHandle>();
    const first = render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={retryingLoader}
        handleRef={handleRef}
        instanceId={nextInstanceId()}
      />
    );
    const firstOutcome = vi.fn();
    void handleRef.current?.write("first attempt").then(
      () => firstOutcome("resolved"),
      cause => firstOutcome(cause)
    );

    await waitFor(() => expect(firstOutcome).toHaveBeenCalledExactlyOnceWith(loadFailure));
    first.unmount();

    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={retryingLoader}
        handleRef={handleRef}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const secondOutcome = vi.fn();
    void handleRef.current?.write("second attempt").then(secondOutcome);
    engine.lastTerminal().completeWrite(0);

    await waitFor(() => expect(secondOutcome).toHaveBeenCalledOnce());
    expect(attempts).toBe(2);
  });

  it("Should not announce attachment when a startup write is abandoned", async () => {
    const engine = createFakeEngine();
    const engineLoad: { land?: () => void } = {};
    const handleRef = React.createRef<TerminalViewHandle>();
    const onAttached = vi.fn();
    const { unmount } = render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={() =>
          new Promise(resolve => {
            engineLoad.land = () => resolve(engine);
          })
        }
        handleRef={handleRef}
        instanceId={nextInstanceId()}
        onAttached={onAttached}
      />
    );
    await waitFor(() => expect(engineLoad.land).toBeDefined());
    void handleRef.current?.write("startup").catch(() => undefined);
    engineLoad.land?.();
    await waitFor(() => expect(engine.lastTerminal().writes).toEqual(["startup"]));

    unmount();
    destroyTerminalInstances(() => true);
    await Promise.resolve();
    await Promise.resolve();

    expect(onAttached).not.toHaveBeenCalled();
  });

  it("Should keep queued output through a StrictMode remount", async () => {
    const engine = createFakeEngine();
    const engineLoad: { land?: () => void } = {};
    const handleRef = React.createRef<TerminalViewHandle>();
    const view = (
      <TerminalView
        aria-label="Terminal output"
        engineLoader={() =>
          new Promise(resolve => {
            engineLoad.land = () => resolve(engine);
          })
        }
        handleRef={handleRef}
        instanceId={nextInstanceId()}
      />
    );
    render(<React.StrictMode>{view}</React.StrictMode>);
    await waitFor(() => expect(engineLoad.land).toBeDefined());

    // StrictMode tears an effect down and sets it up again on the same mount.
    // Output queued across that is still perfectly valid and must survive.
    const outcome = vi.fn();
    void handleRef.current?.write("still valid").then(
      () => outcome("resolved"),
      () => outcome("rejected")
    );
    await Promise.resolve();
    expect(outcome).not.toHaveBeenCalled();

    engineLoad.land?.();
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    engine.lastTerminal().completeWrite(0);

    await waitFor(() => expect(outcome).toHaveBeenCalledExactlyOnceWith("resolved"));
  });

  it("Should refuse a live write whose view went away before it was drawn", async () => {
    const engine = createFakeEngine();
    const handleRef = React.createRef<TerminalViewHandle>();
    const { unmount } = render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        handleRef={handleRef}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();

    const outcome = vi.fn();
    // Rejected, never resolved: the client reads a resolve as "drawn" and would
    // return credit and resume past bytes nobody ever saw.
    const write = handleRef.current?.write("never drawn").then(
      () => outcome("resolved"),
      () => outcome("rejected")
    );

    unmount();
    destroyTerminalInstances(() => true);
    await write;

    expect(outcome).toHaveBeenCalledExactlyOnceWith("rejected");
    // A parse callback that arrives afterwards changes nothing.
    terminal.completeWrite(0);
    await Promise.resolve();
    expect(outcome).toHaveBeenCalledOnce();
  });

  it("Should keep the grid reachable by assistive technology", async () => {
    const engine = createFakeEngine();
    const { getByRole } = render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        screenReaderMode
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));

    expect(getByRole("log", { name: "Terminal output" })).toBeInTheDocument();
    await waitFor(() => expect(engine.lastTerminal().options.screenReaderMode).toBe(true));
  });

  it("Should handle editing and scrollback without turning shell Ctrl keys into commands", async () => {
    const platform = vi.spyOn(window.navigator, "platform", "get").mockReturnValue("MacIntel");
    try {
      const engine = createFakeEngine();
      render(
        <TerminalView
          aria-label="Terminal"
          engineLoader={loaderFor(engine)}
          instanceId={nextInstanceId()}
        />
      );
      await waitFor(() => expect(engine.terminals).toHaveLength(1));
      const terminal = engine.lastTerminal();
      const input = vi.spyOn(terminal, "input");
      const paste = vi.spyOn(terminal, "paste");
      const clear = vi.spyOn(terminal, "clear");
      const scroll = vi.spyOn(terminal, "scrollPages");
      const press = (key: string, mods: KeyboardEventInit) =>
        terminal.acceptKeyEvent(new KeyboardEvent("keydown", { key, ...mods }));
      expect(press("k", { metaKey: true })).toBe(false);
      expect(clear).not.toHaveBeenCalled();
      press("K", { metaKey: true, shiftKey: true });
      expect(clear).toHaveBeenCalledOnce();
      press("PageUp", { shiftKey: true });
      expect(scroll).toHaveBeenCalledWith(-1);
      press("ArrowLeft", { metaKey: true });
      press("ArrowRight", { metaKey: true });
      press("ArrowLeft", { altKey: true });
      press("ArrowRight", { altKey: true });
      press("Backspace", { altKey: true });
      press("Backspace", { metaKey: true });
      expect(input.mock.calls.map(([bytes]) => bytes)).toEqual([
        "\x01",
        "\x05",
        "\x1bb",
        "\x1bf",
        "\x17",
        "\x15",
      ]);
      for (const key of ["c", "d", "l", "r", "w"]) expect(press(key, { ctrlKey: true })).toBe(true);
      Object.assign(terminal.modes, { bracketedPasteMode: true });
      press("Enter", { shiftKey: true });
      expect(paste).toHaveBeenCalledWith("\n");
      Object.assign(terminal.buffer.active, { type: "alternate" });
      expect(press("Enter", { shiftKey: true })).toBe(true);
      expect(press("ArrowLeft", { altKey: true })).toBe(true);
      expect(paste).toHaveBeenCalledOnce();
    } finally {
      platform.mockRestore();
    }
  });

  it("Should map a wrapped URL after wide cells and require an explicit modifier", async () => {
    const engine = createFakeEngine();
    const create = engine.createTerminal;
    const activate = vi.fn();
    const release = vi.fn();
    const register = vi.fn<ReturnType<typeof create>["registerLinkProvider"]>(() => ({
      dispose: release,
    }));
    engine.createTerminal = options => {
      const term = create(options);
      const rows = [["界", "", " ", "h", "t", "t", "p", "s"], [..."://a.co "]];
      Object.assign(term.buffer.active, {
        getNullCell: () => ({}),
        getLine: (y: number) =>
          rows[y] && {
            isWrapped: y > 0,
            getCell: (x: number) => ({
              getWidth: () => (y === 0 && x < 2 ? (x === 0 ? 2 : 0) : 1),
              getChars: () => rows[y]?.[x] ?? "",
            }),
          },
      });
      term.resize(8, 2);
      term.registerLinkProvider = register;
      return term;
    };
    const view = render(
      <TerminalView
        aria-label="Terminal"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        linkProvider={text => [
          {
            start: text.indexOf("https"),
            end: text.indexOf(".co") + 3,
            hint: "Open",
            actionLabel: "Open",
            open: activate,
          },
        ]}
      />
    );
    await waitFor(() => expect(register).toHaveBeenCalledOnce());
    const provider = register.mock.calls[0]![0];
    const provided = vi.fn<Parameters<typeof provider.provideLinks>[1]>();
    provider.provideLinks(2, provided);
    expect(provided).toHaveBeenCalledOnce();
    const link = provided.mock.calls[0]![0]![0]!;
    expect(link.text).toBe("https://a.co");
    expect(link.range).toEqual({ start: { x: 4, y: 1 }, end: { x: 7, y: 2 } });
    link.activate(new MouseEvent("click"), link.text);
    expect(activate).not.toHaveBeenCalled();
    link.activate(new MouseEvent("click", { ctrlKey: true }), link.text);
    expect(activate).toHaveBeenCalledOnce();
    view.unmount();
    expect(release).toHaveBeenCalledOnce();
  });

  it("Should keep the primary clipboard, zoom and palette keys off the shell on Linux and Windows", async () => {
    const engine = createFakeEngine();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
      />
    );
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    const key = (value: string, code: string) =>
      new KeyboardEvent("keydown", { key: value, code, ctrlKey: true });

    expect(terminal.acceptKeyEvent(key("v", "KeyV"))).toBe(false);
    expect(terminal.acceptKeyEvent(key("k", "KeyK"))).toBe(false);
    expect(terminal.acceptKeyEvent(key("0", "Digit0"))).toBe(false);
    expect(terminal.acceptKeyEvent(key("c", "KeyC"))).toBe(true);
    // An unbound Ctrl chord is the shell's: ⌃W deletes a word.
    expect(terminal.acceptKeyEvent(key("w", "KeyW"))).toBe(true);

    terminal.emitSelectionChange("selected output");
    expect(terminal.acceptKeyEvent(key("c", "KeyC"))).toBe(true);
    expect(
      terminal.acceptKeyEvent(
        new KeyboardEvent("keydown", { key: "C", code: "KeyC", ctrlKey: true, shiftKey: true })
      )
    ).toBe(false);
  });

  it("Should hand only host-bound chords to the host and send Ctrl chords to the shell on macOS", async () => {
    const platform = vi.spyOn(navigator, "platform", "get").mockReturnValue("MacIntel");
    try {
      const engine = createFakeEngine();
      const bindsOnly = (chord: string) => (event: KeyboardEvent) =>
        `${event.altKey ? "alt+" : ""}${event.code}` === chord;
      const instanceId = nextInstanceId();
      const engineLoader = loaderFor(engine);
      const view = (predicate: (event: KeyboardEvent) => boolean) => (
        <TerminalView
          aria-label="Terminal output"
          engineLoader={engineLoader}
          instanceId={instanceId}
          isHostShortcut={predicate}
        />
      );
      const { rerender } = render(view(bindsOnly("alt+KeyH")));
      await waitFor(() => expect(engine.terminals).toHaveLength(1));
      const terminal = engine.lastTerminal();
      const press = (init: KeyboardEventInit) =>
        terminal.acceptKeyEvent(new KeyboardEvent("keydown", init));

      expect(press({ key: "˙", code: "KeyH", altKey: true })).toBe(false);
      expect(press({ key: "∆", code: "KeyJ", altKey: true })).toBe(true);
      expect(press({ key: "?", code: "Slash", shiftKey: true })).toBe(true);
      expect(press({ key: "A", code: "KeyA", shiftKey: true })).toBe(true);
      expect(press({ key: "v", code: "KeyV", metaKey: true })).toBe(false);
      expect(press({ key: "c", code: "KeyC", metaKey: true })).toBe(true);
      for (const [value, code] of [
        ["k", "KeyK"],
        ["v", "KeyV"],
        ["0", "Digit0"],
      ] as const) {
        expect(press({ key: value, code, ctrlKey: true })).toBe(true);
      }
      terminal.emitSelectionChange("selected output");
      expect(press({ key: "c", code: "KeyC", metaKey: true })).toBe(false);

      // A rebind reaches the live emulator without recreating it.
      rerender(view(bindsOnly("alt+KeyJ")));
      expect(press({ key: "˙", code: "KeyH", altKey: true })).toBe(true);
      expect(press({ key: "∆", code: "KeyJ", altKey: true })).toBe(false);
      expect(engine.terminals).toHaveLength(1);
    } finally {
      platform.mockRestore();
    }
  });

  it("Should gate the first paint on a missing font stack and clear the glyph atlas once it lands", async () => {
    const fonts = createFakeFontFaceSet();
    restoreFonts = installFakeFontFaceSet(fonts);
    const engine = createFakeEngine();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        style={{ fontFamily: '"Test Mono", monospace', fontSize: "12px" }}
      />
    );

    await waitFor(() => expect(fonts.loadCalls).toHaveLength(1));
    // The stack is still loading and the budget has not elapsed: opening the
    // emulator now would rasterize tofu into the atlas.
    expect(engine.terminals).toHaveLength(0);

    fonts.settleLoads();
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    await waitFor(() => expect(engine.lastTerminal().clearTextureAtlasCount).toBe(1));
    // The clear alone leaves a blank canvas; the repaint is what puts the now
    // correctly-rasterized rows back on screen.
    expect(engine.lastTerminal().refreshCount).toBeGreaterThanOrEqual(2);
  });

  it("Should attach without clearing the glyph atlas when the font stack was already resident", async () => {
    const fonts = createFakeFontFaceSet(['12px "Test Mono"']);
    restoreFonts = installFakeFontFaceSet(fonts);
    const engine = createFakeEngine();
    render(
      <TerminalView
        aria-label="Terminal output"
        engineLoader={loaderFor(engine)}
        instanceId={nextInstanceId()}
        style={{ fontFamily: '"Test Mono", monospace', fontSize: "12px" }}
      />
    );

    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    expect(fonts.loadCalls).toHaveLength(0);
    await act(async () => {});
    expect(engine.lastTerminal().clearTextureAtlasCount).toBe(0);
  });

  it("Should write a live font change only once its stack is resident, painting a palette change at once", async () => {
    const fonts = createFakeFontFaceSet(['12px "Test Mono"']);
    restoreFonts = installFakeFontFaceSet(fonts);
    const engine = createFakeEngine();
    const engineLoader = loaderFor(engine);
    const instanceId = nextInstanceId();
    const view = (fontFamily: string) => (
      <TerminalView
        aria-label="Terminal output"
        engineLoader={engineLoader}
        instanceId={instanceId}
        style={{ fontFamily, fontSize: "12px" }}
      />
    );
    const { rerender } = render(view('"Test Mono", monospace'));
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();

    document.documentElement.style.setProperty("--terminal-bg", "#050403");
    changeCodeFont(rerender, view, '"Next Mono", monospace');

    await waitFor(() =>
      expect(fonts.loadCalls.map(call => call.font)).toEqual(['12px "Next Mono"'])
    );
    // The palette never waits on type; the face does, because writing it now
    // would measure the cell and rasterize the atlas with the fallback.
    await waitFor(() => expect(terminal.options.theme?.background).toBe("#050403"));
    expect(terminal.options.fontFamily).toBe(cssFontFamily('"Test Mono", monospace'));

    // Past the first-paint budget the old face still paints: measuring now would
    // pin the fallback's cell size, and a late face only repaints glyphs.
    await act(() => new Promise(resolve => setTimeout(resolve, TERMINAL_FONT_BUDGET_MS + 100)));
    expect(terminal.options.fontFamily).toBe(cssFontFamily('"Test Mono", monospace'));

    fonts.settleLoads();
    await waitFor(() =>
      expect(terminal.options.fontFamily).toBe(cssFontFamily('"Next Mono", monospace'))
    );
  });

  it("Should not let a superseded font load overwrite a newer font", async () => {
    const fonts = createFakeFontFaceSet(['12px "Test Mono"', '12px "Resident Mono"']);
    restoreFonts = installFakeFontFaceSet(fonts);
    const engine = createFakeEngine();
    const engineLoader = loaderFor(engine);
    const instanceId = nextInstanceId();
    const view = (fontFamily: string) => (
      <TerminalView
        aria-label="Terminal output"
        engineLoader={engineLoader}
        instanceId={instanceId}
        style={{ fontFamily, fontSize: "12px" }}
      />
    );
    const { rerender } = render(view('"Test Mono", monospace'));
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();

    changeCodeFont(rerender, view, '"Slow Mono", monospace');
    await waitFor(() => expect(fonts.loadCalls).toHaveLength(1));
    changeCodeFont(rerender, view, '"Resident Mono", monospace');
    await waitFor(() =>
      expect(terminal.options.fontFamily).toBe(cssFontFamily('"Resident Mono", monospace'))
    );

    // The older face lands last; its write belongs to a change nobody wants now.
    fonts.settleLoads();
    await act(async () => {});
    expect(terminal.options.fontFamily).toBe(cssFontFamily('"Resident Mono", monospace'));
  });

  it("Should propose a new size after a font change re-measures the cell", async () => {
    const fonts = createFakeFontFaceSet(['12px "Test Mono"', '12px "Wide Mono"']);
    restoreFonts = installFakeFontFaceSet(fonts);
    const engine = createFakeEngine({ proposedDimensions: { cols: 132, rows: 44 } });
    const onProposeDimensions = vi.fn();
    const engineLoader = loaderFor(engine);
    const instanceId = nextInstanceId();
    const view = (fontFamily: string) => (
      <TerminalView
        aria-label="Terminal output"
        engineLoader={engineLoader}
        instanceId={instanceId}
        onProposeDimensions={onProposeDimensions}
        style={{ fontFamily, fontSize: "12px" }}
      />
    );
    const { rerender } = render(view('"Test Mono", monospace'));
    await waitFor(() => expect(onProposeDimensions).toHaveBeenCalledTimes(1));

    // The container did not resize, so only the metrics write can ask for the
    // fit a different cell size now produces.
    changeCodeFont(rerender, view, '"Wide Mono", monospace');

    await waitFor(() => expect(onProposeDimensions).toHaveBeenCalledTimes(2));
    expect(engine.lastTerminal().options.fontFamily).toBe(cssFontFamily('"Wide Mono", monospace'));
    expect(engine.lastTerminal().resizes).toEqual([]);
  });

  it("Should ignore root style changes while its host is detached and catch up on reattach", async () => {
    const engine = createFakeEngine();
    const engineLoader = loaderFor(engine);
    const instanceId = nextInstanceId();
    const view = () => (
      <TerminalView
        aria-label="Terminal output"
        engineLoader={engineLoader}
        instanceId={instanceId}
        style={{ fontFamily: '"Test Mono", monospace', fontSize: "12px" }}
      />
    );
    const first = render(view());
    await waitFor(() => expect(engine.terminals).toHaveLength(1));
    const terminal = engine.lastTerminal();
    first.unmount();

    // A detached node resolves no real styles; reading one would write
    // fallback metrics and an empty palette into a buffer that is still alive.
    document.documentElement.style.setProperty("--terminal-bg", "#050403");
    await act(async () => {});
    expect(terminal.options.theme?.background).toBe("#131211");
    expect(terminal.options.fontFamily).toBe(cssFontFamily('"Test Mono", monospace'));

    render(view());
    await waitFor(() => expect(terminal.options.theme?.background).toBe("#050403"));
    expect(terminal.options.fontFamily).toBe(cssFontFamily('"Test Mono", monospace'));
  });
});
