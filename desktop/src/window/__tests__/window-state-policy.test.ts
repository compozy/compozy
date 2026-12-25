import { EventEmitter } from "node:events";
import type { BrowserWindow } from "electron";
import { afterEach, describe, expect, it, vi } from "vitest";
import { placeWindow } from "../display-policy";
import { parseWindowState } from "../window-state-policy";
import { WindowPlacement } from "../window-placement";

const screenMock = vi.hoisted(() => ({
  getPrimaryDisplay: vi.fn(),
  getAllDisplays: vi.fn(),
  getDisplayMatching: vi.fn(),
  on: vi.fn(),
  off: vi.fn(),
}));
vi.mock("electron", () => ({ screen: screenMock }));
const primary = { id: 1, scaleFactor: 2, workArea: { x: 0, y: 25, width: 1920, height: 1055 } };
const left = { id: 2, scaleFactor: 1, workArea: { x: -1440, y: 0, width: 1440, height: 900 } };
const displays = [left, primary];
const centeredDefault = { x: 320, y: 152, width: 1280, height: 800 };
const saved = {
  x: -1400,
  y: 50,
  width: 1280,
  height: 800,
  maximized: false,
  display_id: 2,
  scale_factor: 1,
  fullscreen: false,
};

describe("window-state policy", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.clearAllMocks();
  });
  it("Should keep usable geometry and parse optional fields in either file version", () => {
    expect(placeWindow(saved, displays, primary).bounds).toEqual({
      x: -1400,
      y: 50,
      width: 1280,
      height: 800,
    });
    expect(parseWindowState({ ...saved, extra: true })).toEqual(saved);
    expect(parseWindowState({ ...centeredDefault, maximized: true })).toEqual({
      ...centeredDefault,
      maximized: true,
    });
    expect(parseWindowState({ ...saved, x: "100" })).toBeNull();
  });
  it.each([{ x: 3000 }, { x: 100, width: 899 }, { x: 100, height: 599 }])(
    "Should recover unusable geometry %#",
    fields => {
      expect(placeWindow({ ...saved, ...fields }, displays, primary).bounds).toEqual(
        centeredDefault
      );
    }
  );
  it("Should clamp to the largest intersection and center on primary if disconnected", () => {
    expect(placeWindow({ ...saved, x: -800, height: 1400 }, displays, primary).bounds).toEqual({
      x: -1280,
      y: 0,
      width: 1280,
      height: 900,
    });
    expect(placeWindow({ ...saved, width: 2560, height: 1400 }, [left], left).bounds).toEqual(
      left.workArea
    );
    expect(placeWindow(null, displays, primary).bounds).toEqual(centeredDefault);
    expect(
      placeWindow({ ...saved, maximized: true, fullscreen: true }, [primary], primary)
    ).toMatchObject({ bounds: centeredDefault, maximized: false, fullscreen: false });
  });
  it("Should preserve the external placement through a display change burst", () => {
    vi.useFakeTimers();
    const events = new EventEmitter();
    screenMock.on.mockImplementation(events.on.bind(events));
    screenMock.off.mockImplementation(events.off.bind(events));
    screenMock.getAllDisplays.mockReturnValue(displays);
    screenMock.getPrimaryDisplay.mockReturnValue(primary);
    const window = Object.assign(new EventEmitter(), {
      isDestroyed: () => false,
      isMaximized: () => false,
      isFullScreen: () => false,
      setBounds: vi.fn(),
      setMinimumSize: vi.fn(),
    });
    const placement = new WindowPlacement(saved);
    const save = vi.fn();
    placement.track(window as unknown as BrowserWindow, save);
    placement.restore(window as unknown as BrowserWindow);
    screenMock.getAllDisplays.mockReturnValue([primary]);
    events.emit("display-removed");
    vi.advanceTimersByTime(100);
    events.emit("display-metrics-changed");
    vi.advanceTimersByTime(249);
    expect(window.setBounds).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(window.setBounds).toHaveBeenCalledWith(centeredDefault);
    vi.advanceTimersByTime(749);
    window.emit("move");
    expect(save).not.toHaveBeenCalled();
    expect(placement.snapshot(window as unknown as BrowserWindow)).toBeNull();
    vi.advanceTimersByTime(1);
    window.emit("resize");
    expect(save).toHaveBeenCalledOnce();
    screenMock.getAllDisplays.mockReturnValue(displays);
    events.emit("display-added");
    vi.advanceTimersByTime(250);
    expect(window.setBounds).toHaveBeenLastCalledWith({
      x: -1400,
      y: 50,
      width: 1280,
      height: 800,
    });
    window.emit("closed");
    expect(events.eventNames()).toEqual([]);
  });
  // Maximize and full screen show a hidden window, so they must wait for the first page.
  it("Should maximize only at the restore and save no placement before it", () => {
    screenMock.getAllDisplays.mockReturnValue(displays);
    screenMock.getPrimaryDisplay.mockReturnValue(primary);
    screenMock.getDisplayMatching.mockReturnValue(left);
    let maximized = false;
    let fullscreen = false;
    const target = Object.assign(new EventEmitter(), {
      getNormalBounds: () => ({ x: -1400, y: 50, width: 1280, height: 800 }),
      isMaximized: () => maximized,
      isFullScreen: () => fullscreen,
      maximize: () => (maximized = true),
      setFullScreen: (value: boolean) => (fullscreen = value),
    });
    const window = target as unknown as BrowserWindow;
    const state = { ...saved, maximized: true, fullscreen: true };
    const placement = new WindowPlacement(state);
    placement.track(window, vi.fn());
    expect([maximized, fullscreen]).toEqual([false, false]);
    expect(placement.snapshot(window)).toBeNull();

    placement.restore(window);
    expect([maximized, fullscreen]).toEqual([true, true]);
    expect(placement.snapshot(window)).toEqual(state);
  });
});
