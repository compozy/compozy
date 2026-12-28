import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, onTestFinished, vi } from "vitest";
import { BrowserDeviceToolbar } from "../browser-device-toolbar";
import { BrowserAnnotationOverlay } from "../browser-annotation-overlay";
import { AgentBrowserCursor } from "../agent-browser-cursor";
import { acceptsStreamInput, renderFrame } from "../../hooks/use-headless-browser-surface";
import {
  browserCanvasSize,
  browserCursor,
  browserPageViewport,
  browserPoint,
  installBrowserInput,
} from "../../lib/browser-input";
import type { BrowserWireInput } from "../../lib/browser-wire-client";
import { BrowserPageFirstKeys, type BrowserShellKey } from "../../lib/browser-shell-keys";

const viewport = { mode: "freeform", width: 640, height: 320 };
function measurePane(width: number, height: number) {
  type Entry = { contentRect: { width: number; height: number } };
  let report: (entries: Entry[]) => void;
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(callback: typeof report) {
        report = callback;
      }
      observe() {
        report([{ contentRect: { width, height } }]);
      }
      disconnect() {}
    }
  );
  return (width: number, height: number) => {
    act(() => report([{ contentRect: { width, height } }]));
  };
}
function toolbar(readOnly = false) {
  const onResize = vi.fn();
  render(
    <BrowserDeviceToolbar
      viewport={viewport}
      readOnly={readOnly}
      onResize={onResize}
      onClose={vi.fn()}
    />
  );
  return onResize;
}
describe("BrowserDeviceToolbar", () => {
  it("uses daemon preset ids and resets to fill", async () => {
    measurePane(640, 320);
    const onResize = toolbar();
    expect(screen.getAllByRole("option")).toHaveLength(19);
    await userEvent.selectOptions(screen.getByLabelText("Device"), "iphone-14-pro-max");
    expect(onResize).toHaveBeenCalledWith({
      mode: "preset",
      preset_id: "iphone-14-pro-max",
      width: 430,
      height: 932,
    });
    expect(screen.getAllByText("Fill")).toHaveLength(1);
    expect(screen.getByText("Width")).toBeVisible();
    expect(screen.getByText("Height")).toBeVisible();
    expect(screen.getByRole("option", { name: "Nest Hub · Size only" })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Nest Hub Max · Size only" })).toBeInTheDocument();
    expect(
      screen.getByRole("option", { name: "iPhone 14 Pro Max · 3× · Touch" })
    ).toBeInTheDocument();
    expect(screen.getByText(/640 × 320 · 100%/)).toBeVisible();
    await userEvent.selectOptions(screen.getByLabelText("Device"), "fill");
    expect(onResize).toHaveBeenLastCalledWith({ ...viewport, mode: "fill" });
  });
  it("keeps an invalid size local and discards it on Escape", () => {
    const onResize = toolbar();
    const width = screen.getByLabelText("Viewport width");
    fireEvent.change(width, { target: { value: "4097" } });
    fireEvent.blur(width);
    expect(screen.getByRole("alert")).toHaveTextContent("4,096");
    expect(onResize).not.toHaveBeenCalled();
    fireEvent.keyDown(width, { key: "Escape" });
    expect(width).toHaveValue(640);
  });
  it("preserves the aspect ratio and swaps dimensions on rotation", async () => {
    const onResize = toolbar();
    await userEvent.click(screen.getByRole("button", { name: "Lock aspect ratio" }));
    const height = screen.getByLabelText("Viewport height");
    fireEvent.change(height, { target: { value: "400" } });
    fireEvent.blur(height);
    expect(onResize).toHaveBeenCalledWith({ mode: "freeform", width: 800, height: 400 });
    await userEvent.click(screen.getByRole("button", { name: "Rotate" }));
    expect(onResize).toHaveBeenLastCalledWith({ mode: "freeform", width: 320, height: 640 });
  });
  it("resizes from the keyboard and blocks viewer changes", () => {
    const onResize = toolbar();
    fireEvent.keyDown(screen.getByLabelText("Resize width"), { key: "ArrowRight" });
    expect(onResize).toHaveBeenCalledWith({ ...viewport, width: 641 });
  });
  it("disables the viewer controls", () => {
    toolbar(true);
    expect(screen.getByLabelText("Device")).toBeDisabled();
    expect(screen.getByLabelText("Resize height")).toBeDisabled();
    expect(screen.getByLabelText("Rotate")).toBeDisabled();
  });
  it.each([1, 2, 3])("keeps the frame centered at DPR %i without stretching either axis", dpr => {
    const wide = browserCanvasSize({ width: 900, height: 320 }, viewport, dpr);
    expect(wide.frame).toEqual({ left: 130, top: 0, width: 640, height: 320 });
    expect(wide.width).toBe(640 * dpr);
    expect(wide.height).toBe(320 * dpr);
    const tall = browserCanvasSize({ width: 320.5, height: 480 }, viewport, dpr);
    expect(tall.frame).toEqual({
      left: 0,
      top: Math.round(159.875 * dpr) / dpr,
      width: Math.round(320.5 * dpr) / dpr,
      height: Math.round(160.25 * dpr) / dpr,
    });
    expect(tall.width).toBe(Math.round(320.5 * dpr));
    expect(tall.height).toBe(Math.round(160.25 * dpr));
    const pane = { width: 1239, height: 689 };
    const page = { width: 1139, height: 663 };
    const fixed = browserCanvasSize(pane, page, dpr);
    expect(fixed.frame).toEqual({ left: 50, top: 13, ...page });
    expect(fixed.width).toBe(page.width * dpr);
    expect(fixed.height).toBe(page.height * dpr);
  });
  it.each([1, 1.5, 2])(
    "keeps the bounds and a whole device pixel origin when a picture differs by 1 px at DPR %s",
    dpr => {
      // A pane with fractional bounds puts the page origin between device pixels before rounding.
      const pane = { width: 801.3, height: 400.7 };
      const base = browserCanvasSize(pane, viewport, dpr);
      for (const delta of [-1, 1]) {
        const picture = { width: base.width + delta, height: base.height + delta };
        const size = browserCanvasSize(pane, viewport, dpr, picture);
        expect(size.frame).toEqual(base.frame);
        expect([size.width, size.height]).toEqual([base.width, base.height]);
        expect(size.exact).toBe(true);
      }
      const { left, top, width, height } = base.frame;
      for (const edge of [left, top, left + width, top + height])
        expect(Number.isInteger(Math.round(edge * dpr * 1e6) / 1e6)).toBe(true);
    }
  );
  it.each([1.25, 2])("keeps explicit page zoom at %sx when the pane is larger", zoom => {
    const pane = { width: 1400, height: 800 };
    const { frame, width, height } = browserCanvasSize(pane, { ...viewport, zoom }, 2);
    expect(frame.width).toBe(viewport.width * zoom);
    expect(frame.height).toBe(viewport.height * zoom);
    expect(width).toBe(frame.width * 2);
    expect(height).toBe(frame.height * 2);
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  function measuredFill() {
    vi.useFakeTimers();
    measurePane(800, 400);
    const onResize = vi.fn();
    const props = {
      viewport: { ...viewport, mode: "fill" },
      onResize,
      open: false,
      zoom: 200,
      onClose: vi.fn(),
    };
    return props;
  }

  it.each([
    { mode: "preset", preset_id: "iphone-se", width: 375, height: 667 },
    { mode: "freeform", width: 800, height: 600 },
  ])("uses the measured pane for Fill after $mode and after the toolbar closes", preview => {
    vi.useFakeTimers();
    const resizePane = measurePane(1300, 640);
    const props = { onResize: vi.fn(), onClose: vi.fn(), zoom: 125, driving: true };
    const { rerender } = render(<BrowserDeviceToolbar {...props} viewport={preview} open />);
    fireEvent.change(screen.getByLabelText("Device"), { target: { value: "fill" } });
    expect(props.onResize).toHaveBeenCalledExactlyOnceWith({
      mode: "fill",
      width: 1300,
      height: 640,
    });
    const fill = { mode: "fill", width: 1040, height: 512 };
    rerender(<BrowserDeviceToolbar {...props} viewport={fill} open />);
    fireEvent.click(screen.getByRole("button", { name: "Close device toolbar" }));
    expect(props.onClose).toHaveBeenCalledOnce();
    rerender(<BrowserDeviceToolbar {...props} viewport={fill} open={false} />);
    resizePane(1379, 728);
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(props.onResize).toHaveBeenLastCalledWith(
      { mode: "fill", width: 1379, height: 728 },
      expect.anything()
    );
    rerender(
      <BrowserDeviceToolbar
        {...props}
        viewport={{ mode: "fill", width: 1103, height: 582 }}
        open={false}
      />
    );
    act(() => {
      vi.advanceTimersByTime(1000);
    });
    expect(props.onResize).toHaveBeenCalledTimes(2);
  });

  it("shrinks a free Fill surface while the previous canvas is still visible", () => {
    vi.useFakeTimers();
    const resizePane = measurePane(1379, 728);
    const onResize = vi.fn();
    const { container } = render(
      <BrowserDeviceToolbar
        viewport={{ mode: "fill", width: 1379, height: 728 }}
        open={false}
        driving={false}
        onResize={onResize}
        onClose={vi.fn()}
      >
        <canvas width={2758} height={1456} style={{ width: 1379, height: 728 }} />
      </BrowserDeviceToolbar>
    );
    const canvas = container.querySelector("canvas")!;
    const preview = canvas.parentElement?.parentElement;
    expect(preview).toHaveStyle({ width: "1379px", height: "728px" });
    resizePane(1139, 663);
    expect(preview).toHaveStyle({ width: "1139px", height: "663px" });
    resizePane(1039, 600);
    expect(preview).toHaveStyle({ width: "1039px", height: "600px" });
    expect(canvas.style.width).toBe("1379px");
    act(() => {
      vi.advanceTimersByTime(1000);
    });
    expect(onResize).not.toHaveBeenCalled();
  });
  it("leaves automatic Fill to the stream on a free page but allows an explicit resize", () => {
    const props = measuredFill();
    const { rerender } = render(<BrowserDeviceToolbar {...props} driving={false} />);
    act(() => {
      vi.advanceTimersByTime(1000);
    });
    expect(props.onResize).not.toHaveBeenCalled();
    rerender(<BrowserDeviceToolbar {...props} driving={false} open />);
    fireEvent.change(screen.getByLabelText("Device"), { target: { value: "iphone-14-pro-max" } });
    expect(props.onResize).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ mode: "preset", preset_id: "iphone-14-pro-max" })
    );
  });
  it("leaves Fill to the window that shows the page and sends its own size once on Show here", () => {
    const props = measuredFill();
    const page = (shown: boolean, width: number, height: number) => (
      <BrowserDeviceToolbar
        {...props}
        zoom={100}
        driving
        shown={shown}
        viewport={{ mode: "fill", width, height }}
      />
    );
    const settle = () =>
      act(() => {
        vi.advanceTimersByTime(10_000);
      });
    const { rerender } = render(page(true, 1280, 640));
    settle();
    expect(props.onResize).toHaveBeenCalledOnce();
    // The other window takes the page before this size arrives, and then changes its own size.
    for (const width of [1280, 1379, 1280, 800, 1379]) {
      rerender(page(false, width, 640));
      settle();
    }
    expect(props.onResize).toHaveBeenCalledOnce();
    rerender(page(true, 1379, 640));
    settle();
    expect(props.onResize).toHaveBeenCalledTimes(2);
    expect(props.onResize).toHaveBeenLastCalledWith(
      { mode: "fill", width: 800, height: 400 },
      expect.anything()
    );
    rerender(page(true, 800, 400));
    settle();
    expect(props.onResize).toHaveBeenCalledTimes(2);
  });
  it("retries a failed Fill resize but leaves the agent viewport alone", () => {
    const props = measuredFill();
    const { onResize } = props;
    const { rerender, container } = render(
      <BrowserDeviceToolbar {...props} driving={false} readOnly />
    );
    act(() => {
      vi.advanceTimersByTime(1000);
    });
    expect(onResize).not.toHaveBeenCalled();
    rerender(<BrowserDeviceToolbar {...props} driving />);
    act(() => {
      vi.advanceTimersByTime(150);
    });
    expect(onResize).toHaveBeenCalledWith(
      { mode: "fill", width: 800, height: 400 },
      expect.anything()
    );
    act(() => {
      onResize.mock.calls[0]?.[1].onError();
    });
    act(() => {
      vi.advanceTimersByTime(300);
    });
    expect(onResize).toHaveBeenCalledTimes(2);
    expect(container.querySelector("[style*=transform]")).toBeNull();
  });
  it("keeps the old raster until the new revision decodes", async () => {
    const { container } = render(<canvas width={200} height={100} />);
    const canvas = container.querySelector("canvas")!;
    const drawImage = vi.fn();
    Object.defineProperty(canvas, "getContext", { value: () => ({ drawImage }) });
    const close = vi.fn();
    vi.stubGlobal("createImageBitmap", vi.fn().mockResolvedValue({ close }));
    const stale = new AbortController();
    const pending = renderFrame(canvas, new ArrayBuffer(1), stale.signal, viewport);
    stale.abort();
    await pending;
    expect(canvas.width).toBe(200);
    expect(drawImage).not.toHaveBeenCalled();
    const display = { cssWidth: 900, cssHeight: 400, deviceWidth: 1800, deviceHeight: 800, dpr: 2 };
    const current = renderFrame(
      canvas,
      new ArrayBuffer(1),
      new AbortController().signal,
      viewport,
      display
    );
    expect(canvas.width).toBe(200);
    await current;
    expect(canvas.width).toBe(1280);
    expect(canvas.height).toBe(640);
    expect(canvas.style.width).toBe("640px");
    expect(canvas.style.height).toBe("320px");
    expect(drawImage).toHaveBeenCalledTimes(1);
    expect(close).toHaveBeenCalledTimes(2);
  });
  it.each([1, 2, 3])("keeps the page origin when a picture loses a pixel at DPR %i", async dpr => {
    const { container } = render(
      <div>
        <canvas />
      </div>
    );
    const wrapper = container.querySelector("div")!;
    const canvas = container.querySelector("canvas")!;
    const context = { drawImage: vi.fn() };
    Object.defineProperty(canvas, "getContext", { value: () => context });
    const decode = vi.fn();
    vi.stubGlobal("createImageBitmap", decode);
    const display = {
      cssWidth: 800,
      cssHeight: 400,
      deviceWidth: 800 * dpr,
      deviceHeight: 400 * dpr,
      dpr,
    };
    for (const delta of [0, -1, -2, 1, 2]) {
      const width = viewport.width * dpr + delta;
      const height = viewport.height * dpr + delta;
      decode.mockResolvedValueOnce({ width, height, close: vi.fn() });
      await renderFrame(
        canvas,
        new ArrayBuffer(1),
        new AbortController().signal,
        viewport,
        display,
        1,
        wrapper
      );
      expect(wrapper).toHaveStyle({ left: "80px", top: "40px", width: "640px", height: "320px" });
      expect(canvas).toHaveStyle({ width: "640px", height: "320px" });
      expect([canvas.width, canvas.height]).toEqual([viewport.width * dpr, viewport.height * dpr]);
      expect(context.drawImage).toHaveBeenCalledWith(expect.anything(), 0, 0, width, height);
      if (delta < 0) {
        expect(context.drawImage).toHaveBeenLastCalledWith(
          expect.anything(),
          width - 1,
          height - 1,
          1,
          1,
          width,
          height,
          -delta,
          -delta
        );
      }
    }
  });

  it.each([
    // The daemon rounds the page, so its picture has up to two pixels more or less than the pane.
    { picture: { width: 1441, height: 861 }, canvas: [1440, 861], smoothing: "low" },
    { picture: { width: 720, height: 430 }, canvas: [1440, 861], smoothing: "high" },
  ])(
    "paints $picture on a canvas of $canvas with $smoothing smoothing (UT-015)",
    async ({ picture, canvas: size, smoothing }) => {
      const { container } = render(<canvas />);
      const canvas = container.querySelector("canvas")!;
      const context = { drawImage: vi.fn(), imageSmoothingQuality: "low" };
      Object.defineProperty(canvas, "getContext", { value: () => context });
      const bitmap = { ...picture, close: vi.fn() };
      vi.stubGlobal("createImageBitmap", vi.fn().mockResolvedValue(bitmap));
      await renderFrame(
        canvas,
        new ArrayBuffer(1),
        new AbortController().signal,
        { mode: "fill", width: 1441, height: 861 },
        { cssWidth: 1440.4, cssHeight: 860.6, deviceWidth: 1440, deviceHeight: 861, dpr: 1 }
      );
      expect([canvas.width, canvas.height]).toEqual(size);
      expect(context.drawImage).toHaveBeenCalledExactlyOnceWith(
        bitmap,
        0,
        0,
        ...(smoothing === "low" ? [picture.width, picture.height] : size)
      );
      expect(context.imageSmoothingQuality).toBe(smoothing);
    }
  );
  it.each([
    {
      source: "the frame before the tab query refreshes",
      page: { ...viewport, zoom: 2 },
      tabZoom: 1,
    },
    { source: "the tab when the daemon omits zoom", page: viewport, tabZoom: 2 },
  ])("uses the zoom from $source for both paint and cursor", async ({ page, tabZoom }) => {
    const { container } = render(<canvas />);
    const canvas = container.querySelector("canvas")!;
    Object.defineProperty(canvas, "getContext", { value: () => ({ drawImage: vi.fn() }) });
    vi.stubGlobal("createImageBitmap", vi.fn().mockResolvedValue({ close: vi.fn() }));
    const display = {
      cssWidth: 1600,
      cssHeight: 900,
      deviceWidth: 3200,
      deviceHeight: 1800,
      dpr: 2,
    };
    const painted = await renderFrame(
      canvas,
      new ArrayBuffer(1),
      new AbortController().signal,
      page,
      display,
      tabZoom
    );
    expect(painted?.zoom).toBe(2);
    expect(canvas).toHaveStyle({ width: "1280px", height: "640px" });
    expect(canvas.width).toBe(2560);
    expect(canvas.height).toBe(1280);
    measurePane(display.cssWidth, display.cssHeight);
    const cursor = render(
      <AgentBrowserCursor point={{ x: 100, y: 75 }} viewport={painted!} label="Reviewer" />
    );
    expect(cursor.container.querySelector("div[aria-hidden=true]")).toHaveStyle({
      left: "360px",
      top: "280px",
    });
  });
  it("allows a first press on a free page but blocks stale input during agent control", () => {
    const control = {
      owner: "unclaimed",
      epoch: 1,
      draining: false,
      annotating: false,
      devtools: false,
    };
    const viewer = { can_drive: true, driving: false, can_close: true };
    const free = { control, viewer };
    expect(acceptsStreamInput(free, true, false)).toBe(true);
    expect(acceptsStreamInput(free, false, false)).toBe(false);
    expect(acceptsStreamInput(free, true, true)).toBe(false);
    const operator = {
      control: { ...control, owner: "human:operator" },
      viewer: { ...viewer, driving: true },
    };
    expect(acceptsStreamInput(operator, true, false)).toBe(true);
    const handoff = { ...operator, control: { ...control, owner: "agent:checkout", epoch: 2 } };
    expect(acceptsStreamInput(handoff, true, false)).toBe(false);
  });
  it("flushes held input on blur and discards queued motion and wheel events on disposal", () => {
    const canvas = document.createElement("canvas");
    const proxy = document.createElement("textarea");
    vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 320, 160));
    Object.defineProperty(canvas, "setPointerCapture", { value: vi.fn() });
    vi.stubGlobal(
      "requestAnimationFrame",
      vi.fn(() => 1)
    );
    vi.stubGlobal("cancelAnimationFrame", vi.fn());
    const send = vi.fn(() => true);
    const dispose = installBrowserInput(canvas, viewport, send, proxy);
    try {
      const key = { key: "Tab", code: "Tab", keyCode: 9, shiftKey: true };
      fireEvent.keyDown(proxy, key);
      fireEvent.pointerDown(canvas, { button: 0, buttons: 1, clientX: 10, clientY: 20 });
      fireEvent.wheel(canvas, { deltaX: 1, deltaY: 2, deltaMode: 2 });
      fireEvent.wheel(canvas, { deltaX: 3, deltaY: 4 });
      fireEvent.blur(window);
      fireEvent.keyUp(proxy, key);
      fireEvent.pointerUp(canvas, { button: 0 });
      fireEvent.compositionStart(proxy);
      fireEvent.compositionEnd(proxy, { data: "あ" });
      fireEvent.input(proxy, { data: "あ" });
      fireEvent.paste(proxy, { clipboardData: { getData: () => "value" } });
      fireEvent.input(proxy, { data: "value" });
      expect(send.mock.calls).toEqual([
        [expect.objectContaining({ action: "rawKeyDown", modifiers: 8, windowsVirtualKeyCode: 9 })],
        [expect.objectContaining({ action: "mousePressed" })],
        [expect.objectContaining({ type: "wheel", deltaX: 646, deltaY: 648 })],
        [expect.objectContaining({ action: "mouseReleased" })],
        [expect.objectContaining({ action: "keyUp" })],
        [{ type: "text", text: "あ" }],
        [{ type: "text", text: "value" }],
      ]);
      fireEvent.pointerMove(canvas, { clientX: 15, clientY: 25, buttons: 0 });
      fireEvent.wheel(canvas, { deltaY: 10 });
    } finally {
      dispose();
    }
    expect(send).toHaveBeenCalledTimes(7);
  });
  describe("shell keys on the page (UT-023)", () => {
    const keys = {
      close: { key: "w", code: "KeyW", metaKey: true },
      palette: { key: "k", code: "KeyK", metaKey: true },
      selectAll: { key: "a", code: "KeyA", metaKey: true },
      paste: { key: "v", code: "KeyV", metaKey: true },
    };
    function pageKeys() {
      const run = vi.fn();
      const keymap: Record<string, BrowserShellKey["kind"]> = {
        KeyW: "reserved",
        KeyK: "page-first",
      };
      const send = vi.fn((_input: BrowserWireInput) => true);
      const pageFirst = new BrowserPageFirstKeys();
      pageFirst.setFeatures(["key_report"]);
      const proxy = document.createElement("textarea");
      document.body.append(proxy);
      proxy.focus();
      const match = ({ code }: KeyboardEvent) => {
        const kind = keymap[code];
        return kind && { kind, run: () => run(code) };
      };
      const install = () =>
        installBrowserInput(document.createElement("canvas"), viewport, send, proxy, {
          match,
          pageFirst,
        });
      const dispose = install();
      onTestFinished(() => {
        dispose();
        pageFirst.clear();
        proxy.remove();
        vi.useRealTimers();
      });
      /** Sends one press and returns the id that its report must have. */
      const press = (key: (typeof keys)[keyof typeof keys]) => {
        fireEvent.keyDown(proxy, key);
        const input = send.mock.lastCall?.[0];
        return (input?.type === "key" && input.shortcut_id) || "";
      };
      return { run, keymap, send, pageFirst, proxy, install, dispose, press };
    }

    it("leaves tab, window and desktop keys to the shell and editing keys to the page", () => {
      const { send, proxy } = pageKeys();
      expect(fireEvent.keyDown(proxy, keys.close)).toBe(true);
      // The browser turns this one into a paste event with the text.
      expect(fireEvent.keyDown(proxy, keys.paste)).toBe(true);
      expect(send).not.toHaveBeenCalled();
      expect(fireEvent.keyDown(proxy, keys.selectAll)).toBe(false);
      expect(send).toHaveBeenCalledExactlyOnceWith(
        expect.not.objectContaining({ shortcut_id: expect.anything() })
      );
    });
    it("runs a page-first command one time, and only when the page did not use the key", () => {
      const { run, send, pageFirst, proxy, press } = pageKeys();
      const used = press(keys.palette);
      expect(send).toHaveBeenLastCalledWith(
        expect.objectContaining({ action: "rawKeyDown", code: "KeyK", text: "" })
      );
      pageFirst.report(used, true);
      pageFirst.report(used, false);
      expect(run).not.toHaveBeenCalled();
      const unused = press(keys.palette);
      expect(unused).not.toBe(used);
      fireEvent.keyDown(proxy, { ...keys.palette, repeat: true });
      fireEvent.keyUp(proxy, keys.palette);
      for (const [input] of send.mock.calls.slice(2))
        expect(input).not.toHaveProperty("shortcut_id");
      pageFirst.report(unused, false);
      pageFirst.report(unused, false);
      expect(run).toHaveBeenCalledExactlyOnceWith("KeyK");
    });
    it("keeps the wait when the first press installs the input again", () => {
      const { run, pageFirst, install, dispose, press } = pageKeys();
      const id = press(keys.palette);
      dispose();
      const again = install();
      onTestFinished(() => again());
      pageFirst.report(id, false);
      expect(run).toHaveBeenCalledOnce();
    });
    it("runs nothing for an old, unknown or late report, or after the page lost the keyboard", () => {
      vi.useFakeTimers();
      const { run, pageFirst, proxy, press } = pageKeys();
      const old = press(keys.palette);
      const late = press(keys.palette);
      pageFirst.report(old, false);
      pageFirst.report("another-client", false);
      vi.advanceTimersByTime(2000);
      pageFirst.report(late, false);
      const left = press(keys.palette);
      proxy.blur();
      proxy.focus();
      pageFirst.report(left, false);
      expect(run).not.toHaveBeenCalled();
    });
    it("uses a changed binding at once and gives the chord to the page on an older daemon", () => {
      const { run, keymap, send, pageFirst, proxy, press } = pageKeys();
      delete keymap.KeyK;
      keymap.KeyA = "reserved";
      expect(press(keys.palette)).toBe("");
      expect(fireEvent.keyDown(proxy, keys.selectAll)).toBe(true);
      expect(send).toHaveBeenCalledOnce();
      keymap.KeyK = "page-first";
      pageFirst.setFeatures(["display"]);
      expect(press(keys.palette)).toBe("");
      expect(send).toHaveBeenCalledTimes(2);
      expect(run).not.toHaveBeenCalled();
    });
  });
  it("moves the focus that the page already has to the keyboard input, and no other focus", () => {
    const canvas = document.createElement("canvas");
    canvas.tabIndex = 0;
    const proxy = document.createElement("textarea");
    const address = document.createElement("input");
    document.body.append(canvas, proxy, address);
    const install = () => installBrowserInput(canvas, viewport, () => true, proxy);
    let dispose = () => {};
    onTestFinished(() => {
      dispose();
      for (const el of [canvas, proxy, address]) el.remove();
    });
    address.focus();
    dispose = install();
    expect(address).toHaveFocus();
    dispose();
    canvas.focus();
    expect(canvas).toHaveFocus();
    dispose = install();
    expect(proxy).toHaveFocus();
  });
  it("sends the click count of the system with each press and its release", () => {
    const canvas = document.createElement("canvas");
    const proxy = document.createElement("textarea");
    vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 640, 320));
    Object.defineProperty(canvas, "setPointerCapture", { value: vi.fn() });
    const send = vi.fn((_input: unknown) => true);
    const install = () => installBrowserInput(canvas, viewport, send, proxy);
    const click = (detail: number, clientX: number) => {
      const at = { button: 0, clientX, clientY: 20 };
      // A browser gives no count in a pointer event.
      fireEvent.pointerDown(canvas, { ...at, pointerType: "mouse", buttons: 1, detail: 0 });
      fireEvent.mouseDown(canvas, { ...at, buttons: 1, detail });
      fireEvent.pointerUp(canvas, { ...at, pointerType: "mouse", detail: 0 });
    };
    let dispose = install();
    click(1, 10);
    // The first press can take control, and then the page installs its input again.
    dispose();
    dispose = install();
    try {
      click(2, 10);
      click(3, 10);
      click(1, 200);
      fireEvent.pointerDown(canvas, { button: 0, buttons: 1, pointerType: "touch", detail: 0 });
      fireEvent.pointerUp(canvas, { button: 0, pointerType: "touch", detail: 0 });
    } finally {
      dispose();
    }
    const press = (clickCount: number) => [
      [expect.objectContaining({ action: "mousePressed", clickCount })],
      [expect.objectContaining({ action: "mouseReleased", clickCount })],
    ];
    expect(send.mock.calls).toEqual([1, 2, 3, 1, 1].flatMap(press));
  });
  it.each([
    ["MacIntel", { ctrlKey: true }, { button: "right", buttons: 2, modifiers: 0 }],
    ["MacIntel", { metaKey: true }, { button: "left", buttons: 1, modifiers: 4 }],
    ["Linux x86_64", { ctrlKey: true }, { button: "left", buttons: 1, modifiers: 2 }],
  ])("sends a left click on %s with %o as %o", (platform, keys, expected) => {
    vi.spyOn(window.navigator, "platform", "get").mockReturnValue(platform);
    const canvas = document.createElement("canvas");
    const proxy = document.createElement("textarea");
    vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 640, 320));
    Object.defineProperty(canvas, "setPointerCapture", { value: vi.fn() });
    const send = vi.fn((_input: unknown) => true);
    const dispose = installBrowserInput(canvas, viewport, send, proxy);
    const mouse = { button: 0, pointerType: "mouse" };
    try {
      fireEvent.pointerDown(canvas, { ...mouse, ...keys, buttons: 1 });
      fireEvent.mouseDown(canvas, { button: 0, ...keys, buttons: 1, detail: 1 });
      // The operator lifts the key before the button.
      fireEvent.pointerUp(canvas, mouse);
      fireEvent.pointerDown(canvas, { ...mouse, buttons: 1 });
      fireEvent.mouseDown(canvas, { button: 0, buttons: 1, detail: 1 });
      fireEvent.pointerUp(canvas, mouse);
    } finally {
      dispose();
    }
    const { button } = expected;
    const plain = { button: "left", modifiers: 0 };
    expect(send.mock.calls.map(([input]) => input)).toEqual([
      expect.objectContaining({ action: "mousePressed", ...expected }),
      expect.objectContaining({ action: "mouseReleased", button, buttons: 0, modifiers: 0 }),
      expect.objectContaining({ action: "mousePressed", ...plain, buttons: 1 }),
      expect.objectContaining({ action: "mouseReleased", ...plain, buttons: 0 }),
    ]);
  });
  it("accepts only local cursor keywords", () => {
    expect(browserCursor("pointer")).toBe("pointer");
    expect(browserCursor("url(https://example.org/icon), pointer")).toBe("default");
  });
  it("translates scaled coordinates and clamps input to the viewport", () => {
    const canvas = document.createElement("canvas");
    vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(50, 30, 320, 160));
    expect(browserPoint(canvas, { clientX: 210, clientY: 110 }, viewport)).toEqual({
      x: 320,
      y: 160,
    });
    expect(browserPoint(canvas, { clientX: 30, clientY: 201 }, viewport)).toEqual({ x: 0, y: 319 });
  });
  it("maps annotation points to page pixels without applying Fill zoom twice", () => {
    const canvas = document.createElement("canvas");
    vi.spyOn(canvas, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 320, 160));
    const center = { clientX: 160, clientY: 80 };
    const page = browserPageViewport(viewport, 1.25);
    expect(browserPoint(canvas, center, page)).toEqual({ x: 256, y: 128 });
    expect(browserPageViewport({ ...page, mode: "fill" }, 1.25)).toEqual({ ...page, mode: "fill" });
  });
  it("keeps the annotation and its picks on the frozen page when the pane grows", () => {
    const resizePane = measurePane(800, 600);
    const select = vi.fn();
    render(
      <BrowserAnnotationOverlay
        viewport={{ mode: "fill", width: 800, height: 600 }}
        zoom={1}
        editor={{
          busy: false,
          tool: "select",
          marks: [],
          targets: [],
          setMarks: vi.fn(),
          setTargets: vi.fn(),
          select,
        }}
      />
    );
    const svg = screen.getByRole("img", { name: "Visual annotation" });
    const bounds = vi
      .spyOn(svg, "getBoundingClientRect")
      .mockReturnValue(new DOMRect(0, 0, 800, 600));
    const pick = (clientX: number, clientY: number) =>
      fireEvent.pointerDown(svg, { button: 0, isPrimary: true, clientX, clientY });
    pick(100, 75);
    expect(select).toHaveBeenCalledExactlyOnceWith({ point: { x: 100, y: 75 }, append: false });
    select.mockClear();
    resizePane(1200, 900);
    expect(svg).toHaveStyle({ left: "200px", top: "150px", width: "800px", height: "600px" });
    bounds.mockReturnValue(new DOMRect(200, 150, 800, 600));
    pick(90, 225);
    expect(select).not.toHaveBeenCalled();
    pick(300, 225);
    expect(select).toHaveBeenCalledExactlyOnceWith({ point: { x: 100, y: 75 }, append: false });
  });
});
