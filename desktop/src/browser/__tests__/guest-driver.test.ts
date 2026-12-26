import { EventEmitter } from "node:events";
import type { WebContents } from "electron";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import type { BrowserChord } from "../browser-keymap";
import { type Command, GuestDriver, type GuestOptions } from "../guest-driver";
import { InputLeases } from "../input-lease";
import { PageLease } from "../page-lease";

function makeGuest(
  sendCommand: (method: string, params: unknown) => Promise<unknown>,
  options?: GuestOptions
) {
  const contents = Object.assign(new EventEmitter(), {
    ipc: new EventEmitter(),
    debugger: Object.assign(new EventEmitter(), {
      attach: vi.fn(),
      detach: vi.fn(),
      isAttached: vi.fn<() => boolean>().mockReturnValue(true),
      sendCommand,
    }),
    isDestroyed: () => false,
    isDevToolsOpened: vi.fn<() => boolean>().mockReturnValue(false),
    close: vi.fn(),
    capturePage: vi.fn(),
    sendInputEvent: vi.fn(),
    setZoomFactor: vi.fn(),
    getZoomFactor: vi.fn(() => 1),
    mainFrame: { frames: [] as object[] },
  });
  const emit = vi.fn();
  const driver = new GuestDriver(contents as unknown as WebContents, emit, options);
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

it("captures the agent viewport from its own guest and preserves clipped CDP requests", async () => {
  const send = vi.fn().mockResolvedValue({ data: "clipped" });
  const { driver, contents, emit } = makeGuest(send);
  const frame = Buffer.from("guest viewport");
  contents.capturePage.mockResolvedValue({ isEmpty: () => false, toPNG: () => frame });
  const params = { format: "png", fromSurface: true };
  const shot = { ...command, method: "Page.captureScreenshot", expected_epoch: 0, params };
  driver.setAgentActive(true);
  await driver.call(shot);
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
    request_id: shot.request_id,
    result: { data: frame.toString("base64") },
  });
  expect(send).not.toHaveBeenCalled();
  const clipped = { ...params, clip: { x: 1, y: 2, width: 100, height: 80, scale: 1 } };
  await driver.call({ ...shot, params: clipped });
  expect(send).toHaveBeenLastCalledWith(shot.method, clipped, undefined);
  driver.setAgentActive(false);
  await driver.call(shot);
  expect(send).toHaveBeenLastCalledWith(shot.method, params, undefined);
  expect(contents.capturePage).toHaveBeenCalledOnce();
});

it("accepts a page observation with the current relay epoch after a takeover", async () => {
  const send = vi.fn().mockResolvedValue({ result: { value: "Title" } });
  const { driver, emit } = makeGuest(send);
  await driver.drain(2);
  const params = { expression: "document.title", silent: true, returnByValue: true };
  await driver.call({ ...command, method: "Runtime.evaluate", expected_epoch: 2, params });
  expect(send).toHaveBeenCalledExactlyOnceWith("Runtime.evaluate", params, undefined);
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
    request_id: "r",
    result: { result: { value: "Title" } },
  });
});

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

it.each([
  { message: "Not attached to an active page", error: "browser_page_inactive" },
  {
    message: "Not attached to an active page: https://a.invalid",
    error: "Browser command failed.",
  },
  { message: "No entry with passed id", error: "Browser command failed." },
])("reports $message as $error", async ({ message, error }) => {
  const { contents, driver, emit } = makeGuest(vi.fn().mockRejectedValue(new Error(message)));
  const history = { ...command, method: "Page.getNavigationHistory", expected_epoch: 0 };
  await driver.call(history);
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", { request_id: "r", error });

  // DevTools has the debugger, so a new try cannot succeed.
  contents.emit("devtools-opened");
  await driver.call(history);
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
    request_id: "r",
    error: "browser_devtools_open",
  });
});

it("keeps a stalled guest and acknowledges only after the last command settles", async () => {
  vi.useFakeTimers();
  try {
    const pending = Promise.withResolvers<void>();
    const { driver, contents, emit } = makeGuest(
      vi.fn().mockReturnValueOnce(pending.promise).mockResolvedValue({})
    );
    const call = driver.call(command);
    const drain = driver.drain(2);
    await vi.advanceTimersByTimeAsync(250);
    expect(contents.close).not.toHaveBeenCalled();
    expect(emit).not.toHaveBeenCalledWith("fence_drained", expect.anything());
    pending.resolve();
    await Promise.all([call, drain]);
    expect(emit).toHaveBeenCalledWith("fence_drained", { epoch: 2 });
  } finally {
    vi.useRealTimers();
  }
});

it("gives control to the operator while a navigation waits for its server", async () => {
  const { driver, emit } = makeGuest(vi.fn().mockReturnValue(new Promise(() => {})));
  void driver.call({ ...command, method: "Page.navigate", params: { url: "https://a.invalid" } });
  await driver.drain(2, { human: true });
  expect(emit).toHaveBeenLastCalledWith("fence_drained", { epoch: 2 });
});

it("pauses automation during DevTools and reattaches without a navigation", async () => {
  const sendCommand = vi.fn().mockResolvedValue({});
  const { contents, emit, driver } = makeGuest(sendCommand);
  const binding = { name: "compozyPageEvent", executionContextName: "compozy.page" };
  const script = { source: "observeTitle()", worldName: "compozy.page", runImmediately: true };
  const method = "Page.addScriptToEvaluateOnNewDocument";
  await driver.call({ ...command, method: "Runtime.addBinding", params: binding });
  await driver.call({ ...command, method, params: script });
  await driver.call({
    ...command,
    method,
    params: { ...script, source: "otherFrame()" },
    cdp_session_id: "child",
  });
  const attachFrames = { autoAttach: true, waitForDebuggerOnStart: false, flatten: true };
  await driver.call({ ...command, method: "Target.setAutoAttach", params: attachFrames });
  sendCommand.mockClear();
  contents.emit("devtools-opened");
  expect(contents.debugger.detach).toHaveBeenCalledOnce();
  expect(emit).toHaveBeenCalledWith("devtools", { open: true });
  await driver.call(command);
  expect(sendCommand).not.toHaveBeenCalled();
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
    request_id: "r",
    error: "browser_devtools_open",
  });
  contents.debugger.isAttached.mockReturnValue(false);
  const frame = { id: "main", loaderId: "document" };
  const context = { id: 42, name: script.worldName, auxData: { frameId: frame.id } };
  sendCommand.mockImplementation(async name => {
    if (name === "Page.getFrameTree") return { frameTree: { frame } };
    if (name === "Runtime.enable") {
      contents.debugger.emit("message", {}, "Runtime.executionContextCreated", { context });
    }
    if (name === "Target.setAutoAttach")
      contents.debugger.emit("message", {}, "Target.attachedToTarget", { sessionId: "again" });
    return {};
  });
  emit.mockClear();
  const resumed = Promise.withResolvers<void>();
  emit.mockImplementation((type, data) => {
    if (type === "devtools" && !data.open) resumed.resolve();
  });
  contents.emit("devtools-closed");
  expect(contents.debugger.attach).toHaveBeenCalledTimes(2);
  await resumed.promise;
  expect(emit.mock.calls).toEqual([
    ["cdp_event", { method: "Page.frameNavigated", params: { frame } }],
    [
      "cdp_event",
      { method: "Runtime.executionContextCreated", params: { context }, cdp_session_id: undefined },
    ],
    ["devtools", { open: false }],
    // The daemon prepares the frame at once, so it needs the debugger first.
    [
      "cdp_event",
      {
        method: "Target.attachedToTarget",
        params: { sessionId: "again" },
        cdp_session_id: undefined,
      },
    ],
  ]);
  expect(sendCommand.mock.calls).toEqual([
    ["Page.enable", {}],
    ["Page.getFrameTree"],
    ["Network.enable", { maxTotalBufferSize: 0, maxResourceBufferSize: 0, maxPostDataSize: 0 }],
    ["Runtime.enable", {}],
    ["Log.enable", {}],
    ["Runtime.addBinding", binding],
    [method, script],
    ["Page.setInterceptFileChooserDialog", { enabled: true }],
    ["Page.getLayoutMetrics"],
    ["Target.setAutoAttach", attachFrames],
  ]);
  sendCommand.mockClear();
  await driver.call(command);
  expect(sendCommand).toHaveBeenCalledExactlyOnceWith(command.method, command.params, undefined);
});

it("reports browser errors and keeps the page settings after DevTools closes", async () => {
  const sendCommand = vi.fn().mockResolvedValue({});
  const { contents, emit, driver } = makeGuest(sendCommand);
  await driver.setDisplay(false, 1);
  const settings: [string, object][] = [
    ["Emulation.setTouchEmulationEnabled", { enabled: true }],
    ["Emulation.setEmulatedMedia", { features: [{ name: "prefers-color-scheme", value: "dark" }] }],
    ["DOM.enable", {}],
    ["Overlay.enable", {}],
    [
      "Emulation.setDeviceMetricsOverride",
      { width: 390, height: 844, mobile: true, deviceScaleFactor: 0 },
    ],
  ];
  for (const [method, params] of settings)
    await driver.call({ ...command, method, params: { ...params } });
  contents.emit("devtools-opened");
  sendCommand.mockClear();
  const entry = { source: "security", level: "error", text: "Blocked a frame." };
  sendCommand.mockImplementation(async name => {
    if (name === "Log.enable") contents.debugger.emit("message", {}, "Log.entryAdded", { entry });
    return {};
  });
  emit.mockClear();
  const resumed = Promise.withResolvers<void>();
  emit.mockImplementation((type, data) => {
    if (type === "devtools" && !data.open) resumed.resolve();
  });
  contents.emit("devtools-closed");
  await resumed.promise;
  expect(emit.mock.calls).toEqual([
    ["cdp_event", { method: "Log.entryAdded", params: { entry }, cdp_session_id: undefined }],
    ["devtools", { open: false }],
  ]);
  expect(sendCommand.mock.calls.slice(-settings.length)).toEqual(settings);
});

it("keeps automation paused when the page observer cannot resume after DevTools", async () => {
  const send = vi.fn().mockResolvedValue({});
  const { driver, contents, emit } = makeGuest(send);
  const method = "Page.addScriptToEvaluateOnNewDocument";
  const params = { worldName: "compozy.page", source: "observeTitle()", runImmediately: true };
  await driver.call({ ...command, method, params });
  contents.emit("devtools-opened");
  const failed = Promise.withResolvers<void>();
  emit.mockImplementation((type, data) => {
    if (type === "devtools" && data.open) failed.resolve();
  });
  send.mockImplementation(async name => {
    if (name === method) throw new Error("Script unavailable.");
    return {};
  });
  contents.emit("devtools-closed");
  await failed.promise;
  expect(send).toHaveBeenLastCalledWith(method, params);
  await driver.call(command);
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
    request_id: "r",
    error: "browser_devtools_open",
  });
});

// Go desktoprelay.Envelope with a browser.FocusedReceiverBinding.
const fill: Command & { binding: NonNullable<Command["binding"]> } = JSON.parse(`{
  "type":"cdp_call","tab_id":"tab","driver_gen":1,"request_id":"r","cdp_session_id":"sub",
  "method":"Input.insertText","params":{"text":"example"},"expected_epoch":1,
  "binding":{"frame_id":"child","origin":"https://form.invalid","backend_node_id":42,"document_gen":1}
}`);
const { binding } = fill;
const child = { id: "child", securityOrigin: binding.origin, loaderId: "v1" };

function focusedGuest(
  options: { focused?: boolean; node?: number; beforeDescribe?: () => void } = {}
) {
  const send = vi.fn(async (method: string, _params: unknown, _session?: string) => {
    switch (method) {
      case "Page.getFrameTree":
        return {
          frameTree: {
            frame: { id: "root" },
            childFrames: [{ frame: { id: "other" } }, { frame: child }],
          },
        };
      case "Page.createIsolatedWorld":
        return { executionContextId: 17 };
      case "Runtime.evaluate":
        return { result: options.focused === false ? {} : { objectId: "active" } };
      case "DOM.describeNode":
        options.beforeDescribe?.();
        return { node: { backendNodeId: options.node ?? 42 } };
      default:
        return {};
    }
  });
  return { ...makeGuest(send), send };
}

it("fills the focused receiver in its own session and releases the remote object", async () => {
  const { driver, contents, emit, send } = focusedGuest();
  contents.debugger.emit("message", {}, "Page.frameNavigated", { frame: child }, "sub");
  expect(emit).toHaveBeenCalledWith("cdp_event", {
    method: "Page.frameNavigated",
    params: { frame: child },
    cdp_session_id: "sub",
  });
  await driver.call(fill);
  expect(send.mock.calls.map(([method]) => method)).toEqual([
    "Page.getFrameTree",
    "Page.createIsolatedWorld",
    "Runtime.evaluate",
    "DOM.describeNode",
    "Input.insertText",
    "Runtime.releaseObject",
  ]);
  expect(send).toHaveBeenCalledWith(
    "Page.createIsolatedWorld",
    { frameId: "child", worldName: "compozy-focus" },
    "sub"
  );
  expect(send).toHaveBeenCalledWith(
    "Runtime.evaluate",
    expect.objectContaining({ contextId: 17, silent: true }),
    "sub"
  );
  expect(send).toHaveBeenCalledWith("Input.insertText", fill.params, "sub");
  expect(send).toHaveBeenLastCalledWith("Runtime.releaseObject", { objectId: "active" }, "sub");
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", { request_id: "r", result: {} });
});

it.each([
  { ...binding, frame_id: "" },
  { ...binding, origin: "" },
  { ...binding, backend_node_id: 0 },
  { ...binding, frame_id: "missing" },
  { ...binding, origin: "https://different.invalid" },
  { ...binding, document_gen: 2 },
])("does not insert text into a stale or invalid receiver %j", async receiver => {
  const { driver, emit, send } = focusedGuest();
  await driver.call({ ...fill, binding: receiver });
  expect(send.mock.calls.map(([method]) => method)).not.toContain("Input.insertText");
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
    request_id: "r",
    error: "Browser command failed.",
  });
});

it("requires an active element and never treats a binding as permission for another method", async () => {
  const { driver, emit, send } = focusedGuest({ focused: false });
  await driver.call({ ...fill, method: "Page.navigate" });
  expect(send).not.toHaveBeenCalled();
  await driver.call(fill);
  expect(send.mock.calls.map(([method]) => method)).toEqual([
    "Page.getFrameTree",
    "Page.createIsolatedWorld",
    "Runtime.evaluate",
  ]);
  expect(emit).toHaveBeenCalledTimes(2);
});

it.each(["navigation", "refocus"])(
  "releases the object without typing after %s during resolution",
  async reason => {
    const { driver, contents, emit, send } = focusedGuest({
      node: reason === "refocus" ? 43 : 42,
      beforeDescribe: () => {
        if (reason === "navigation")
          contents.debugger.emit(
            "message",
            {},
            "Page.frameNavigated",
            { frame: { ...child, loaderId: "v2" } },
            "sub"
          );
      },
    });
    await driver.call(fill);
    expect(send.mock.calls.map(([method]) => method)).not.toContain("Input.insertText");
    expect(send).toHaveBeenLastCalledWith("Runtime.releaseObject", { objectId: "active" }, "sub");
    expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
      request_id: "r",
      error: "Browser command failed.",
    });
  }
);

it.each([
  "",
  "Browser.close",
  "Fetch.enable",
  "Target.attachToBrowserTarget",
  "DOM.focus",
  "DOM.setFileInputFiles",
  "Runtime.evaluate",
  "Page.navigate",
  "Input.insertText",
])("rejects restricted or unfenced method %s before dispatch", async method => {
  const send = vi.fn().mockResolvedValue({});
  const { driver, emit } = makeGuest(send);
  await driver.call({ ...command, method, expected_epoch: 0 });
  expect(send).not.toHaveBeenCalled();
  expect(emit).toHaveBeenCalledWith("cdp_reply", {
    request_id: "r",
    error: "Browser command failed.",
  });
});

it("lets the mouse of a command through while the operator's mouse is locked", async () => {
  const events = { mousePressed: "mouseDown", mouseReleased: "mouseUp", mouseMoved: "mouseMove" };
  type Step = ReturnType<typeof Promise.withResolvers<void>>;
  let target: Step | undefined;
  let answer: Step | undefined;
  let started = Promise.withResolvers<void>();
  const sent: string[] = [];
  const stopped: string[] = [];
  const mouse = (type: string, from: string, button = "left") =>
    contents.emit(
      "before-mouse-event",
      { preventDefault: () => stopped.push(from) },
      { type, button }
    );
  const { driver, contents, emit } = makeGuest(async (_method, params) => {
    const type = events[(params as { type: keyof typeof events }).type];
    sent.push(type);
    started.resolve();
    // Chromium asks the page for the target of a click in a cross-site frame.
    if (target) await target.promise;
    mouse(type, "command");
    if (answer) await answer.promise;
  });
  const act = (type: string) =>
    driver.call({
      ...command,
      method: "Input.dispatchMouseEvent",
      params: { type, button: "left", x: 1, y: 2 },
      expected_epoch: 2,
    });
  await driver.drain(2, { active: true });
  await act("mouseMoved");
  mouse("mouseMove", "operator");
  expect(stopped).toEqual(["operator"]);

  // The operator presses at the same position before Chromium answers the command.
  answer = Promise.withResolvers<void>();
  started = Promise.withResolvers<void>();
  const press = act("mousePressed");
  await started.promise;
  mouse("mouseDown", "operator");
  answer.resolve();
  await press;
  expect(stopped).toEqual(["operator", "operator"]);

  target = Promise.withResolvers<void>();
  started = Promise.withResolvers<void>();
  const release = act("mouseReleased");
  await started.promise;
  mouse("mouseDown", "operator");
  mouse("mouseUp", "operator", "right");
  target.resolve();
  await release;
  mouse("mouseUp", "operator");
  expect(stopped).toEqual(Array(5).fill("operator"));

  // The fence also ends the press of the agent with a command.
  target = undefined;
  await act("mousePressed");
  await driver.drain(3, { human: true });
  expect(sent).toEqual(["mouseMove", "mouseDown", "mouseUp", "mouseDown", "mouseUp"]);
  expect(stopped).toHaveLength(5);
  expect(emit).toHaveBeenLastCalledWith("fence_drained", { epoch: 3 });
  expect(emit).not.toHaveBeenCalledWith("human_input", expect.anything());
});

it("routes the first click through child frames before control changes again", async () => {
  const pending = Promise.withResolvers<void>();
  const send = vi.fn().mockReturnValueOnce(pending.promise).mockResolvedValue({});
  const { contents, driver, emit } = makeGuest(send, { modifiers: () => ["meta", "shift"] });
  contents.mainFrame.frames.push({});
  contents.getZoomFactor.mockReturnValue(1.5);
  const event = { preventDefault: vi.fn() };
  const point = { x: 60, y: 90, button: "left", clickCount: 1 };
  contents.emit("before-mouse-event", event, { ...point, type: "mouseDown" });
  contents.emit("before-mouse-event", event, { ...point, type: "mouseUp" });
  expect(send).not.toHaveBeenCalled();
  await driver.drain(2, { human: true });
  const click = { x: 40, y: 60, button: "left", clickCount: 1, modifiers: 12 };
  expect(send.mock.calls).toEqual([
    ["Input.dispatchMouseEvent", { ...click, type: "mousePressed", buttons: 1 }],
    ["Input.dispatchMouseEvent", { ...click, type: "mouseReleased", buttons: 0 }],
  ]);
  expect(contents.sendInputEvent).not.toHaveBeenCalled();
  const drain = driver.drain(3, { active: true });
  await new Promise<void>(resolve => setImmediate(resolve));
  expect(emit).not.toHaveBeenCalledWith("fence_drained", { epoch: 3 });
  pending.resolve();
  await drain;
  expect(emit).toHaveBeenCalledWith("fence_drained", { epoch: 3 });
});

it("delivers the first free press once after the daemon confirms a human writer", async () => {
  const send = vi.fn().mockResolvedValue(undefined);
  const { driver, contents, emit } = makeGuest(send);
  const event = { preventDefault: vi.fn() };
  contents.emit("before-input-event", event, { type: "keyUp" });
  contents.emit("before-mouse-event", event, { type: "mouseMove" });
  expect(event.preventDefault).not.toHaveBeenCalled();
  contents.emit("before-input-event", event, { type: "keyDown", key: "k" });
  contents.emit("before-input-event", event, { type: "keyUp", key: "k" });
  contents.emit("before-mouse-event", event, { type: "mouseDown" });
  contents.emit("before-mouse-event", event, { type: "mouseUp" });
  expect(event.preventDefault).toHaveBeenCalledTimes(4);
  expect(emit).toHaveBeenCalledExactlyOnceWith("human_input", { epoch: 2, desktop_input_seq: 1 });
  await driver.call(command);
  expect(send).not.toHaveBeenCalled();
  await driver.call({ ...command, method: "Page.getFrameTree", expected_epoch: 0 });
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", { request_id: "r", result: {} });
  await driver.drain(1, { human: true });
  expect(contents.sendInputEvent).not.toHaveBeenCalled();
  await driver.drain(2, { human: true });
  expect(contents.sendInputEvent.mock.calls).toEqual([
    [{ type: "keyDown", keyCode: "k", modifiers: [] }],
    [{ type: "char", keyCode: "k", modifiers: [] }],
    [{ type: "keyUp", keyCode: "k", modifiers: [] }],
    [{ type: "mouseDown", modifiers: [] }],
    [{ type: "mouseUp", modifiers: [] }],
  ]);
  event.preventDefault.mockClear();
  contents.emit("before-input-event", event, { type: "keyDown", key: "k" });
  expect(event.preventDefault).not.toHaveBeenCalled();
});

it.each([
  { platform: "linux", character: true },
  { platform: "win32", character: true },
  { platform: "darwin", character: false },
])(
  "replays a first Control and Alt key as a character on $platform: $character",
  async ({ platform, character }) => {
    const original = Object.getOwnPropertyDescriptor(process, "platform")!;
    Object.defineProperty(process, "platform", { ...original, value: platform });
    onTestFinished(() => {
      Object.defineProperty(process, "platform", original);
    });
    const { driver, contents } = makeGuest(vi.fn());
    const event = { preventDefault: vi.fn() };
    const press = (key: string, held: object) =>
      contents.emit("before-input-event", event, { type: "keyDown", key, ...held });
    press("@", { control: true, alt: true });
    press("b", { control: true });
    press("b", { meta: true });
    await driver.drain(2, { human: true });
    const modifiers = ["control", "alt"];
    expect(contents.sendInputEvent.mock.calls.flat()).toEqual([
      { type: "keyDown", keyCode: "@", modifiers },
      ...(character ? [{ type: "char", keyCode: "@", modifiers }] : []),
      { type: "keyDown", keyCode: "b", modifiers: ["control"] },
      { type: "keyDown", keyCode: "b", modifiers: ["meta"] },
    ]);
  }
);

it("blocks input after the agent fence acknowledgement without waiting for a turn message", async () => {
  const { driver, contents, emit } = makeGuest(vi.fn());
  const event = { preventDefault: vi.fn() };
  contents.emit("before-mouse-event", event, { type: "mouseDown" });
  expect(event.preventDefault).toHaveBeenCalledOnce();
  await driver.drain(2, { active: true });
  expect(emit).toHaveBeenLastCalledWith("fence_drained", { epoch: 2 });
  event.preventDefault.mockClear();
  emit.mockClear();
  await driver.drain(2, { human: true });
  contents.emit("before-mouse-event", event, { type: "mouseMove" });
  contents.emit("before-mouse-event", event, { type: "mouseDown" });
  contents.emit("before-mouse-event", event, { type: "mouseUp" });
  contents.emit("before-input-event", event, { type: "keyDown", key: "k" });
  contents.emit("before-input-event", event, { type: "keyUp", key: "k" });
  expect(event.preventDefault).toHaveBeenCalledTimes(5);
  expect(emit).not.toHaveBeenCalled();
  await driver.drain(3, { human: true });
  expect(contents.sendInputEvent).not.toHaveBeenCalled();
  contents.emit("before-mouse-event", event, { type: "mouseDown" });
  expect(event.preventDefault).toHaveBeenCalledTimes(5);
  expect(emit).toHaveBeenCalledExactlyOnceWith("fence_drained", { epoch: 3 });
  expect(contents.close).not.toHaveBeenCalled();
});

it.each([false, true])(
  "discards a press when the agent wins without a new epoch (held key: %s)",
  async held => {
    const send = vi.fn().mockResolvedValue({});
    const { driver, contents, emit } = makeGuest(send);
    if (held) {
      await driver.call(command);
      emit.mockClear();
    }
    const event = { preventDefault: vi.fn() };
    contents.emit("before-mouse-event", event, { type: "mouseDown" });
    expect(event.preventDefault).toHaveBeenCalledOnce();
    expect(emit).toHaveBeenCalledExactlyOnceWith("human_input", { epoch: 2, desktop_input_seq: 1 });
    driver.setAgentActive(true);
    await driver.call({
      ...command,
      params: { type: held ? "keyUp" : "keyDown", code: "ShiftLeft" },
    });
    expect(emit).toHaveBeenLastCalledWith("cdp_reply", { request_id: "r", result: {} });
    await driver.drain(2, { human: true });
    expect(contents.sendInputEvent).not.toHaveBeenCalled();
  }
);

it("releases only held buttons and keys and clears the input state after a fence", async () => {
  const send = vi.fn().mockResolvedValue({});
  const { driver } = makeGuest(send);
  const mouse = { ...command, method: "Input.dispatchMouseEvent" };
  await driver.call(command);
  await driver.call({ ...command, params: { type: "keyUp", code: "ShiftLeft" } });
  await driver.call({ ...command, params: { type: "rawKeyDown", key: "A", modifiers: 1 } });
  await driver.call({ ...mouse, params: { type: "mousePressed", button: "right" } });
  await driver.call({ ...mouse, params: { type: "mouseReleased", button: "right" } });
  await driver.call({
    ...mouse,
    params: { type: "mousePressed", button: "left", x: 1, y: 2, buttons: 1 },
  });
  send.mockClear();
  await driver.drain(2);
  await driver.drain(3);
  expect(send.mock.calls).toEqual([
    [command.method, { type: "keyUp", key: "A", modifiers: 0 }],
    [mouse.method, { type: "mouseReleased", button: "left", x: 1, y: 2, buttons: 0 }],
  ]);
});

// Chromium answers a command that opened a page dialog only after the dialog closes.
describe("a takeover while a page dialog is open", () => {
  const opened = "Page.javascriptDialogOpening";
  const closed = "Page.javascriptDialogClosed";
  const press = { type: "mousePressed", button: "left", x: 1, y: 2, buttons: 1 };
  const release = { type: "mouseReleased", button: "left", x: 1, y: 2, buttons: 0 };
  const mouse = { ...command, method: "Input.dispatchMouseEvent" };
  const script = { ...command, method: "Runtime.evaluate", params: { expression: "alert()" } };

  function dialogGuest() {
    const replies: { resolve: (value: unknown) => void }[] = [];
    const send = vi.fn((_method: string, _params: unknown, _session?: string) => {
      const reply = Promise.withResolvers<unknown>();
      replies.push(reply);
      return reply.promise;
    });
    const guest = makeGuest(send);
    const dialog = (method: string) =>
      guest.contents.debugger.emit("message", {}, method, { type: "alert" });
    return { ...guest, send, replies, dialog };
  }

  it.each([
    { name: "a press", input: { ...mouse, params: press }, late: [[mouse.method, release]] },
    { name: "a release", earlier: press, input: { ...mouse, params: release }, late: [] },
    { name: "a script", input: script, late: [] },
  ])("does not wait for $name that opened the dialog", async ({ earlier, input, late }) => {
    const { driver, emit, send, replies, dialog } = dialogGuest();
    if (earlier) {
      const done = driver.call({ ...mouse, params: earlier });
      replies[0]!.resolve({});
      await done;
      emit.mockClear();
      send.mockClear();
    }
    const call = driver.call(input);
    const drain = driver.drain(2, { human: true });
    dialog(opened);
    await drain;
    expect(emit).toHaveBeenLastCalledWith("fence_drained", { epoch: 2 });
    expect(send).toHaveBeenCalledOnce();

    send.mockClear();
    dialog(closed);
    expect(send.mock.calls).toEqual(late);
    for (const reply of replies) reply.resolve({});
    await call;
    expect(emit).not.toHaveBeenCalledWith(
      "cdp_reply",
      expect.objectContaining({ result: expect.anything() })
    );
    await driver.drain(3);
    expect(emit).toHaveBeenLastCalledWith("fence_drained", { epoch: 3 });
    expect(send.mock.calls).toEqual(late);
  });

  it("refuses a command that starts during the dialog", async () => {
    const { driver, emit, send, replies, dialog } = dialogGuest();
    dialog(opened);
    await driver.call(script);
    await driver.drain(2);
    expect(send).not.toHaveBeenCalled();
    expect(emit.mock.calls.slice(-2)).toEqual([
      ["cdp_reply", { request_id: script.request_id, error: "Browser command failed." }],
      ["fence_drained", { epoch: 2 }],
    ]);

    dialog(closed);
    const call = driver.call({ ...script, expected_epoch: 2 });
    replies[0]!.resolve({});
    await call;
    expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
      request_id: script.request_id,
      result: {},
    });
  });

  it.each([
    { method: "Page.handleJavaScriptDialog", params: { accept: true } },
    { method: "Page.stopLoading", params: {} },
    { method: "Emulation.setTouchEmulationEnabled", params: { enabled: false } },
    { method: mouse.method, params: release },
    { method: "Page.captureScreenshot", params: {}, expected_epoch: 0 },
  ])("sends $method during the dialog", async input => {
    const { driver, send, replies, dialog } = dialogGuest();
    dialog(opened);
    const call = driver.call({ ...command, ...input });
    expect(send).toHaveBeenCalledOnce();
    replies[0]!.resolve({});
    await call;
  });

  it("sends a release that opens the dialog one time", async () => {
    const { driver, emit, send, replies, dialog } = dialogGuest();
    const call = driver.call({ ...mouse, params: press });
    replies[0]!.resolve({});
    await call;
    send.mockImplementationOnce(() => {
      dialog(opened);
      return new Promise(() => {});
    });
    await driver.drain(2);
    expect(emit).toHaveBeenLastCalledWith("fence_drained", { epoch: 2 });
    dialog(closed);
    expect(send.mock.calls.slice(1)).toEqual([[mouse.method, release]]);
  });
});

it("closes once when a held key cannot be released and suppresses later events", async () => {
  const send = vi.fn().mockResolvedValue({});
  const { driver, contents, emit } = makeGuest(send);
  await driver.call(command);
  send.mockRejectedValueOnce(new Error("target closed"));
  emit.mockClear();
  await driver.drain(2);
  driver.close();
  contents.emit("devtools-opened");
  contents.emit("devtools-closed");
  contents.emit("did-fail-load", {}, -1, "failed", "https://a.invalid", true);
  contents.debugger.emit("message", {}, "Page.loadEventFired", {});
  await driver.call(command);
  expect(emit).toHaveBeenCalledExactlyOnceWith("detached", { reason: "closed" });
  expect(contents.close).toHaveBeenCalledOnce();
});

it("reports only main-frame failures and keeps automation paused if DevTools cannot return the debugger", () => {
  const { contents, emit } = makeGuest(vi.fn());
  contents.emit("did-start-navigation", {
    isMainFrame: true,
    isSameDocument: false,
    url: "https://main.invalid",
  });
  contents.emit("did-fail-load", {}, -2, "stale", "https://previous.invalid", true);
  contents.emit("did-fail-load", {}, -3, "cancelled", "https://main.invalid", true);
  contents.emit("did-fail-load", {}, -1, "failed", "https://child.invalid", false);
  contents.emit("did-fail-load", {}, -1, "failed", "https://main.invalid", true);
  contents.emit("did-start-navigation", { isMainFrame: true, url: "https://success.invalid" });
  contents.emit("did-finish-load");
  contents.emit("did-fail-load", {}, -1, "stale", "https://success.invalid", true);
  expect(emit).toHaveBeenCalledExactlyOnceWith("load_failed", {
    url: "https://main.invalid",
    code: -1,
  });
  contents.emit("devtools-opened");
  contents.emit("devtools-opened");
  expect(contents.debugger.detach).toHaveBeenCalledOnce();
  contents.debugger.isAttached.mockReturnValue(false);
  contents.debugger.attach.mockImplementationOnce(() => {
    throw new Error("target closed");
  });
  contents.emit("devtools-closed");
  expect(emit).toHaveBeenLastCalledWith("devtools", { open: true });
  expect(contents.close).not.toHaveBeenCalled();
});

it("blocks text insertion when a human takes control during focus verification", async () => {
  const event = { preventDefault: vi.fn() };
  const { driver, contents, send, emit } = focusedGuest({
    beforeDescribe: () => {
      contents.emit("before-mouse-event", event, { type: "mouseDown" });
      contents.emit("before-input-event", event, { type: "keyDown", key: "k" });
    },
  });
  await driver.call(fill);
  await driver.drain(2, { human: true });
  expect(event.preventDefault).toHaveBeenCalledTimes(2);
  expect(send.mock.calls.map(([method]) => method)).not.toContain("Input.insertText");
  expect(send).toHaveBeenLastCalledWith("Runtime.releaseObject", { objectId: "active" }, "sub");
  expect(emit.mock.calls).toEqual([
    ["human_input", { epoch: 2, desktop_input_seq: 1 }],
    ["cdp_reply", { request_id: fill.request_id, error: "Browser command failed." }],
    ["fence_drained", { epoch: 2 }],
  ]);
});

it("rejects invalid epochs and commands while native DevTools is already open", async () => {
  const send = vi.fn().mockResolvedValue({});
  const { driver, contents, emit } = makeGuest(send);
  await driver.drain(Number.NaN);
  await driver.call({ ...command, expected_epoch: 1.25 });
  await driver.call({ type: "cdp_call", tab_id: "tab", driver_gen: 1 });
  contents.isDevToolsOpened.mockReturnValue(true);
  await driver.call(command);
  expect(send).not.toHaveBeenCalled();
  expect(emit).toHaveBeenCalledTimes(3);
  expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
    request_id: "r",
    error: "Browser command failed.",
  });
});

it.each([1, 2])("keeps the guest at native DPR %i and reports layout pixels", async dpr => {
  const send = vi.fn(async (method: string) =>
    method === "Page.getLayoutMetrics"
      ? {
          cssLayoutViewport: { clientWidth: 960, clientHeight: 640 },
          layoutViewport: { clientWidth: 960 * dpr },
        }
      : {}
  );
  const { driver, emit } = makeGuest(send);
  await driver.call({
    ...command,
    method: "Emulation.setDeviceMetricsOverride",
    params: { width: 1280, height: 800, deviceScaleFactor: 1, mobile: false },
  });
  expect(send.mock.calls.map(([method]) => method)).toEqual([
    "Emulation.clearDeviceMetricsOverride",
    "Page.getLayoutMetrics",
  ]);
  expect(emit).toHaveBeenCalledWith("viewer_size", { width: 960, height: 640 });
  await driver.setDisplay(true, 1);
  expect(emit.mock.calls.filter(([event]) => event === "viewer_size")).toHaveLength(2);
  await driver.setDisplay(false, 1);
  expect(send).toHaveBeenLastCalledWith(
    "Emulation.setDeviceMetricsOverride",
    expect.objectContaining({ deviceScaleFactor: 0, width: 1280 })
  );
  await driver.call({
    ...command,
    method: "Emulation.setDeviceMetricsOverride",
    params: { width: 390, height: 844, mobile: true },
  });
  expect(send).toHaveBeenLastCalledWith(
    "Emulation.setDeviceMetricsOverride",
    expect.objectContaining({ mobile: true, width: 390 })
  );
  send.mockClear();
  await driver.call({ ...command, method: "Emulation.clearDeviceMetricsOverride", params: {} });
  await driver.setDisplay(true, 1);
  expect(send.mock.calls.map(([method]) => method)).toEqual([
    "Emulation.clearDeviceMetricsOverride",
    "Page.getLayoutMetrics",
  ]);
  expect(emit).toHaveBeenLastCalledWith("viewer_size", { width: 960, height: 640 });

  // A web client that shows the same page gives its own size to the daemon.
  const reported = Promise.withResolvers<unknown>();
  emit.mockImplementation((event: string, size: unknown) => {
    if (event === "viewer_size") reported.resolve(size);
  });
  await driver.call({ ...command, method: "Emulation.clearDeviceMetricsOverride", params: {} });
  expect(await reported.promise).toEqual({ width: 960, height: 640 });
});

it("holds the size of a page only in Fill, also when the daemon sets its size", async () => {
  const send = vi.fn().mockResolvedValue({});
  const { driver } = makeGuest(send);
  const setSize = (params: object) =>
    driver.call({
      ...command,
      method: "Emulation.setDeviceMetricsOverride",
      params: { ...params },
    });
  const sizes = () => {
    const calls = send.mock.calls.filter(([method]) => method.includes("DeviceMetricsOverride"));
    send.mockClear();
    return calls.map(([, params]) => params?.width);
  };
  driver.holdSize({ width: 590, height: 555 });
  await setSize({ width: 1280, height: 800, mobile: false });
  expect(sizes()).toEqual([590, 590]);
  await driver.call({ ...command, method: "Emulation.clearDeviceMetricsOverride", params: {} });
  expect(sizes()).toEqual([590]);
  driver.freeSize();
  driver.freeSize();
  expect(sizes()).toEqual([undefined]);

  // A device of the toolbar has its own size, which a move must not remove.
  driver.holdSize({ width: 590, height: 555 });
  await setSize({ width: 390, height: 844, mobile: true });
  driver.freeSize();
  driver.holdSize({ width: 590, height: 555 });
  driver.freeSize();
  expect(sizes()).toEqual([590, 390]);
});

it("holds no size after DevTools closes, also when the move ends during the recovery", async () => {
  const send = vi.fn().mockResolvedValue({});
  const { contents, driver, emit } = makeGuest(send);
  await driver.call({
    ...command,
    method: "Emulation.setDeviceMetricsOverride",
    params: { width: 1280, height: 800, mobile: false },
  });
  driver.holdSize({ width: 590, height: 555 });
  contents.emit("devtools-opened");
  const sizes: unknown[] = [];
  send.mockImplementation(async (method: string, params?: { width?: number }) => {
    if (method.includes("DeviceMetricsOverride")) {
      sizes.push(params?.width);
      driver.freeSize();
    }
    return {};
  });
  const resumed = Promise.withResolvers<void>();
  emit.mockImplementation((type, data) => {
    if (type === "devtools" && !data.open) resumed.resolve();
  });
  contents.emit("devtools-closed");
  await resumed.promise;
  expect(sizes).toEqual([undefined]);
});

it("reports the first input and the first text of a document at once, then once per second", async () => {
  vi.useFakeTimers();
  onTestFinished(() => {
    vi.useRealTimers();
  });
  const { driver, contents, emit } = makeGuest(vi.fn().mockResolvedValue({}), {
    reportsInput: true,
  });
  const event = { preventDefault: vi.fn() };
  const key = (name: string) =>
    contents.emit("before-input-event", event, { type: "keyDown", key: name });
  const navigate = (loaderId: string, parentId?: string) => {
    const frame = { id: parentId ? "child" : "main", loaderId, parentId };
    contents.debugger.emit("message", {}, "Page.frameNavigated", { frame });
  };
  const reports = () => {
    const sent = emit.mock.calls.filter(([type]) => type === "input_activity");
    emit.mockClear();
    return sent.map(([, data]) => data);
  };
  navigate("first");

  // The press that takes control belongs to the epoch that the daemon confirms.
  key("a");
  expect(reports()).toEqual([]);
  await driver.drain(2, { human: true });
  const typed = { epoch: 2, document: "first", typed: true };
  expect(reports()).toEqual([typed]);

  key("b");
  contents.emit("before-mouse-event", event, { type: "mouseMove" });
  contents.emit("before-mouse-event", event, { type: "mouseDown" });
  expect(reports()).toEqual([]);
  vi.advanceTimersByTime(1000);
  expect(reports()).toEqual([typed]);
  vi.advanceTimersByTime(5000);
  expect(reports()).toEqual([]);

  // A frame keeps the document. A new document starts without text and reports at once.
  navigate("frame", "main");
  key("c");
  expect(reports()).toEqual([typed]);
  key("d");
  navigate("second");
  key("Tab");
  key("e");
  expect(reports()).toEqual([
    typed,
    { epoch: 2, document: "second", typed: false },
    { epoch: 2, document: "second", typed: true },
  ]);

  // Scroll alone is no use of the page, as in a streamed page.
  navigate("third");
  contents.emit("before-mouse-event", event, { type: "mouseWheel" });
  vi.advanceTimersByTime(1000);
  expect(reports()).toEqual([]);

  // A move is a use of the page only while a button is down.
  navigate("drag");
  const move = (button: string) =>
    contents.emit("before-mouse-event", event, { type: "mouseMove", button });
  move("none");
  vi.advanceTimersByTime(1000);
  expect(reports()).toEqual([]);
  contents.emit("before-mouse-event", event, { type: "mouseDown", button: "left" });
  expect(reports()).toHaveLength(1);
  vi.advanceTimersByTime(1000);
  move("left");
  expect(reports()).toEqual([{ epoch: 2, document: "drag", typed: false }]);
  // The page gets no release when the system drags its link.
  vi.advanceTimersByTime(1000);
  move("none");
  vi.advanceTimersByTime(1000);
  expect(reports()).toEqual([]);
  navigate("third");

  // A shortcut is not text. An AltGr character is.
  contents.emit("before-input-event", event, { type: "keyDown", key: "b", control: true });
  contents.emit("before-input-event", event, {
    type: "keyDown",
    key: "@",
    control: true,
    alt: true,
  });
  expect(reports()).toEqual([
    { epoch: 2, document: "third", typed: false },
    { epoch: 2, document: "third", typed: true },
  ]);

  // A menu pastes without a key.
  navigate("fourth");
  contents.ipc.emit("browser:paste");
  expect(reports()).toEqual([{ epoch: 2, document: "fourth", typed: true }]);

  // The last input goes before the page detaches.
  key("f");
  driver.close();
  expect(emit.mock.calls.map(([type]) => type)).toEqual(["input_activity", "detached"]);
});

describe("keys of the web shell (UT-023)", () => {
  const none = { alt: false, control: false, meta: false, shift: false };
  const primary = { ...none, meta: true };
  const press = (code: string, modifiers = primary) => ({
    ...modifiers,
    code,
    key: code.slice(-1).toLowerCase(),
  });
  const palette: BrowserChord = { ...primary, code: "KeyK", page: true };

  async function shellGuest() {
    let keymap: BrowserChord[] = [
      { ...primary, code: "KeyT", page: false },
      palette,
      { ...primary, key: "l", page: false },
    ];
    const guest = makeGuest(vi.fn().mockResolvedValue({}), { keymap: () => keymap });
    await guest.driver.drain(2, { human: true });
    guest.emit.mockClear();
    /** Answers whether the page got the key. */
    const type = (input: ReturnType<typeof press>, rest: object = {}) => {
      const event = { preventDefault: vi.fn() };
      guest.contents.emit("before-input-event", event, { type: "keyDown", ...input, ...rest });
      return event.preventDefault.mock.calls.length === 0;
    };
    const report = (used: boolean, { code, alt, control, meta, shift } = press("KeyK")) =>
      guest.contents.ipc.emit(
        "browser:key-report",
        { senderFrame: {} },
        { code, alt, control, meta, shift, used }
      );
    const shortcuts = () => {
      const sent = guest.emit.mock.calls.filter(([name]) => name === "shortcut");
      guest.emit.mockClear();
      return sent.map(([, data]) => data);
    };
    return { ...guest, type, report, shortcuts, rebind: (next: BrowserChord[]) => (keymap = next) };
  }

  it("takes a reserved key before the page and leaves editing keys to the page", async () => {
    const guest = await shellGuest();
    expect(guest.type(press("KeyT"))).toBe(false);
    expect(guest.type(press("KeyT"), { isAutoRepeat: true })).toBe(false);
    expect(guest.type(press("KeyT"), { type: "keyUp" })).toBe(false);
    expect(guest.shortcuts()).toEqual([press("KeyT")]);
    // The address key is a character, so another layout can have it on another physical key.
    expect(guest.type({ ...press("KeyP"), key: "L" })).toBe(false);
    expect(guest.shortcuts()).toEqual([{ ...press("KeyP"), key: "L" }]);

    for (const code of ["KeyA", "KeyC", "KeyV", "KeyX", "KeyZ"])
      expect(guest.type(press(code))).toBe(true);
    expect(guest.type(press("KeyT"), { isComposing: true })).toBe(true);
    expect(guest.shortcuts()).toEqual([]);
  });

  it("leaves AZERTY undo to the page and routes the actual close and bracket characters", async () => {
    const guest = await shellGuest();
    guest.rebind([
      { ...primary, code: "KeyW", page: false },
      { ...primary, code: "BracketLeft", page: false },
    ]);
    expect(guest.type({ ...press("KeyW"), key: "z" })).toBe(true);
    expect(guest.type({ ...press("BracketLeft"), key: "@" })).toBe(true);
    const close = { ...press("KeyZ"), key: "w" };
    const back = { ...press("BracketRight"), key: "[" };
    expect(guest.type(close)).toBe(false);
    expect(guest.type(back)).toBe(false);
    expect(guest.shortcuts()).toEqual([close, back]);
  });

  it("routes both physical bracket keys when the Russian layout prints letters", async () => {
    const guest = await shellGuest();
    guest.rebind([
      { ...primary, code: "BracketLeft", page: false },
      { ...primary, code: "BracketRight", page: false },
    ]);
    const back = { ...press("BracketLeft"), key: "х" };
    const forward = { ...press("BracketRight"), key: "ъ" };
    expect(guest.type(back)).toBe(false);
    expect(guest.type(forward)).toBe(false);
    expect(guest.shortcuts()).toEqual([back, forward]);
  });

  it("runs a page-first key only when the page did not use it", async () => {
    const guest = await shellGuest();
    expect(guest.type(press("KeyK"))).toBe(true);
    expect(guest.shortcuts()).toEqual([]);
    guest.report(false);
    guest.report(false);
    expect(guest.shortcuts()).toEqual([press("KeyK")]);

    guest.type(press("KeyK"));
    guest.report(true);
    guest.report(false);
    expect(guest.shortcuts()).toEqual([]);
  });

  it("drops an answer that has no press, or that belongs to an earlier press", async () => {
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const guest = await shellGuest();
    guest.report(false);
    guest.type(press("KeyK"));
    guest.report(false, press("KeyJ"));
    guest.type(press("KeyA", none));
    guest.report(false);
    guest.type(press("KeyK"));
    guest.contents.emit("did-start-navigation", { isMainFrame: true, isSameDocument: false });
    guest.report(false);
    guest.type(press("KeyK"));
    vi.advanceTimersByTime(2000);
    guest.report(false);
    guest.type(press("KeyK"));
    guest.driver.setAgentActive(true);
    guest.report(false);
    expect(guest.shortcuts()).toEqual([]);
  });

  it("keeps custom chords on their saved physical key and leaves native Undo on the page", async () => {
    const guest = await shellGuest();
    const native = process.platform === "darwin" ? primary : { ...none, control: true };
    guest.rebind([
      palette,
      { ...primary, code: "KeyJ", physical: true, page: false },
      { ...native, code: "KeyW", physical: true, page: false },
    ]);
    const recorded = { ...press("KeyJ"), key: "k" };
    expect(guest.type(recorded)).toBe(false);
    expect(guest.type({ ...press("KeyK"), key: "j" })).toBe(true);
    expect(guest.type({ ...press("KeyW", native), key: "z" })).toBe(true);
    expect(guest.shortcuts()).toEqual([recorded]);
  });

  it("uses a changed keymap for the next key", async () => {
    const guest = await shellGuest();
    guest.rebind([{ ...palette, page: false }]);
    expect(guest.type(press("KeyT"))).toBe(true);
    expect(guest.type(press("KeyK"))).toBe(false);
    expect(guest.shortcuts()).toEqual([press("KeyK")]);
  });

  it("offers a held key to the page after the takeover", async () => {
    const guest = await shellGuest();
    guest.driver.setAgentActive(false);
    expect(guest.type(press("KeyK"))).toBe(false);
    guest.report(false);
    expect(guest.shortcuts()).toEqual([]);
    await guest.driver.drain(3, { human: true });
    expect(guest.contents.sendInputEvent).toHaveBeenCalledExactlyOnceWith({
      type: "keyDown",
      keyCode: "k",
      modifiers: ["meta"],
    });
    guest.report(false);
    expect(guest.shortcuts()).toEqual([press("KeyK")]);
  });

  it.each([
    { platform: "darwin", modifiers: { ...none, alt: true }, typed: "@", command: "\u00ac" },
    {
      platform: "linux",
      modifiers: { ...none, alt: true, control: true },
      typed: "@",
      command: "l",
    },
  ] as const)("keeps a character typed with a modifier in the page on $platform", async row => {
    const { platform } = process;
    Object.defineProperty(process, "platform", { value: row.platform });
    onTestFinished(() => {
      Object.defineProperty(process, "platform", { value: platform });
    });
    const guest = await shellGuest();
    guest.rebind([{ ...row.modifiers, code: "KeyL", page: false }]);
    expect(guest.type({ ...press("KeyL", row.modifiers), key: row.typed })).toBe(true);
    expect(guest.type({ ...press("KeyL", row.modifiers), key: row.command })).toBe(false);
    expect(guest.shortcuts()).toHaveLength(1);
  });
});

// UT-034, UT-035, UT-036 and UT-061, the desktop part.
describe("the keyboard during an agent action", () => {
  const key = { ...command, method: "Input.dispatchKeyEvent" };
  const text = { ...command, method: "Input.insertText", params: { text: "agent" } };
  const mouse = { ...command, method: "Input.dispatchMouseEvent" };

  function typingApp() {
    vi.useFakeTimers();
    onTestFinished(() => void vi.useRealTimers());
    const shellId = 1;
    let keyboard = shellId;
    const product = Object.assign(new EventEmitter(), {
      id: shellId,
      isDestroyed: () => false,
      sendInputEvent: vi.fn(),
      focusedFrame: null,
    });
    const leases = new InputLeases(product as unknown as WebContents);
    onTestFinished(() => leases.close());

    function openPage(id: number) {
      const send = vi.fn(async (_method: string, _params: unknown) => ({}));
      let lease: PageLease | undefined;
      const { contents, driver, emit } = makeGuest(send, { lease: () => lease?.lease });
      Object.defineProperties(contents, {
        id: { value: id },
        focusedFrame: { get: () => (keyboard === id ? {} : null) },
      });
      leases.add({
        contents: contents as unknown as WebContents,
        releaseInput: () => driver.interruptInput(),
        moveKeyboard: toPage => {
          keyboard = toPage ? id : shellId;
        },
      });
      const page = new PageLease(leases, id, emit);
      lease = page;
      driver.setAgentActive(true);
      return { contents, driver, emit, page, send };
    }

    /** The operator presses a key. It tells if the app stopped the key there. */
    function press(contents: EventEmitter, name: string): boolean {
      const event = { preventDefault: vi.fn() };
      const none = { alt: false, control: false, meta: false, shift: false };
      contents.emit("before-input-event", event, { type: "keyDown", key: name, ...none });
      return event.preventDefault.mock.calls.length > 0;
    }

    return {
      leases,
      openPage,
      press,
      product,
      keyboard: () => keyboard,
      useShell: () => {
        keyboard = shellId;
      },
    };
  }

  const granted = (request_id: string) => ["input_lease_res", { request_id, ok: true }];
  const refused = (request_id: string, reason: string) => [
    "input_lease_res",
    { request_id, ok: false, reason },
  ];

  async function openedPage() {
    const app = typingApp();
    const opened = app.openPage(2);
    void opened.page.request("action", 10_000);
    await vi.advanceTimersByTimeAsync(10);
    expect(opened.emit).toHaveBeenCalledExactlyOnceWith(...granted("action"));
    expect(app.keyboard()).toBe(2);
    opened.emit.mockClear();
    return { ...app, ...opened };
  }

  it("waits for two seconds without a key of the operator outside the page", async () => {
    const { keyboard, openPage, press, product } = typingApp();
    const { contents, emit, page } = openPage(2);
    press(product, "a");
    void page.request("first", 10_000);
    await vi.advanceTimersByTimeAsync(1_990);
    expect(emit).not.toHaveBeenCalled();
    expect(keyboard()).toBe(product.id);
    await vi.advanceTimersByTimeAsync(20);
    expect(emit).toHaveBeenLastCalledWith(...granted("first"));
    page.end("first");
    await vi.advanceTimersByTimeAsync(10);
    expect(keyboard()).toBe(product.id);

    press(contents, "a");
    void page.request("second", 10_000);
    await vi.advanceTimersByTimeAsync(10);
    expect(emit).toHaveBeenLastCalledWith(...granted("second"));
  });

  it("keeps nothing of a closed page or pop-up, and leaves the shell when the relay ends", () => {
    const { leases, openPage, product } = typingApp();
    const { contents } = openPage(2);
    const popup = Object.assign(new EventEmitter(), { id: 3, isDestroyed: () => false });
    contents.emit("did-create-window", { webContents: popup });
    const closed: EventEmitter[] = [popup, contents];
    const removals = closed.map(page => {
      page.emit("destroyed");
      return vi.spyOn(page, "removeListener");
    });
    leases.close();
    for (const removal of removals) expect(removal).not.toHaveBeenCalled();
    expect(product.eventNames()).toEqual([]);
  });

  it("refuses the lease when the operator types until the deadline", async () => {
    const { keyboard, openPage, press, product } = typingApp();
    const { emit, page, send } = openPage(2);
    press(product, "a");
    void page.request("action", 3_000);
    for (let second = 0; second < 3; second++) {
      await vi.advanceTimersByTimeAsync(1_000);
      press(product, "a");
    }
    // The refusal is a new timer at the deadline.
    await vi.advanceTimersByTimeAsync(10);
    expect(emit).toHaveBeenCalledExactlyOnceWith(...refused("action", "operator_typing"));
    expect(send).not.toHaveBeenCalled();
    expect(keyboard()).toBe(product.id);
  });

  it("serves one page at a time, after the keyboard is back", async () => {
    const { keyboard, openPage } = typingApp();
    const first = openPage(2);
    const second = openPage(3);
    void first.page.request("first", 10_000);
    void second.page.request("second", 10_000);
    await vi.advanceTimersByTimeAsync(1_000);
    expect(first.emit).toHaveBeenLastCalledWith(...granted("first"));
    expect(second.emit).not.toHaveBeenCalled();
    expect(keyboard()).toBe(2);
    first.page.end("first");
    expect(keyboard()).toBe(1);
    await vi.advanceTimersByTimeAsync(10);
    expect(second.emit).toHaveBeenLastCalledWith(...granted("second"));
    expect(keyboard()).toBe(3);
  });

  it.each([
    {
      action: "fill",
      before: { ...key, params: { type: "rawKeyDown", key: "a", commands: ["selectAll"] } },
      release: { type: "keyUp", key: "a", modifiers: 0 },
      after: text,
    },
    {
      action: "press",
      before: { ...key, params: { type: "keyDown", key: "Enter" } },
      release: { type: "keyUp", key: "Enter", modifiers: 0 },
      after: { ...key, params: { type: "keyDown", key: "b" } },
    },
  ])("gives the first key of the operator to the shell during a $action", async step => {
    const { contents, driver, emit, keyboard, press, product, send } = await openedPage();
    await driver.call(step.before);
    send.mockClear();
    emit.mockClear();

    expect(press(contents, "x")).toBe(true);
    // The page gets the release while it still has the keyboard.
    expect(send).toHaveBeenCalledExactlyOnceWith(key.method, step.release);
    expect(emit).toHaveBeenCalledExactlyOnceWith("input_lease_lost", {
      request_id: "action",
      reason: "operator_typing",
    });
    await driver.call(step.after);
    expect(emit).toHaveBeenLastCalledWith("cdp_reply", {
      request_id: "r",
      error: "Browser command failed.",
    });
    await driver.call({ ...key, params: { type: "keyUp", key: "a" } });
    expect(emit).toHaveBeenLastCalledWith("cdp_reply", { request_id: "r", result: {} });
    expect(send).toHaveBeenCalledOnce();

    await vi.advanceTimersByTimeAsync(10);
    expect(keyboard()).toBe(product.id);
    const event = { keyCode: "x", modifiers: [] };
    expect(product.sendInputEvent.mock.calls).toEqual([
      [{ ...event, type: "keyDown" }],
      [{ ...event, type: "char" }],
      [{ ...event, type: "keyUp" }],
    ]);
  });

  it("keeps the order of the keys that arrive during the return", async () => {
    const { contents, press, product } = await openedPage();
    expect(press(contents, "a")).toBe(true);
    expect(press(product, "b")).toBe(true);
    await vi.advanceTimersByTimeAsync(10);
    expect(press(product, "c")).toBe(false);
    const typed = product.sendInputEvent.mock.calls.filter(([event]) => event.type === "char");
    expect(typed.map(([event]) => event.keyCode)).toEqual(["a", "b"]);
  });

  it("sends no text after a click of the operator moved the keyboard", async () => {
    const { driver, emit, send, useShell } = await openedPage();
    useShell();
    await driver.call(text);
    expect(send).not.toHaveBeenCalled();
    expect(emit).toHaveBeenCalledWith("input_lease_lost", {
      request_id: "action",
      reason: "operator_typing",
    });
  });

  it("sends no key or text of an agent without a lease", async () => {
    const { openPage } = typingApp();
    const { driver, send } = openPage(2);
    await driver.call(text);
    await driver.call({ ...key, params: { type: "keyDown", key: "a" } });
    expect(send).not.toHaveBeenCalled();
  });

  it("ends a lease after five seconds and gives the keyboard back", async () => {
    const { driver, emit, keyboard, product, send } = await openedPage();
    await vi.advanceTimersByTimeAsync(5_000);
    expect(emit).toHaveBeenCalledExactlyOnceWith("input_lease_lost", {
      request_id: "action",
      reason: "cancelled",
    });
    expect(keyboard()).toBe(product.id);
    await driver.call({ ...mouse, params: { type: "mousePressed", button: "left" } });
    expect(send).not.toHaveBeenCalled();
  });

  describe("an action that ends during a press", () => {
    const press = { type: "mousePressed", button: "left" };
    const release = { type: "mouseReleased", button: "left", buttons: 0 };

    it("releases the press one time before the keyboard goes back", async () => {
      const { driver, keyboard, page, product, send } = await openedPage();
      send.mockReturnValueOnce(new Promise(() => {}));
      void driver.call({ ...mouse, params: press });
      const holders: number[] = [];
      send.mockImplementation(async () => {
        holders.push(keyboard());
        return {};
      });
      page.end("action");
      expect(send).toHaveBeenLastCalledWith(mouse.method, release);
      expect(holders).toEqual([2]);
      expect(keyboard()).toBe(product.id);
      await vi.advanceTimersByTimeAsync(5_000);
      expect(send).toHaveBeenCalledTimes(2);
    });

    it("sends nothing more when the action sent its release", async () => {
      const { driver, page, send } = await openedPage();
      await driver.call({ ...mouse, params: press });
      await driver.call({ ...mouse, params: release });
      page.end("action");
      expect(send).toHaveBeenCalledTimes(2);
    });

    it("releases the press once after the page dialog closes, also when the daemon ends it", async () => {
      const { contents, driver, emit, page, send } = await openedPage();
      send.mockReturnValueOnce(new Promise(() => {}));
      void driver.call({ ...mouse, params: press });
      const dialog = (method: string) =>
        contents.debugger.emit("message", {}, method, { type: "alert" });
      dialog("Page.javascriptDialogOpening");
      page.end("action");
      // The daemon can learn the answer before or after the dialog closes.
      await driver.call({ ...mouse, params: release });
      expect(send).toHaveBeenCalledOnce();
      dialog("Page.javascriptDialogClosed");
      await driver.call({ ...mouse, params: release });
      expect(emit).toHaveBeenLastCalledWith("cdp_reply", { request_id: "r", result: {} });
      expect(send).toHaveBeenCalledTimes(2);
      expect(send).toHaveBeenLastCalledWith(mouse.method, release);
    });

    it("completes the release before the next writer starts", async () => {
      const { driver, emit, page, send } = await openedPage();
      await driver.call({ ...mouse, params: press });
      const released = Promise.withResolvers<object>();
      send.mockReturnValueOnce(released.promise);
      page.cancel();
      const drained = driver.drain(2, { human: true });
      await vi.advanceTimersByTimeAsync(10);
      expect(emit).not.toHaveBeenCalledWith("fence_drained", expect.anything());
      released.resolve({});
      await drained;
      expect(emit).toHaveBeenLastCalledWith("fence_drained", { epoch: 2 });
      expect(send).toHaveBeenCalledTimes(2);
    });
  });

  it("ends the wait at once when the call is cancelled", async () => {
    const { openPage, press, product } = typingApp();
    const { emit, page } = openPage(2);
    press(product, "a");
    void page.request("action", 10_000);
    page.end("other");
    await vi.advanceTimersByTimeAsync(0);
    expect(emit).not.toHaveBeenCalled();
    page.end("action");
    await vi.advanceTimersByTimeAsync(0);
    expect(emit).toHaveBeenCalledExactlyOnceWith(...refused("action", "cancelled"));
  });
});
