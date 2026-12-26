import { EventEmitter } from "node:events";
import { existsSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { app, screen, session, shell, type WebPreferences } from "electron";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import { onDownloadError } from "../native-download";
import { openBrowserTransport, type DesktopCapability } from "../uds-transport";
import {
  attachURL,
  bindBrowserRelay,
  installWebviewGate,
  keepPageZoom,
  validateWebviewAttach,
  type AttachGrant,
} from "../webview-gate";
import { electronFixture, grant as approved, origin, relayPeer, site } from "./browser-fixture";

vi.mock("electron", () => ({
  app: { getPath: vi.fn(() => "") },
  shell: { showItemInFolder: vi.fn() },
  session: { fromPartition: vi.fn() },
  dialog: {},
  screen: { getAllDisplays: vi.fn(() => [{ scaleFactor: 1 }]) },
}));
vi.mock("../uds-transport", () => ({ openBrowserTransport: vi.fn() }));
/** The command that marks a file on macOS. */
const command = vi.hoisted(() =>
  vi.fn(
    (_file: string, _args: string[], _options: object, done: (error: Error | null) => void): void =>
      done(null)
  )
);
vi.mock("node:child_process", async importOriginal => ({
  ...(await importOriginal<typeof import("node:child_process")>()),
  execFile: command,
}));

const grant: AttachGrant = {
  product_wc_id: 7,
  tab_id: "tab-1",
  partition: "persist:browser-0123456789abcdef0123",
  driver_gen: 4,
  attach_nonce: "one-use",
};

function grants() {
  return new Map([[grant.attach_nonce, { grant, expires: 100 }]]);
}

describe("validateWebviewAttach", () => {
  it("consumes the exact binding and removes renderer preferences", () => {
    const entries = grants();
    const params = { src: attachURL(grant), partition: grant.partition, allowpopups: "true" };
    const prefs: WebPreferences = {
      preload: "/untrusted.cjs",
      sandbox: false,
      nodeIntegration: true,
      webSecurity: false,
      transparent: true,
      zoomMode: "default",
      additionalArguments: ["unsafe"],
    };
    expect(validateWebviewAttach(entries, 7, params, prefs, "/pick.cjs", 99)).toEqual(grant);
    expect(prefs).toMatchObject({
      sandbox: true,
      disableHtmlFullscreenWindowResize: true,
      preload: "/pick.cjs",
      contextIsolation: true,
      webSecurity: true,
      nodeIntegration: false,
      nodeIntegrationInSubFrames: true,
      webviewTag: false,
      transparent: false,
      zoomMode: "isolated",
    });
    expect(prefs.additionalArguments).toBeUndefined();
    expect(params).not.toHaveProperty("allowpopups");
    expect(validateWebviewAttach(entries, 7, params, prefs, "/pick.cjs", 99)).toBeNull();
  });

  it.each([
    { tab_id: "tab-2" },
    { driver_gen: 5 },
    { product_wc_id: 8 },
    { partition: "persist:browser-00000000000000000000" },
    { attach_nonce: "wrong" },
  ])("rejects a substituted field %o", change => {
    const attempt = { ...grant, ...change };
    const params = { src: attachURL(attempt), partition: attempt.partition };
    expect(
      validateWebviewAttach(grants(), attempt.product_wc_id, params, {}, "/pick.cjs", 1)
    ).toBeNull();
  });

  it("leaves a page with a saved position empty for its restore", () => {
    const saved = { ...grant, restores: true };
    const params = { src: attachURL(saved), partition: saved.partition };
    const entries = new Map([[saved.attach_nonce, { grant: saved, expires: 100 }]]);
    expect(validateWebviewAttach(entries, 7, params, {}, "/pick.cjs", 1)).toEqual(saved);
    expect(params).toEqual({ partition: saved.partition });
  });

  it("expires the nonce at the deadline", () => {
    const params = { src: attachURL(grant), partition: grant.partition };
    expect(validateWebviewAttach(grants(), 7, params, {}, "/pick.cjs", 100)).toBeNull();
  });
});

it.each([{ partition: "persist:other" }, { tab_id: "" }, { driver_gen: 0 }, { driver_gen: 1.5 }])(
  "rejects a malformed grant even with an exact pending nonce %j",
  change => {
    const invalid = { ...grant, ...change };
    const entries = new Map([[invalid.attach_nonce, { grant: invalid, expires: 100 }]]);
    const params = { src: attachURL(invalid), partition: invalid.partition };
    expect(validateWebviewAttach(entries, 7, params, {}, "/pick.cjs", 1)).toBeNull();
    expect(entries.size).toBe(0);
  }
);

function gateFixture(capabilities: DesktopCapability[] = []) {
  const f = electronFixture();
  const peer = relayPeer();
  vi.mocked(session.fromPartition).mockReturnValue(f.session);
  const connect = vi.mocked(openBrowserTransport);
  connect.mockReset().mockResolvedValue({ stream: peer.stream, origins: [], capabilities });
  installWebviewGate(f.browserWindow, origin, join("preloads", "product.cjs"));
  onTestFinished(() => {
    f.product.emit("destroyed");
    peer.stream.destroy();
  });
  const event = { sender: f.product, senderFrame: f.product.mainFrame };
  const invoke = f.handlers.get("browser:authorize")!;
  const toggle = f.handlers.get("browser:toggle-devtools")!;
  const pick = f.handlers.get("browser:pick-mode")!;
  async function authorize(nonce = approved.attach_nonce) {
    const result = invoke(event, approved.tab_id);
    const request = await peer.next();
    expect(request).toMatchObject({
      type: "authorize_tab_req",
      tab_id: approved.tab_id,
      product_wc_id: f.product.id,
    });
    const reply = { ...approved, attach_nonce: nonce };
    peer.receive({ ...reply, type: "authorize_tab_res", request_id: request.request_id });
    const params = { src: attachURL(reply), partition: reply.partition };
    await expect(result).resolves.toEqual(params);
    return params;
  }
  function attempt(params: Record<string, string>, sender: unknown = f.product) {
    const preventDefault = vi.fn();
    const preferences: WebPreferences = { preload: "unsafe", nodeIntegration: true };
    f.product.emit("will-attach-webview", { preventDefault, sender }, preferences, { ...params });
    return { preferences, preventDefault };
  }
  function attach() {
    f.product.emit("did-attach-webview", {}, f.guest);
  }
  function navigate() {
    f.product.emit("did-start-navigation", { isMainFrame: true, isSameDocument: false });
  }
  return {
    ...f,
    ...peer,
    event,
    connect,
    invoke,
    toggle,
    pick,
    authorize,
    attempt,
    attach,
    navigate,
  };
}

async function attachedGate(capabilities?: DesktopCapability[]) {
  const f = gateFixture(capabilities);
  f.product.emit("did-finish-load");
  const params = await f.authorize();
  expect(f.connect).toHaveBeenCalledOnce();
  const { preventDefault, preferences } = f.attempt(params);
  expect(preventDefault).not.toHaveBeenCalled();
  expect(preferences).toMatchObject({
    preload: join("preloads", "pick-preload.cjs"),
    sandbox: true,
    webviewTag: false,
    contextIsolation: true,
    nodeIntegration: false,
  });
  f.attach();
  expect(await f.next()).toMatchObject({ type: "attached", ...approved, guest_wc_id: f.guest.id });
  return f;
}

/** A download of Electron, which a cancel ends at once. */
function downloadItem() {
  const item = Object.assign(new EventEmitter(), {
    getFilename: () => "../private\\report.csv",
    setSavePath: vi.fn<(path: string) => void>(),
    getReceivedBytes: vi.fn(() => 0),
    getTotalBytes: () => 100,
    canResume: vi.fn(() => true),
    resume: vi.fn(),
    cancel: vi.fn(),
  });
  item.cancel.mockImplementation(() => {
    item.emit("done", {}, "cancelled");
  });
  return item;
}

interface DownloadNotice {
  download_id: string;
  state: string;
  filename: string;
}

/** The next report of a download that is not in progress. The app can mark the file before it. */
function nextResult({ product }: Pick<ReturnType<typeof electronFixture>, "product">) {
  const { promise, resolve } = Promise.withResolvers<DownloadNotice>();
  product.send.mockImplementation((channel: string, notice: DownloadNotice) => {
    if (channel === "browser:download" && notice.state !== "progressing") resolve(notice);
  });
  return promise;
}

async function downloadGate(capabilities?: DesktopCapability[]) {
  const f = await attachedGate(capabilities);
  const folder = mkdtempSync(join(tmpdir(), "browser-downloads-"));
  vi.mocked(app.getPath).mockReturnValue(folder);
  onTestFinished(() => {
    vi.useRealTimers();
    vi.mocked(app.getPath).mockReturnValue("");
    rmSync(folder, { recursive: true, force: true });
  });
  const notice = () => f.product.send.mock.lastCall?.[1] as DownloadNotice;
  const start = () => {
    const item = downloadItem();
    f.partition.emit("will-download", { preventDefault: vi.fn() }, item, f.contents);
    return { item, id: notice().download_id, path: item.setSavePath.mock.calls[0]![0] };
  };
  return { ...f, folder, notice, start };
}

function onPlatform(platform: NodeJS.Platform) {
  const original = Object.getOwnPropertyDescriptor(process, "platform")!;
  Object.defineProperty(process, "platform", { ...original, value: platform });
  onTestFinished(() => {
    Object.defineProperty(process, "platform", original);
  });
}

describe("product webview gate", () => {
  it("saves concurrent downloads safely and reveals only a completed file from its product frame", async () => {
    const f = await attachedGate();
    const folder = mkdtempSync(join(tmpdir(), "browser-downloads-"));
    onTestFinished(() => rmSync(folder, { recursive: true, force: true }));
    writeFileSync(join(folder, "report.csv"), "original");
    const show = f.handlers.get("browser:show-download")!;
    const start = () => {
      const item = downloadItem();
      const event = { preventDefault: vi.fn() };
      vi.mocked(app.getPath).mockReturnValueOnce(folder);
      f.partition.emit("will-download", event, item, f.contents);
      expect(app.getPath).toHaveBeenLastCalledWith("downloads");
      expect(event.preventDefault).not.toHaveBeenCalled();
      const notice = f.product.send.mock.lastCall?.[1] as { download_id: string };
      expect(f.product.send).toHaveBeenLastCalledWith(
        "browser:download",
        expect.objectContaining({
          tab_id: approved.tab_id,
          download_id: expect.any(String),
          state: "progressing",
          received: 0,
          total: 100,
        })
      );
      return { item, id: notice.download_id };
    };
    const first = start();
    const second = start();
    const target = join(folder, "report (1).csv");
    expect(first.item.setSavePath).toHaveBeenCalledExactlyOnceWith(target);
    expect(second.item.setSavePath).toHaveBeenCalledExactlyOnceWith(join(folder, "report (2).csv"));
    expect(first.id).not.toBe(second.id);
    expect(() => show(f.event, first.id)).toThrow("unavailable");
    first.item.getReceivedBytes.mockReturnValue(50);
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const now = vi.spyOn(Date, "now").mockReturnValue(Date.now() + 500);
    first.item.emit("updated", {}, "progressing");
    first.item.emit("updated", {}, "interrupted");
    now.mockRestore();
    expect(first.item.resume).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1_000);
    vi.useRealTimers();
    expect(first.item.resume).toHaveBeenCalledOnce();
    expect(first.item.cancel).not.toHaveBeenCalled();
    expect(f.product.send).toHaveBeenLastCalledWith(
      "browser:download",
      expect.objectContaining({
        download_id: first.id,
        received: 50,
        total: 100,
      })
    );
    writeFileSync(target, "complete");
    const result = nextResult(f);
    first.item.emit("done", {}, "completed");
    await expect(result).resolves.toMatchObject({
      download_id: first.id,
      filename: "report (1).csv",
      state: "completed",
    });
    expect(() => show({ ...f.event, senderFrame: {} }, first.id)).toThrow("denied");
    expect(() => show(f.event, target)).toThrow("denied");
    const other = gateFixture();
    expect(() => other.handlers.get("browser:show-download")!(other.event, first.id)).toThrow(
      "unavailable"
    );
    show(f.event, first.id);
    expect(shell.showItemInFolder).toHaveBeenCalledExactlyOnceWith(target);
    second.item.emit("done", {}, "interrupted");
    expect(f.product.send).toHaveBeenLastCalledWith(
      "browser:download",
      expect.objectContaining({
        download_id: second.id,
        state: "failed",
      })
    );
    expect(() => show(f.event, second.id)).toThrow("unavailable");
    const third = start();
    third.item.canResume.mockReturnValue(false);
    third.item.emit("updated", {}, "interrupted");
    expect(third.item.resume).not.toHaveBeenCalled();
    expect(third.item.cancel).toHaveBeenCalledOnce();
    expect(f.product.send).toHaveBeenLastCalledWith(
      "browser:download",
      expect.objectContaining({ download_id: third.id, state: "failed" })
    );
    expect(() => show(f.event, third.id)).toThrow("unavailable");
    expect(readFileSync(join(folder, "report.csv"), "utf8")).toBe("original");
    expect(readdirSync(folder).sort()).toEqual(["report (1).csv", "report.csv"]);
    expect(first.item.listenerCount("updated")).toBe(0);
    expect(second.item.listenerCount("updated")).toBe(0);
    expect(third.item.listenerCount("updated")).toBe(0);
  });

  it("bounds total download time even when new bytes arrive", async () => {
    const f = await downloadGate();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const { item, id } = f.start();
    vi.advanceTimersByTime(29 * 60_000);
    item.getReceivedBytes.mockReturnValue(1);
    item.emit("updated", {}, "progressing");
    expect(item.cancel).not.toHaveBeenCalled();
    vi.advanceTimersByTime(60_000);
    expect(item.cancel).toHaveBeenCalledOnce();
    expect(f.notice()).toMatchObject({ download_id: id, state: "failed", reason: "expired" });
    expect(vi.getTimerCount()).toBe(0);
  });

  it("ends an interrupted download only after many attempts without a new byte", async () => {
    const f = await downloadGate();
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const { item, id } = f.start();
    const interrupt = () => {
      item.emit("updated", {}, "interrupted");
      vi.advanceTimersByTime(30_000);
    };
    // Each new byte shows that the server answers again.
    for (let received = 1; received <= 50; received++) {
      item.getReceivedBytes.mockReturnValue(received);
      interrupt();
    }
    expect(item.resume).toHaveBeenCalledTimes(50);
    expect(item.cancel).not.toHaveBeenCalled();
    item.resume.mockClear();
    while (!item.cancel.mock.calls.length && item.resume.mock.calls.length < 50) interrupt();
    expect(item.resume.mock.calls.length).toBeGreaterThan(1);
    expect(item.cancel).toHaveBeenCalledOnce();
    expect(f.notice()).toMatchObject({ download_id: id, state: "failed" });
    expect(f.notice()).not.toHaveProperty("reason");
    expect(vi.getTimerCount()).toBe(0);
  });

  it("stops a download at the request of its product frame, or when the window closes", async () => {
    const f = await downloadGate();
    const cancel = f.handlers.get("browser:cancel-download")!;
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    const { item, id } = f.start();
    item.emit("updated", {}, "interrupted");
    expect(() => cancel({ ...f.event, senderFrame: {} }, id)).toThrow("denied");
    expect(() => cancel(f.event, "other")).toThrow("unavailable");
    expect(item.cancel).not.toHaveBeenCalled();
    cancel(f.event, id);
    expect(item.cancel).toHaveBeenCalledOnce();
    expect(f.notice()).toMatchObject({ download_id: id, state: "cancelled" });
    expect(f.notice()).not.toHaveProperty("reason");
    expect(readdirSync(f.folder)).toEqual([]);
    expect(() => cancel(f.event, id)).toThrow("unavailable");

    const waiting = f.start().item;
    const running = f.start().item;
    waiting.emit("updated", {}, "interrupted");
    f.product.emit("destroyed");
    expect(waiting.cancel).toHaveBeenCalledOnce();
    expect(running.cancel).not.toHaveBeenCalled();
    running.emit("updated", {}, "interrupted");
    expect(running.cancel).toHaveBeenCalledOnce();
    vi.advanceTimersByTime(60_000);
    for (const download of [item, waiting, running]) expect(download.resume).not.toHaveBeenCalled();
  });

  it("marks a file on macOS before it reports the file, and removes a file without a mark", async () => {
    const f = await downloadGate();
    onPlatform("darwin");
    const logged = vi.fn();
    onDownloadError(logged);
    onTestFinished(() => {
      onDownloadError(() => undefined);
    });
    command.mockClear();
    const first = f.start();
    writeFileSync(first.path, "data");
    const saved = nextResult(f);
    first.item.emit("done", {}, "completed");
    expect(f.notice().state).toBe("progressing");
    await expect(saved).resolves.toMatchObject({ download_id: first.id, state: "completed" });
    expect(command).toHaveBeenCalledExactlyOnceWith(
      "/usr/bin/xattr",
      [
        "-w",
        "com.apple.quarantine",
        expect.stringMatching(/^0081;[0-9a-f]+;CompozyOS;[0-9A-F-]{36}$/u),
        first.path,
      ],
      expect.anything(),
      expect.any(Function)
    );
    expect(readFileSync(first.path, "utf8")).toBe("data");

    const second = f.start();
    command.mockImplementationOnce((_file, _args, _options, done) =>
      done(new Error("Refused: " + second.path))
    );
    writeFileSync(second.path, "data");
    const refused = nextResult(f);
    second.item.emit("done", {}, "completed");
    await expect(refused).resolves.toMatchObject({ download_id: second.id, state: "failed" });
    expect(existsSync(second.path)).toBe(false);
    expect(logged).toHaveBeenCalledOnce();
    // The name of a file is private, and the log goes into a diagnostic bundle.
    expect(String(logged.mock.calls[0]?.[0])).not.toContain(second.path);
  });

  it("marks a file that waited when the operator saves it on macOS", async () => {
    const f = await downloadGate(["gesture"]);
    onPlatform("darwin");
    command.mockClear();
    const save = f.handlers.get("browser:save-download")!;
    const kept = f.start();
    writeFileSync(kept.path, "data");
    kept.item.emit("done", {}, "completed");
    expect(f.notice()).toMatchObject({ download_id: kept.id, state: "kept" });
    const target = join(f.folder, "report.csv");
    command.mockImplementationOnce((_file, _args, _options, done) => done(new Error("Refused")));
    await expect(save(f.event, kept.id)).rejects.toThrow("mark");
    expect(existsSync(target)).toBe(false);
    // The file still waits, so the operator can try again.
    await save(f.event, kept.id);
    expect(command.mock.lastCall?.[1]).toContain(target);
    expect(f.notice()).toMatchObject({ filename: "report.csv", state: "completed" });
    expect(readFileSync(target, "utf8")).toBe("data");
  });

  it("keeps a file that the operator did not cause until the operator saves it", async () => {
    const f = await attachedGate(["gesture"]);
    const folder = mkdtempSync(join(tmpdir(), "browser-downloads-"));
    onTestFinished(() => rmSync(folder, { recursive: true, force: true }));
    vi.mocked(app.getPath).mockReturnValue(folder);
    onTestFinished(() => {
      vi.mocked(app.getPath).mockReturnValue("");
    });
    const files = () => readdirSync(folder).filter(name => name.endsWith(".csv"));
    const download = () => {
      let path = "";
      const item = Object.assign(new EventEmitter(), {
        getFilename: () => "report.csv",
        setSavePath: (target: string) => (path = target),
        getReceivedBytes: () => 4,
        getTotalBytes: () => 4,
      });
      f.partition.emit("will-download", { preventDefault: vi.fn() }, item, f.contents);
      writeFileSync(path, "data");
      item.emit("done", {}, "completed");
      const notice = f.product.send.mock.lastCall?.[1] as { download_id: string; state: string };
      return { path, id: notice.download_id, state: notice.state };
    };
    const save = f.handlers.get("browser:save-download")!;
    const show = f.handlers.get("browser:show-download")!;

    const kept = download();
    expect(kept.state).toBe("kept");
    expect(files()).toEqual([]);
    expect(() => show(f.event, kept.id)).toThrow("unavailable");
    expect(() => save({ ...f.event, senderFrame: {} }, kept.id)).toThrow("denied");
    await save(f.event, kept.id);
    expect(f.product.send).toHaveBeenLastCalledWith(
      "browser:download",
      expect.objectContaining({ download_id: kept.id, filename: "report.csv", state: "completed" })
    );
    expect(readFileSync(join(folder, "report.csv"), "utf8")).toBe("data");
    expect(existsSync(kept.path)).toBe(false);
    show(f.event, kept.id);
    expect(shell.showItemInFolder).toHaveBeenLastCalledWith(join(folder, "report.csv"));
    await expect(save(f.event, kept.id)).rejects.toThrow("unavailable");

    // The menu of the app is a direct request, also in a private page.
    const click = { mediaType: "image", srcURL: site + "/a.png", linkURL: "", selectionText: "" };
    f.guest.emit("context-menu", {}, { ...click, x: 1, y: 1 });
    const menu = f.product.send.mock.lastCall?.[1] as { menu_id: string };
    f.handlers.get("browser:menu-action")!(f.event, approved.tab_id, menu.menu_id, "save_image");
    const result = nextResult(f);
    download();
    await expect(result).resolves.toMatchObject({ state: "completed" });
    expect(files()).toHaveLength(2);

    // This page is private, so its file goes away with it.
    const left = download();
    expect(existsSync(left.path)).toBe(true);
    f.guest.close();
    expect(existsSync(left.path)).toBe(false);
    await expect(save(f.event, left.id)).rejects.toThrow("unavailable");
  });

  it("returns the keyboard only from the focused guest in the active window", async () => {
    const f = await attachedGate();
    const release = f.handlers.get("browser:release-focus")!;
    expect(() => release({ ...f.event, senderFrame: {} }, approved.tab_id)).toThrow("denied");
    release(f.event, "other");
    f.window.isFocused.mockReturnValue(false);
    release(f.event, approved.tab_id);
    f.window.isFocused.mockReturnValue(true);
    f.guest.isFocused.mockReturnValue(false);
    release(f.event, approved.tab_id);
    expect(f.product.focus).not.toHaveBeenCalled();
    f.guest.isFocused.mockReturnValue(true);
    release(f.event, approved.tab_id);
    expect(f.product.focus).toHaveBeenCalledOnce();
  });

  it("changes page zoom on the bound guest and keeps it when the product window has a new zoom", async () => {
    const f = await attachedGate();
    const display = f.handlers.get("browser:display")!;
    await expect(display(f.event, approved.tab_id, true, 5.1)).rejects.toThrow();
    await expect(display(f.event, "other", true, 1.25)).rejects.toThrow();
    await expect(
      display({ ...f.event, senderFrame: {} }, approved.tab_id, true, 2)
    ).rejects.toThrow();
    expect(f.guest.setZoomFactor).not.toHaveBeenCalled();
    await display(f.event, approved.tab_id, true, 1.25);
    expect(f.guest.setZoomFactor).toHaveBeenCalledExactlyOnceWith(1.25);
    keepPageZoom(f.productContents);
    expect(f.guest.setZoomFactor).toHaveBeenCalledTimes(2);
    expect(f.guest.setZoomFactor).toHaveBeenLastCalledWith(1.25);
    await display(f.event, approved.tab_id, true, 2);
    expect(f.guest.setZoomFactor).toHaveBeenLastCalledWith(2);
    expect(f.guest.debugger.sendCommand.mock.calls.map(([method]) => method)).not.toContain(
      "Emulation.setDeviceMetricsOverride"
    );
  });

  it("keeps the size of a page while its window moves between displays of different scales", async () => {
    const displays = (...scales: number[]) =>
      vi
        .mocked(screen.getAllDisplays)
        .mockReturnValue(scales.map(scaleFactor => ({ scaleFactor }) as Electron.Display));
    displays(2);
    onTestFinished(() => {
      vi.useRealTimers();
      displays(1);
    });
    const f = await attachedGate();
    vi.useFakeTimers();
    const place = f.handlers.get("browser:place")!;
    expect(() => place({ ...f.event, senderFrame: {} }, approved.tab_id, 590, 555)).toThrow();
    expect(() => place(f.event, "other", 590, 555)).toThrow();
    expect(() => place(f.event, approved.tab_id, 0, 555)).toThrow();
    const sent = () => {
      const { calls } = f.guest.debugger.sendCommand.mock;
      const metrics = calls.filter(([method]) => method.includes("DeviceMetricsOverride"));
      f.guest.debugger.sendCommand.mockClear();
      return metrics.map(([method, params]) => [method, params]);
    };
    const held = (width: number, height: number) => [
      "Emulation.setDeviceMetricsOverride",
      { width, height, mobile: false, deviceScaleFactor: 0, dontSetVisibleSize: true },
    ];
    const free = ["Emulation.clearDeviceMetricsOverride", undefined];
    f.product.getZoomFactor.mockReturnValue(1.5);
    place(f.event, approved.tab_id, 590, 400);
    f.window.emit("move");
    await vi.advanceTimersByTimeAsync(1000);
    expect(sent()).toEqual([]);

    // The command goes in the event itself, before the shell knows the new scale.
    displays(2, 1);
    f.window.emit("move");
    expect(sent()).toEqual([held(885, 600)]);
    await vi.advanceTimersByTimeAsync(900);
    f.window.emit("move");
    place(f.event, approved.tab_id, 590, 400);
    await vi.advanceTimersByTimeAsync(900);
    expect(sent()).toEqual([]);
    place(f.event, approved.tab_id, 400, 400);
    expect(sent()).toEqual([held(600, 600)]);
    await vi.advanceTimersByTimeAsync(100);
    expect(sent()).toEqual([free]);

    // The window goes back to the last display when the operator disconnects the other one.
    displays(2);
    f.window.emit("move");
    expect(sent()).toEqual([held(600, 600)]);
    f.guest.close();
    await vi.advanceTimersByTimeAsync(1000);
    expect(sent()).toEqual([]);
  });

  it.each([
    ["page", "did-navigate"],
    ["error page", "did-fail-provisional-load"],
  ])(
    "removes the attach document from the history after the first %s",
    async (_page, committed) => {
      const f = await attachedGate();
      const history = f.guest.navigationHistory;
      const commit = (index: number, first: string) => {
        history.getActiveIndex.mockReturnValue(index);
        history.getEntryAtIndex.mockReturnValue({ url: first, title: "" });
        f.guest.emit(committed);
      };
      // A new empty tab has no other page, and a site can open a blank page itself.
      commit(0, attachURL(approved));
      commit(1, "about:blank");
      commit(1, site + "/home");
      expect(history.removeEntryAtIndex).not.toHaveBeenCalled();
      commit(1, attachURL(approved));
      expect(history.removeEntryAtIndex).toHaveBeenCalledExactlyOnceWith(0);
    }
  );

  it("rejects direct guests, subframes and malformed IPC before any transport opens", async () => {
    const f = gateFixture();
    for (const src of ["https://a.invalid", "about:blank#tab=tab_1", attachURL(approved)]) {
      expect(
        f.attempt({ src, partition: approved.partition }).preventDefault
      ).toHaveBeenCalledOnce();
    }
    f.attach();
    expect(f.guest.close).toHaveBeenCalledOnce();
    const child = { ...f.event, senderFrame: { origin } };
    await expect(f.invoke(child, approved.tab_id)).rejects.toThrow("denied");
    await expect(f.invoke(f.event, "../tab")).rejects.toThrow("denied");
    expect(() => f.toggle(child, approved.tab_id)).toThrow("denied");
    expect(() => f.toggle(f.event, "../tab")).toThrow("denied");
    expect(() => f.pick(child, approved.tab_id, "pick")).toThrow("denied");
    expect(() => f.pick(f.event, "../tab", "pick")).toThrow("denied");
    const keymap = f.handlers.get("browser:keymap")!;
    expect(() => keymap(child, [])).toThrow("denied");
    expect(() => keymap(f.event, [{ code: "KeyK" }])).toThrow("denied");
    expect(() => f.pick(f.event, approved.tab_id, "../pick")).toThrow("denied");
    expect(() => f.pick(f.event, approved.tab_id, null)).toThrow("unavailable");
    expect(() => f.toggle(f.event, approved.tab_id)).toThrow("unavailable");
    f.product.mainFrame.origin = "https://other.invalid";
    f.product.emit("did-finish-load");
    expect(f.connect).not.toHaveBeenCalled();
  });

  it("shares startup, enforces the guest preload and toggles only the attached guest's DevTools", async () => {
    const f = await attachedGate();
    f.toggle(f.event, approved.tab_id);
    expect(f.guest.openDevTools).toHaveBeenCalledExactlyOnceWith({ mode: "detach" });
    f.guest.isDevToolsOpened.mockReturnValue(true);
    f.toggle(f.event, approved.tab_id);
    expect(f.guest.closeDevTools).toHaveBeenCalledOnce();
    expect(() => f.toggle(f.event, "other")).toThrow("unavailable");
    expect(
      f.attempt({ src: attachURL(approved), partition: approved.partition }).preventDefault
    ).toHaveBeenCalledOnce();
    f.product.emit("destroyed");
    expect(f.connect.mock.calls[0]![1].aborted).toBe(true);
    expect(f.stream.destroyed).toBe(true);
    expect(f.guest.close).toHaveBeenCalledOnce();
  });

  it("takes the keys of the current product document from a page of this window", async () => {
    const f = await attachedGate();
    const chord = { alt: false, control: true, meta: false, shift: false, code: "KeyJ" };
    f.handlers.get("browser:keymap")!(f.event, [{ ...chord, page: false }]);
    const press = () => {
      const event = { preventDefault: vi.fn() };
      f.guest.emit("before-input-event", event, { type: "keyDown", ...chord, key: "j" });
      return event.preventDefault.mock.calls.length > 0;
    };
    expect(press()).toBe(true);
    expect(f.product.send).toHaveBeenLastCalledWith("browser:shortcut", {
      ...chord,
      key: "j",
      tab_id: approved.tab_id,
    });
    f.product.send.mockClear();
    f.navigate();
    press();
    expect(f.product.send).not.toHaveBeenCalled();
  });

  it("rejects foreign senders, replaced nonces and expired grants without connecting twice", async () => {
    const f = gateFixture();
    const first = await f.authorize();
    const second = await f.authorize("b".repeat(48));
    expect(f.attempt(first).preventDefault).toHaveBeenCalledOnce();
    expect(f.attempt(second, {}).preventDefault).toHaveBeenCalledOnce();
    expect(f.attempt(second).preventDefault).toHaveBeenCalledOnce();
    vi.useFakeTimers();
    try {
      const old = await f.authorize();
      await vi.advanceTimersByTimeAsync(30001);
      expect(f.attempt(old).preventDefault).toHaveBeenCalledOnce();
      expect(f.connect).toHaveBeenCalledOnce();
    } finally {
      vi.useRealTimers();
    }
  });

  it("invalidates pending attaches only on a new main document", async () => {
    const f = gateFixture();
    const params = await f.authorize();
    f.product.emit("did-start-navigation", { isMainFrame: false, isSameDocument: false });
    f.product.emit("did-start-navigation", { isMainFrame: true, isSameDocument: true });
    expect(f.attempt(params).preventDefault).not.toHaveBeenCalled();
    f.navigate();
    f.attach();
    expect(f.guest.close).toHaveBeenCalledOnce();
    const next = await f.authorize("c".repeat(48));
    f.navigate();
    expect(f.attempt(next).preventDefault).toHaveBeenCalledOnce();
  });

  it.each(["host", "relay", "partition"])(
    "closes guests if the %s changes between attach events",
    async change => {
      const f = gateFixture();
      const params = await f.authorize();
      expect(f.attempt(params).preventDefault).not.toHaveBeenCalled();
      if (change === "host") f.guest.hostWebContents = electronFixture().product;
      if (change === "relay") bindBrowserRelay(f.productContents, relayPeer().stream, []);
      if (change === "partition") f.guest.session = electronFixture().session;
      f.attach();
      expect(f.guest.close).toHaveBeenCalledOnce();
      expect(f.guest.debugger.attach).not.toHaveBeenCalled();
    }
  );

  it("rejects authorization when the document changes during connect or while awaiting a grant", async () => {
    const f = gateFixture();
    const starting = f.invoke(f.event, approved.tab_id);
    f.navigate();
    await expect(starting).rejects.toThrow("expired");
    expect(f.frames).toEqual([]);
    const waiting = f.invoke(f.event, approved.tab_id);
    const request = await f.next();
    f.navigate();
    f.receive({ ...approved, type: "authorize_tab_res", request_id: request.request_id });
    await expect(waiting).rejects.toThrow("expired");
    expect(
      f.attempt({ src: attachURL(approved), partition: approved.partition }).preventDefault
    ).toHaveBeenCalledOnce();
  });

  it.each(["destroyed", "origin", "stream"])(
    "discards a connection that lost its binding during startup: %s",
    async reason => {
      const f = gateFixture();
      const result = f.invoke(f.event, approved.tab_id);
      if (reason === "origin") f.product.mainFrame.origin = "https://other.invalid";
      if (reason === "destroyed") f.product.isDestroyed.mockReturnValue(true);
      if (reason === "stream") f.stream.destroy();
      await expect(result).rejects.toThrow("unavailable");
      expect(f.stream.destroyed).toBe(true);
    }
  );

  it("retries a failed transport and prevents attachment after policy revocation or origin change", async () => {
    const f = gateFixture();
    f.connect.mockRejectedValueOnce(new Error("disabled"));
    await expect(f.invoke(f.event, approved.tab_id)).rejects.toThrow("disabled");
    const params = await f.authorize();
    expect(f.connect).toHaveBeenCalledTimes(2);
    f.receive({ type: "open_tab", ...approved, driver_gen: 4 });
    expect(f.attempt(params).preventDefault).toHaveBeenCalledOnce();
    const waiting = f.invoke(f.event, approved.tab_id);
    const request = await f.next();
    f.receive({
      ...approved,
      driver_gen: 4,
      type: "authorize_tab_res",
      request_id: request.request_id,
    });
    const next = (await waiting) as Record<string, string>;
    f.product.mainFrame.origin = "https://other.invalid";
    expect(f.attempt(next).preventDefault).toHaveBeenCalledOnce();
  });
});

describe("page menu", () => {
  const click = {
    x: 300,
    y: 150,
    linkURL: "",
    srcURL: "",
    mediaType: "none",
    hasImageContents: false,
    isEditable: false,
    selectionText: "",
    formControlType: "none",
  };
  async function menuGate() {
    const f = await attachedGate();
    f.product.send.mockClear();
    const act = f.handlers.get("browser:menu-action")!;
    return {
      ...f,
      /** Right-clicks the page and returns the menu that the shell gets. */
      open(params: Partial<typeof click>) {
        f.guest.emit("context-menu", {}, { ...click, ...params });
        const [channel, menu] = f.product.send.mock.lastCall ?? [];
        f.product.send.mockClear();
        return channel === "browser:context_menu" ? menu : undefined;
      },
      act: (menu: { menu_id: string }, action: string, event: unknown = f.event) =>
        act(event, approved.tab_id, menu.menu_id, action),
    };
  }

  it.each([
    [{ linkURL: site + "/a" }, { target: "link", url: site + "/a", text: "", link_url: "" }],
    [{ linkURL: "javascript:run()" }, { target: "page", url: "" }],
    [{ linkURL: "https://user:pass@a.invalid" }, { target: "page", url: "" }],
    [
      { mediaType: "image", srcURL: site + "/a.png", linkURL: site + "/a", hasImageContents: true },
      {
        target: "image",
        url: site + "/a.png",
        link_url: site + "/a",
        actions: ["copy", "select_all", "inspect", "copy_image", "save_image"],
      },
    ],
    [{ selectionText: "Total" }, { target: "selection", text: "Total", selected: true }],
    [
      { isEditable: true, selectionText: "Total" },
      { target: "field", text: "", selected: true, actions: expect.arrayContaining(["paste"]) },
    ],
    [
      { isEditable: true, selectionText: "secret", formControlType: "input-password" },
      { target: "field", text: "", selected: false },
    ],
  ])("reports the element under a right-click %j", async (params, menu) => {
    const f = await menuGate();
    expect(f.open(params)).toMatchObject({ tab_id: approved.tab_id, ...menu });
  });

  it("keeps a long selection and leaves out only its text", async () => {
    const f = await menuGate();
    const fits = "é".repeat(4096);
    expect(f.open({ selectionText: fits })).toMatchObject({ target: "selection", text: fits });
    const long = f.open({ selectionText: fits + "a" });
    expect(long).toMatchObject({ target: "selection", text: "", selected: true });
    f.act(long, "copy");
    expect(f.guest.copy).toHaveBeenCalledOnce();
    expect(f.open({ isEditable: true, selectionText: fits + "a" })).toMatchObject({
      target: "field",
      text: "",
      selected: true,
    });
  });

  it("gives the point in the zoomed window and does one action at the original point", async () => {
    const f = await menuGate();
    f.product.getZoomFactor.mockReturnValue(1.5);
    const menu = f.open({ mediaType: "image", srcURL: site + "/a.png", hasImageContents: true });
    expect(menu).toMatchObject({ x: 200, y: 100 });
    f.act(menu, "copy_image");
    expect(f.guest.copyImageAt).toHaveBeenCalledExactlyOnceWith(300, 150);
    expect(() => f.act(menu, "copy_image")).toThrow("no longer");
  });

  it("does nothing for an old menu, an action it does not have, or a foreign sender", async () => {
    const f = await menuGate();
    const page = f.open({});
    expect(() => f.act(page, "paste")).toThrow("no longer");
    expect(() => f.act(page, "close")).toThrow("denied");
    expect(() => f.act(page, "copy", { ...f.event, senderFrame: { origin } })).toThrow("denied");

    const field = f.open({ isEditable: true });
    expect(() => f.act(page, "select_all")).toThrow("no longer");
    f.receive({ ...approved, type: "turn", active: true });
    expect(() => f.act(field, "paste")).toThrow("no longer");

    const left = f.open({ isEditable: true });
    f.guest.emit("did-start-navigation", { isMainFrame: true, isSameDocument: false });
    expect(() => f.act(left, "paste")).toThrow("no longer");
    expect(f.guest.paste).not.toHaveBeenCalled();
    expect(f.guest.selectAll).not.toHaveBeenCalled();

    f.guest.isFocused.mockReturnValue(false);
    expect(f.open({})).toBeUndefined();
  });
});

describe("guest picks", () => {
  const point = {
    isTrusted: true,
    tab_id: approved.tab_id,
    annotation_session_id: "pick",
    x: 20,
    y: 30,
  };

  it("forwards one trusted pick from the bound main frame and rejects forged or invalid points", async () => {
    const f = await attachedGate();
    const event = { sender: f.guest, senderFrame: f.guest.mainFrame };
    f.pick(f.event, approved.tab_id, "pick");
    const send = (data: unknown) => f.guest.ipc.emit("browser:pick", event, data);
    f.guest.ipc.emit("browser:pick", { ...event, sender: f.product }, point);
    f.guest.ipc.emit("browser:pick", { ...event, senderFrame: {} }, point);
    for (const invalid of [
      null,
      "point",
      { isTrusted: false },
      { tab_id: "other" },
      { annotation_session_id: "other" },
      { x: "x" },
      { y: "y" },
      { x: NaN },
      { y: Infinity },
      { x: -1 },
      { y: -1 },
    ]) {
      send(invalid && typeof invalid === "object" ? { ...point, ...invalid } : invalid);
    }
    expect(f.product.send).not.toHaveBeenCalled();
    send(point);
    send(point);
    expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:pick", {
      tab_id: approved.tab_id,
      annotation_session_id: "pick",
      x: 20,
      y: 30,
    });
    expect(f.guest.send).toHaveBeenLastCalledWith("browser:pick-mode", null);
    expect(f.guest.ipc.listenerCount("browser:pick")).toBe(0);
  });

  it("ends on Escape in the page and tells the product once", async () => {
    const f = await attachedGate();
    const event = { sender: f.guest, senderFrame: f.guest.mainFrame };
    f.pick(f.event, approved.tab_id, "pick");
    const send = (data: unknown, from: object = event) =>
      f.guest.ipc.emit("browser:pick-cancel", from, data);
    send(point, { ...event, senderFrame: {} });
    send({ ...point, isTrusted: false });
    send({ ...point, annotation_session_id: "other" });
    expect(f.product.send).not.toHaveBeenCalled();
    send(point);
    send(point);
    expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:pick_cancelled", {
      tab_id: approved.tab_id,
      annotation_session_id: "pick",
    });
    expect(f.guest.ipc.listenerCount("browser:pick")).toBe(0);
    expect(f.guest.ipc.listenerCount("browser:pick-cancel")).toBe(0);
  });

  it("keeps picking until the main document changes and notifies the product once", async () => {
    const f = await attachedGate();
    f.pick(f.event, approved.tab_id, "pick");
    f.guest.emit("did-start-navigation", { isMainFrame: false, isSameDocument: false });
    f.guest.emit("did-start-navigation", { isMainFrame: true, isSameDocument: true });
    expect(f.guest.ipc.listenerCount("browser:pick")).toBe(1);
    expect(f.product.send).not.toHaveBeenCalled();
    f.guest.emit("did-start-navigation", { isMainFrame: true, isSameDocument: false });
    f.guest.emit("did-start-navigation", { isMainFrame: true, isSameDocument: false });
    expect(f.guest.ipc.listenerCount("browser:pick")).toBe(0);
    expect(f.guest.send).toHaveBeenLastCalledWith("browser:pick-mode", null);
    expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:pick_cancelled", {
      tab_id: approved.tab_id,
      annotation_session_id: "pick",
    });
  });

  it.each(["stop", "product navigation", "timeout", "guest closed", "product closed"])(
    "cancels and removes pick listeners on %s",
    async reason => {
      const f = await attachedGate();
      vi.useFakeTimers();
      try {
        f.pick(f.event, approved.tab_id, "prior");
        f.pick(f.event, approved.tab_id, "pick");
        expect(f.guest.ipc.listenerCount("browser:pick")).toBe(1);
        if (reason === "stop") f.pick(f.event, approved.tab_id, null);
        if (reason === "product navigation") f.navigate();
        if (reason === "timeout") await vi.advanceTimersByTimeAsync(15 * 60_000);
        if (reason === "guest closed") f.guest.close();
        if (reason === "product closed") f.product.emit("destroyed");
        expect(f.guest.ipc.listenerCount("browser:pick")).toBe(0);
        f.guest.ipc.emit(
          "browser:pick",
          { sender: f.guest, senderFrame: f.guest.mainFrame },
          point
        );
        expect(f.product.send).not.toHaveBeenCalled();
      } finally {
        vi.useRealTimers();
      }
    }
  );
});

it("drops late picks after a frame replacement and after a product origin change", async () => {
  const f = await attachedGate();
  const event = { sender: f.guest, senderFrame: f.guest.mainFrame };
  const point = {
    isTrusted: true,
    tab_id: approved.tab_id,
    annotation_session_id: "active",
    x: 0,
    y: 0,
  };
  f.pick(f.event, approved.tab_id, "active");
  f.guest.mainFrame = { ...event.senderFrame };
  f.guest.ipc.emit("browser:pick", event, point);
  expect(f.guest.ipc.listenerCount("browser:pick")).toBe(1);
  f.pick(f.event, approved.tab_id, "active");
  f.product.mainFrame.origin = "https://other.invalid";
  f.guest.ipc.emit("browser:pick", { ...event, senderFrame: f.guest.mainFrame }, point);
  expect(f.guest.ipc.listenerCount("browser:pick")).toBe(0);
  expect(f.product.send).not.toHaveBeenCalled();
});

it("rejects overlapping attach attempts and closes the guest when a new grant supersedes its binding", async () => {
  const f = gateFixture();
  const first = await f.authorize();
  expect(f.attempt(first).preventDefault).not.toHaveBeenCalled();
  const second = await f.authorize("c".repeat(48));
  expect(f.attempt(second).preventDefault).toHaveBeenCalledOnce();
  f.attach();
  expect(f.guest.close).toHaveBeenCalledOnce();
  expect(f.guest.debugger.attach).not.toHaveBeenCalled();
});

it("reconnects after relay loss and cancels retries on product destruction", async () => {
  vi.useFakeTimers();
  try {
    const f = gateFixture();
    f.product.emit("did-finish-load");
    await vi.advanceTimersByTimeAsync(0);
    f.connect.mockRejectedValue(new Error("offline"));
    f.stream.emit("close");
    await vi.advanceTimersByTimeAsync(250);
    expect(f.connect).toHaveBeenCalledTimes(2);
    f.product.emit("destroyed");
    await vi.advanceTimersByTimeAsync(20000);
    expect(f.connect).toHaveBeenCalledTimes(2);
  } finally {
    vi.useRealTimers();
  }
});
