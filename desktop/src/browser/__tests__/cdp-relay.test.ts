import type { EventEmitter } from "node:events";
import { chmod, mkdir, mkdtemp, rename, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { dirname, join } from "node:path";
import { rootCertificates } from "node:tls";
import { session, dialog, systemPreferences } from "electron";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import { CdpRelay } from "../cdp-relay";
import type { DesktopCapability } from "../uds-transport";
import { certificateOf, electronFixture, grant, policy, relayPeer, site } from "./browser-fixture";

vi.mock("electron", () => ({
  app: { getPath: () => "" },
  session: { fromPartition: vi.fn() },
  dialog: { showMessageBox: vi.fn() },
  screen: { getAllDisplays: () => [{ scaleFactor: 1 }] },
  systemPreferences: { askForMediaAccess: vi.fn(async () => true) },
}));

const identity = { tab_id: grant.tab_id, driver_gen: grant.driver_gen, guest_wc_id: 42 };
const open = {
  type: "open_tab",
  tab_id: grant.tab_id,
  driver_gen: grant.driver_gen,
  product_wc_id: grant.product_wc_id,
};
const purge = {
  type: "pending_partition_purges",
  purges: [{ partition: grant.partition, purge_id: "clear" }],
};

function fixture(capabilities: DesktopCapability[] = []) {
  const electron = electronFixture();
  vi.mocked(session.fromPartition).mockReturnValue(electron.session);
  const peer = relayPeer();
  const relay = new CdpRelay(peer.stream, electron.productContents, [], capabilities);
  onTestFinished(() => relay.close());
  async function authorize(overrides: Record<string, unknown> = {}) {
    const pending = relay.authorize(grant.tab_id, grant.product_wc_id);
    const request = await peer.next();
    expect(request).toMatchObject({
      type: "authorize_tab_req",
      tab_id: grant.tab_id,
      product_wc_id: grant.product_wc_id,
    });
    peer.receive({
      ...grant,
      request_id: request.request_id,
      type: "authorize_tab_res",
      ...overrides,
    });
    return pending;
  }
  return { ...electron, ...peer, relay, authorize };
}

async function attached(
  capabilities?: DesktopCapability[],
  prepare?: (f: ReturnType<typeof fixture>) => void,
  approval?: Record<string, unknown>
) {
  const f = fixture(capabilities);
  prepare?.(f);
  f.receive(open);
  const approved = await f.authorize(approval);
  expect(f.relay.attach(f.browserWindow, f.contents, approved)).toBe(true);
  expect(await f.next()).toMatchObject({ type: "attached", ...grant, guest_wc_id: f.guest.id });
  return f;
}

it("keeps the guest available until the daemon confirms the checkpoint", async () => {
  const f = await attached(["cookie_checkpoint"]);
  // The close button and Quit can overlap. The daemon refuses a second request during a save.
  const saves = [f.relay.checkpoint(), f.relay.checkpoint()];
  const request = await f.next();
  expect(request.type).toBe("cookie_checkpoint_req");
  expect(f.guest.close).not.toHaveBeenCalled();
  f.receive({ type: "cookie_checkpoint_res", request_id: request.request_id, ok: true });
  await Promise.all(saves);
  void f.relay.checkpoint().catch(() => undefined);
  const later = await f.next();
  expect(later.type).toBe("cookie_checkpoint_req");
  expect(later.request_id).not.toBe(request.request_id);
});

it.each([true, false])("retries a refused checkpoint once, then reports %s", async ok => {
  const f = await attached(["cookie_checkpoint"]);
  const save = f.relay.checkpoint().then(
    () => true,
    () => false
  );
  for (const answer of [false, ok]) {
    const request = await f.next();
    expect(request.type).toBe("cookie_checkpoint_req");
    f.receive({ type: "cookie_checkpoint_res", request_id: request.request_id, ok: answer });
  }
  await expect(save).resolves.toBe(ok);
});

describe.skipIf(process.platform === "win32")("Chrome files", () => {
  async function chromeHome() {
    const home = await mkdtemp(join(tmpdir(), "compozy-chrome-"));
    vi.stubEnv("HOME", home);
    const root = join(home, "Library", "Application Support", "Google", "Chrome");
    await mkdir(join(root, "Default"), { recursive: true });
    await writeFile(join(root, "Local State"), "{}");
    onTestFinished(async () => {
      vi.unstubAllEnvs();
      await chmod(root, 0o700);
      await rm(home, { recursive: true, force: true });
    });
    return root;
  }

  async function ask(f: ReturnType<typeof fixture>, chrome_files: Record<string, unknown>) {
    f.receive({ type: "chrome_files_req", request_id: "read", chrome_files });
    const answer = await f.next();
    expect(answer).toMatchObject({ type: "chrome_files_res", request_id: "read" });
    return answer.chrome_files;
  }

  it("gives the daemon the profile list and one consistent copy of the store", async () => {
    const root = await chromeHome();
    const f = fixture(["chrome_files"]);
    expect(await ask(f, { operation: "profiles" })).toEqual({
      folders: ["Default"],
      files: { "Local State": Buffer.from("{}").toString("base64") },
    });
    const copy = { operation: "copy", profile: "Default" };
    expect(await ask(f, copy)).toEqual({ failure: "empty" });
    await writeFile(join(root, "Default", "Cookies"), "old");
    await writeFile(join(root, "Default", "Cookies-wal"), Buffer.from([0, 255]));
    const files = {
      Cookies: Buffer.from("old").toString("base64"),
      "Cookies-wal": Buffer.from([0, 255]).toString("base64"),
    };
    const version = expect.stringMatching(/^3:\d+;-;2:\d+;$/u);
    expect(await ask(f, copy)).toEqual({ version, files });
    expect(await ask(f, { ...copy, operation: "version" })).toEqual({ version });

    // Chrome moves the store and leaves the marker.
    await mkdir(join(root, "Default", "Network"));
    await writeFile(join(root, "Default", "Network", "Cookies"), "moved");
    await writeFile(join(root, "Default", "Network", "NetworkDataMigrated"), "");
    expect(await ask(f, copy)).toMatchObject({
      files: { Cookies: Buffer.from("moved").toString("base64") },
    });
  });

  it.each([
    [{ operation: "copy", profile: "Profile 9" }, "missing"],
    [{ operation: "copy", profile: "../Chrome/Default" }, "missing"],
    [{ operation: "copy" }, "missing"],
    [{ operation: "delete", profile: "Default" }, "failed"],
  ])("refuses %j", async (request, failure) => {
    await chromeHome();
    expect(await ask(fixture(["chrome_files"]), request)).toEqual({ failure });
  });

  it("reads the folder of Dia only for a request that names it", async () => {
    const chrome = await chromeHome();
    await writeFile(join(chrome, "Default", "Cookies"), "chrome");
    const dia = join(dirname(dirname(chrome)), "Dia", "User Data", "Default");
    await mkdir(dia, { recursive: true });
    await writeFile(join(dia, "Cookies"), "dia");
    const f = fixture(["chrome_files", "dia_files"]);
    const copy = { operation: "copy", profile: "Default" };
    for (const [request, stored] of [
      [{ ...copy, source: "dia" }, "dia"],
      [copy, "chrome"],
    ] as const)
      expect(await ask(f, request)).toMatchObject({
        files: { Cookies: Buffer.from(stored).toString("base64") },
      });
    expect(await ask(f, { ...copy, source: "../Dia" })).toEqual({ failure: "failed" });
  });

  it("follows no link out of the Chrome folder", async () => {
    const root = await chromeHome();
    const outside = join(dirname(root), "Outside");
    await mkdir(outside);
    await writeFile(join(outside, "Cookies"), "private");
    await symlink(outside, join(root, "Linked"));
    await symlink(join(root, "Default"), join(root, "Inside"));
    await symlink(join(outside, "Cookies"), join(root, "Default", "Cookies"));
    const f = fixture(["chrome_files"]);
    for (const profile of ["Linked", "Default"])
      for (const operation of ["copy", "version"])
        expect(await ask(f, { operation, profile })).toEqual({ failure: "missing" });
    const { folders } = (await ask(f, { operation: "profiles" })) as { folders: string[] };
    expect(folders.toSorted()).toEqual(["Default", "Inside"]);
    await rename(join(root, "Local State"), join(outside, "Local State"));
    await symlink(join(outside, "Local State"), join(root, "Local State"));
    expect(await ask(f, { operation: "profiles" })).toEqual({ failure: "missing" });
  });

  it("sends large copies one at a time and keeps the relay open", async () => {
    const root = await chromeHome();
    await writeFile(join(root, "Default", "Cookies"), Buffer.alloc(26 * 1024 * 1024));
    const f = fixture(["chrome_files"]);
    const sent: (() => void)[] = [];
    const write = f.stream._write.bind(f.stream);
    vi.spyOn(f.stream, "_write").mockImplementation((data, encoding, done) =>
      write(data, encoding, () => sent.push(done))
    );
    const chrome_files = { operation: "copy", profile: "Default" };
    f.receive({ type: "chrome_files_req", request_id: "first", chrome_files });
    f.receive({ type: "chrome_files_req", request_id: "second", chrome_files });
    expect((await f.next()).request_id).toBe("first");
    const second = f.next();
    // The reader of the second copy finishes while the first answer still fills the stream.
    await vi.waitFor(() => expect(f.stream.listenerCount("drain")).toBe(1), { timeout: 10_000 });
    expect(f.stream.destroyed).toBe(false);
    sent.shift()?.();
    expect((await second).request_id).toBe("second");
    expect(f.stream.destroyed).toBe(false);
    sent.shift()?.();
  });

  it.skipIf(process.getuid?.() === 0)("reports a folder that the system denies", async () => {
    await chmod(await chromeHome(), 0o000);
    const f = fixture(["chrome_files"]);
    expect(await ask(f, { operation: "profiles" })).toEqual({ failure: "denied" });
    expect(await ask(f, { operation: "version", profile: "Default" })).toEqual({
      failure: "denied",
    });
  });
});

it.each([
  { type: "nav_guard_res" },
  { tab_id: "other" },
  { product_wc_id: 99 },
  { driver_gen: 4 },
  { attach_nonce: "" },
])("rejects a mismatched authorization reply %j", async overrides => {
  const f = fixture();
  f.receive(open);
  await expect(f.authorize(overrides)).rejects.toThrow("Browser attach denied");
});

it("retires a restored guest even when authorization precedes open_tab", async () => {
  const f = fixture();
  const approved = await f.authorize();
  expect(f.relay.attach(f.browserWindow, f.contents, approved)).toBe(true);
  expect(await f.next()).toMatchObject({ type: "attached" });
  f.receive({ ...identity, type: "release" });
  expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:release", {
    tab_id: grant.tab_id,
  });
  expect(f.guest.close).toHaveBeenCalledOnce();
  expect(await f.next()).toMatchObject({ type: "detached", reason: "closed" });
});

it("revokes an unconsumed grant only when the released generation matches", async () => {
  const f = fixture();
  f.receive(open);
  const approved = await f.authorize();
  f.receive({ ...identity, type: "release", driver_gen: grant.driver_gen + 1 });
  expect(f.relay.permits(approved)).toBe(true);
  f.receive({ ...identity, type: "release" });
  expect(f.relay.permits(approved)).toBe(false);
});

it("consumes the exact grant once and restricts the guest to its host window and partition", async () => {
  const f = fixture();
  const approved = await f.authorize();
  const other = electronFixture();
  other.product.id = 23;
  expect(f.relay.attach(f.browserWindow, f.contents, { ...approved })).toBe(false);
  expect(f.relay.attach(other.browserWindow, f.contents, approved)).toBe(false);
  expect(f.relay.attach(f.browserWindow, other.contents, approved)).toBe(false);
  expect(f.relay.permits(approved)).toBe(false);
  const fresh = await f.authorize();
  expect(f.relay.attach(f.browserWindow, f.contents, fresh)).toBe(true);
  expect(f.relay.attach(f.browserWindow, f.contents, fresh)).toBe(false);
  expect(f.relay.guestForWindow(other.browserWindow, grant.tab_id)).toBeUndefined();
  expect(f.relay.guestForWindow(f.browserWindow, grant.tab_id)).toBe(f.contents);
  expect(await f.next()).toMatchObject({ type: "attached" });
  await expect(f.authorize()).rejects.toThrow("Browser attach denied");
  f.guest.isDestroyed.mockReturnValue(true);
  expect(f.relay.guestForWindow(f.browserWindow, grant.tab_id)).toBeUndefined();
});

it("resumes commands and accepts another press when a close checkpoint rejects input", async () => {
  const f = await attached();
  const press = () =>
    f.guest.emit("before-mouse-event", { preventDefault: vi.fn() }, { type: "mouseDown" });
  const claim = { ...identity, type: "human_input", epoch: 2, desktop_input_seq: 1 };
  const rejection = { ...identity, type: "human_input_rejected", desktop_input_seq: 1 };
  const call = {
    ...identity,
    type: "cdp_call",
    method: "Runtime.evaluate",
    expected_epoch: 1,
    request_id: "pending",
  };
  // The replay of a press keeps the key that the operator holds.
  f.guest.emit("before-input-event", {}, { type: "keyDown", key: "Meta", meta: true });
  press();
  expect(await f.next()).toEqual(claim);
  f.receive({ ...rejection, driver_gen: grant.driver_gen + 1 });
  f.receive(call);
  expect(await f.next()).toEqual({
    ...identity,
    type: "cdp_reply",
    request_id: "pending",
    error: "Browser command failed.",
  });
  expect(f.guest.debugger.sendCommand).not.toHaveBeenCalled();
  f.receive(rejection);
  f.receive({ ...call, request_id: "retry" });
  expect(await f.next()).toEqual({
    ...identity,
    type: "cdp_reply",
    request_id: "retry",
    result: {},
  });
  press();
  expect(await f.next()).toEqual({ ...claim, desktop_input_seq: 2 });
  f.receive(rejection);
  expect(f.guest.sendInputEvent).not.toHaveBeenCalled();
  f.receive({ ...identity, type: "fence_drain", epoch: 2, active: false, human: true });
  expect(await f.next()).toEqual({ ...identity, type: "fence_drained", epoch: 2 });
  expect(f.guest.sendInputEvent).toHaveBeenCalledExactlyOnceWith({
    type: "mouseDown",
    modifiers: ["meta"],
  });
  press();
  expect(f.frames).toHaveLength(0);
});

it("routes only current-generation commands and closes the previous guest on migration", async () => {
  const f = await attached();
  f.product.send.mockClear();
  const call = {
    ...identity,
    type: "cdp_call",
    method: "Page.getFrameTree",
    request_id: "r",
    cdp_session_id: "frame",
  };
  f.receive({ ...call, driver_gen: 2 });
  f.receive({ ...call, tab_id: "other" });
  expect(f.guest.debugger.sendCommand).not.toHaveBeenCalled();
  f.receive(call);
  expect(await f.next()).toEqual({ ...identity, type: "cdp_reply", request_id: "r", result: {} });
  expect(f.guest.debugger.sendCommand).toHaveBeenCalledExactlyOnceWith(
    call.method,
    undefined,
    "frame"
  );
  f.receive({ ...identity, type: "fence_drain", epoch: 5, active: true });
  expect(await f.next()).toEqual({ ...identity, type: "fence_drained", epoch: 5 });
  const event = { preventDefault: vi.fn() };
  f.guest.emit("before-mouse-event", event, { type: "mouseDown" });
  expect(event.preventDefault).toHaveBeenCalledOnce();
  expect(f.frames).toHaveLength(0);
  f.receive({ ...identity, type: "reload_tainted_guest" });
  expect(f.guest.reloadIgnoringCache).toHaveBeenCalledOnce();
  for (const type of ["pointer", "turn"]) {
    f.receive({ ...identity, type, params: { x: 17 }, active: true });
    expect(f.product.send).toHaveBeenLastCalledWith("browser:" + type, {
      tab_id: grant.tab_id,
      params: { x: 17 },
      active: true,
    });
  }
  f.guest.emit("devtools-opened");
  expect(await f.next()).toEqual({ ...identity, type: "devtools", open: true });
  expect(f.product.send).toHaveBeenLastCalledWith("browser:devtools", {
    tab_id: grant.tab_id,
    open: true,
  });
  f.receive(open);
  expect(f.guest.close).not.toHaveBeenCalled();
  f.receive({ ...open, driver_gen: 4 });
  expect(await f.next()).toEqual({ ...identity, type: "detached", reason: "closed" });
  expect(f.product.send).toHaveBeenLastCalledWith("browser:open_tab", {
    tab_id: grant.tab_id,
    product_wc_id: 7,
    driver_gen: 4,
  });
  expect(f.guest.close).toHaveBeenCalledOnce();
  expect(f.relay.guestForWindow(f.browserWindow, grant.tab_id)).toBeUndefined();
});

it("checks the navigation reply's operation, tab, generation, policy and explicit allow decision", async () => {
  const f = await attached();
  const request = { url: site, webContentsId: f.guest.id, resourceType: "mainFrame" };
  expect(await f.intercept(request)).toBe(true);
  f.receive(policy);
  for (const mismatch of [
    { type: "authorize_tab_res" },
    { tab_id: "other" },
    { driver_gen: 4 },
    { policy_version: 2 },
    { allow: false },
    {},
  ]) {
    const cancelled = f.intercept(request);
    const sent = await f.next();
    expect(sent).toMatchObject({
      ...identity,
      type: "nav_guard_req",
      url: site,
      resource_type: "mainFrame",
      top_level: true,
      policy_version: 1,
    });
    f.receive({ ...sent, type: "nav_guard_res", allow: true, ...mismatch });
    expect(await cancelled).toBe(Object.keys(mismatch).length !== 0);
  }
  const pending = f.intercept(request);
  const sent = await f.next();
  f.receive({ ...policy, policy_version: 2 });
  f.receive({ ...sent, type: "nav_guard_res", allow: true });
  expect(await pending).toBe(true);
});

it("forwards permitted popups and denies a permission dialog if its window closes", async () => {
  const f = await attached();
  expect(f.popup(site)).toEqual({ action: "deny" });
  expect(f.product.send).toHaveBeenLastCalledWith("browser:popup", {
    tab_id: grant.tab_id,
    url: site,
  });
  const answer = vi.mocked(dialog.showMessageBox);
  answer.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
  expect(await f.request("media")).toBe(false);
  expect(answer).toHaveBeenLastCalledWith(
    f.browserWindow,
    expect.objectContaining({
      message: `Allow ${site} to use your camera and microphone?`,
      defaultId: 0,
      cancelId: 0,
    })
  );
  answer.mockResolvedValueOnce({ response: 1, checkboxChecked: false });
  expect(await f.request("media")).toBe(true);
  answer.mockResolvedValueOnce({ response: 1, checkboxChecked: false });
  const pending = f.request("clipboard-read");
  f.window.isDestroyed.mockReturnValue(true);
  expect(await pending).toBe(false);
  f.product.send.mockClear();
  f.popup(site);
  f.receive({ ...identity, type: "pointer" });
  expect(f.product.send).not.toHaveBeenCalled();
});

it("asks macOS for a device after the operator, and names the setting that blocks it", async () => {
  const f = await attached();
  const platform = Object.getOwnPropertyDescriptor(process, "platform")!;
  Object.defineProperty(process, "platform", { ...platform, value: "darwin" });
  const message = vi.mocked(dialog.showMessageBox).mockReset();
  const system = vi.mocked(systemPreferences.askForMediaAccess).mockReset();
  onTestFinished(() => {
    Object.defineProperty(process, "platform", platform);
    message.mockReset();
    system.mockReset().mockResolvedValue(true);
  });
  message.mockResolvedValue({ response: 1, checkboxChecked: false });
  system.mockResolvedValueOnce(true).mockResolvedValueOnce(false).mockResolvedValue(true);
  const call = { mediaTypes: ["audio", "video"] };
  expect(await f.request("media", call)).toBe(false);
  expect(system.mock.calls).toEqual([["microphone"], ["camera"]]);
  expect(message).toHaveBeenCalledTimes(2);
  expect(message).toHaveBeenLastCalledWith(
    f.browserWindow,
    expect.objectContaining({
      message: "macOS does not let CompozyOS use the camera",
      detail: expect.stringContaining("Privacy & Security > Camera"),
    })
  );
  // The refusal stored nothing, so the next request asks the operator again.
  expect(await f.request("media", call)).toBe(true);
  expect(message).toHaveBeenCalledTimes(3);
});

it("shows the client certificates to the operator, and sends none after a refusal", async () => {
  const f = await attached();
  const message = vi.mocked(dialog.showMessageBox).mockReset();
  onTestFinished(() => {
    message.mockReset();
  });
  const certificates = [certificateOf("1", "work.invalid"), certificateOf("2", "home.invalid")];
  const select = () => {
    const { promise, resolve } = Promise.withResolvers<unknown>();
    const event = { preventDefault: vi.fn() };
    f.guest.emit("select-client-certificate", event, "a.invalid:443", certificates, resolve);
    return promise;
  };
  message.mockResolvedValueOnce({ response: 2, checkboxChecked: false });
  expect(await select()).toBe(certificates[1]);
  expect(message).toHaveBeenCalledExactlyOnceWith(
    f.browserWindow,
    expect.objectContaining({
      buttons: [
        "Deny",
        expect.stringContaining("work.invalid"),
        expect.stringContaining("home.invalid"),
      ],
      defaultId: 0,
      cancelId: 0,
    })
  );
  message.mockResolvedValueOnce({ response: 0, checkboxChecked: false });
  expect(await select()).toBeUndefined();
  f.window.isVisible.mockReturnValue(false);
  expect(await select()).toBeUndefined();
  expect(message).toHaveBeenCalledTimes(2);
});

// UT-034, the desktop part.
describe("cause of a page effect", () => {
  const all: DesktopCapability[] = ["page_open", "gesture", "dependent_window", "audio_state"];
  async function page(capabilities = all) {
    const f = await attached(capabilities);
    const frame = { id: "main", loaderId: "first" };
    f.guest.debugger.emit("message", {}, "Page.frameNavigated", { frame });
    expect(await f.next()).toMatchObject({ type: "cdp_event" });
    f.receive({ ...identity, type: "fence_drain", epoch: 2, active: false, human: true });
    expect(await f.next()).toMatchObject({ type: "fence_drained" });
    f.product.send.mockClear();
    const event = { preventDefault: vi.fn() };
    return {
      ...f,
      click: (mouse: object = {}) =>
        f.guest.emit("before-mouse-event", event, { type: "mouseDown", ...mouse }),
      key: (key: object) => f.guest.emit("before-input-event", event, { type: "keyDown", ...key }),
    };
  }
  const opened = { ...identity, type: "page_open", document: "first", url: site };

  it("opens one page for a press, in front or behind as the press asks", async () => {
    const f = await page();
    f.click();
    const front = await f.next();
    expect(front).toEqual({
      ...identity,
      type: "gesture",
      gesture_id: expect.any(String),
      document: "first",
      foreground: true,
    });
    f.popup(site, { disposition: "foreground-tab" });
    const { gesture_id } = front;
    expect(await f.next()).toEqual({ ...opened, cause: "operator", gesture_id, foreground: true });
    f.popup(site, { disposition: "foreground-tab" });
    expect(await f.next()).toEqual({ ...opened, cause: "unknown", foreground: true });

    // The shell or the page has the keyboard, and the mouse event does not carry the key.
    for (const { button, source, key } of [
      { button: "middle", source: f.guest, key: "Shift" },
      { button: "left", source: f.guest, key: "Meta" },
      { button: "left", source: f.product, key: "Control" },
    ]) {
      const press = (type: string) => source.emit("before-input-event", {}, { type, key });
      press("keyDown");
      f.click({ button });
      press("keyUp");
      const behind = await f.next();
      expect(behind).toMatchObject({ type: "gesture", foreground: false });
      expect(behind.gesture_id).not.toBe(gesture_id);
    }
    f.popup(site, { disposition: "background-tab" });
    expect(await f.next()).toMatchObject({ cause: "operator", foreground: false });
    // Another app gets the release of a key that the operator holds during the change.
    f.product.emit("before-input-event", {}, { type: "keyDown", key: "Meta" });
    f.window.emit("blur");
    f.click();
    expect(await f.next()).toMatchObject({ type: "gesture", foreground: true });
    // The daemon ends the relay after an address that is too long.
    f.popup(site + "/" + "a".repeat(8192));
    expect(f.frames).toHaveLength(0);
    expect(f.product.send).not.toHaveBeenCalled();
  });

  it("takes no cause from a held key, an old press or an earlier document", async () => {
    const f = await page();
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });
    f.key({ key: "Shift" });
    f.key({ key: "Enter", isAutoRepeat: true });
    f.popup(site);
    expect(await f.next()).toMatchObject({ type: "page_open", cause: "unknown" });

    f.key({ key: "Enter" });
    expect(await f.next()).toMatchObject({ type: "gesture" });
    vi.advanceTimersByTime(5000);
    f.popup(site);
    expect(await f.next()).toMatchObject({ type: "page_open", cause: "unknown" });

    f.click();
    expect(await f.next()).toMatchObject({ type: "gesture" });
    const frame = { id: "main", loaderId: "second" };
    f.guest.debugger.emit("message", {}, "Page.frameNavigated", { frame });
    expect(await f.next()).toMatchObject({ type: "cdp_event" });
    f.popup(site);
    expect(await f.next()).toMatchObject({ document: "second", cause: "unknown" });
  });

  it("gives a page to the agent when both the operator and the agent acted", async () => {
    const f = await page();
    f.click();
    expect(await f.next()).toMatchObject({ type: "gesture" });
    f.receive({ ...identity, type: "fence_drain", epoch: 3, active: true });
    expect(await f.next()).toMatchObject({ type: "fence_drained" });
    const call = {
      ...identity,
      type: "cdp_call",
      method: "Input.dispatchMouseEvent",
      params: { type: "mouseMoved" },
    };
    f.receive({ ...call, expected_epoch: 3, request_id: "r" });
    expect(await f.next()).toMatchObject({ type: "cdp_reply" });
    f.popup(site);
    expect(await f.next()).toEqual({ ...opened, cause: "agent", foreground: true });
    expect(f.popup(site, { disposition: "new-window" })).toEqual({ action: "deny" });
  });

  it("counts the windows of a page and gives their pages the press in the window", async () => {
    const f = await page();
    const popup = { disposition: "new-window" };
    expect(f.popup(site, popup)).toEqual({ action: "deny" });
    expect(await f.next()).toEqual({ ...opened, cause: "unknown", foreground: false });
    // A form has no address that can open again.
    expect(f.popup(site, { ...popup, postBody: {} })).toEqual({ action: "deny" });
    expect(f.frames).toHaveLength(0);

    f.click();
    expect(await f.next()).toMatchObject({ type: "gesture" });
    expect(f.popup(site, popup)).toMatchObject({ action: "allow" });
    const { child, press, popup: childPopup } = f.childWindow();
    const count = { ...identity, type: "dependent_window", document: "first" };
    expect(await f.next()).toEqual({ ...count, count: 1 });
    press();
    const { gesture_id } = await f.next();
    expect(childPopup(site)).toEqual({ action: "deny" });
    expect(await f.next()).toMatchObject({ type: "page_open", cause: "operator", gesture_id });
    expect(childPopup(site, popup)).toEqual({ action: "deny" });
    child.emit("closed");
    expect(await f.next()).toEqual({ ...count, count: 0 });
    expect(f.frames).toHaveLength(0);
  });

  it("reports the sound of a page and mutes it", async () => {
    const f = await page();
    f.guest.emit("audio-state-changed", { audible: true });
    expect(await f.next()).toEqual({ ...identity, type: "audible", audible: true });
    f.receive({ ...identity, type: "set_muted", muted: true });
    f.receive({ ...identity, type: "set_muted", muted: false });
    expect(f.guest.setAudioMuted.mock.calls).toEqual([[true], [false]]);
  });

  it("sends nothing new to a daemon that does not know the messages", async () => {
    const f = await page([]);
    f.click();
    f.guest.emit("audio-state-changed", { audible: true });
    f.popup(site);
    expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:popup", {
      tab_id: grant.tab_id,
      url: site,
    });
    expect(f.popup(site, { disposition: "new-window" })).toMatchObject({ action: "allow" });
    f.childWindow().press();
    expect(f.frames).toHaveLength(0);
  });
});

it.each(["release", "destroyed", "crash"])("retires a guest once on %s", async reason => {
  const f = await attached();
  f.product.send.mockClear();
  if (reason === "release") f.receive({ ...identity, type: "release" });
  if (reason === "destroyed") f.guest.close();
  if (reason === "crash") f.guest.emit("render-process-gone");
  expect(await f.next()).toEqual({
    ...identity,
    type: "detached",
    reason: reason === "release" ? "closed" : "crashed",
  });
  expect(f.guest.close).toHaveBeenCalledOnce();
  expect(f.relay.guestForWindow(f.browserWindow, grant.tab_id)).toBeUndefined();
  if (reason === "crash") {
    expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:crash", {
      tab_id: grant.tab_id,
      exhausted: false,
      delay: 250,
    });
  } else if (reason === "release") {
    expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:release", {
      tab_id: grant.tab_id,
    });
  } else {
    expect(f.product.send).not.toHaveBeenCalled();
  }
});

it("closes live guests before acknowledging a partition purge", async () => {
  const f = await attached();
  f.receive(purge);
  expect(await f.next()).toEqual({ ...identity, type: "detached", reason: "closed" });
  expect(await f.next()).toEqual({ type: "purge_ack", purge_id: "clear", ok: true });
  expect(f.guest.close).toHaveBeenCalledOnce();
  expect(f.partition.closeAllConnections).toHaveBeenCalledOnce();
});

it("shares a pending purge and ignores its delayed retry after a guest reopens", async () => {
  const f = fixture();
  const ack = { type: "purge_ack", purge_id: "clear", ok: true };
  f.receive(purge);
  f.receive(purge);
  expect(await f.next()).toEqual(ack);
  expect(await f.next()).toEqual(ack);
  expect(f.partition.clearStorageData).toHaveBeenCalledOnce();

  f.receive(open);
  const approved = await f.authorize();
  expect(f.relay.attach(f.browserWindow, f.contents, approved)).toBe(true);
  expect(await f.next()).toMatchObject({ type: "attached" });
  f.receive(purge);
  expect(await f.next()).toEqual(ack);
  const replacement = fixture();
  vi.mocked(session.fromPartition).mockReturnValue(f.session);
  replacement.receive(purge);
  expect(await replacement.next()).toEqual(ack);
  expect(f.guest.close).not.toHaveBeenCalled();
  expect(f.partition.clearStorageData).toHaveBeenCalledOnce();
  expect(f.relay.guestForWindow(f.browserWindow, grant.tab_id)).toBe(f.contents);
});

it("retires guests from the previous relay before clearing a shared session", async () => {
  const previous = await attached();
  const replacement = fixture();
  vi.mocked(session.fromPartition).mockReturnValue(previous.session);
  replacement.receive(purge);
  expect(await previous.next()).toMatchObject({ type: "detached", reason: "closed" });
  expect(await replacement.next()).toEqual({ type: "purge_ack", purge_id: "clear", ok: true });
  expect(previous.guest.close).toHaveBeenCalledOnce();
  expect(previous.partition.clearStorageData).toHaveBeenCalledOnce();
});

it("revokes unused grants and blocks authorization until a failed purge succeeds", async () => {
  const f = fixture();
  const approved = await f.authorize();
  f.partition.clearCache.mockRejectedValueOnce(new Error("busy"));
  f.receive(purge);
  expect(f.relay.permits(approved)).toBe(false);
  expect(await f.next()).toEqual({ type: "purge_ack", purge_id: "clear", ok: false });
  await expect(f.authorize()).rejects.toThrow("Browser attach denied");
  f.receive(purge);
  expect(await f.next()).toMatchObject({ type: "purge_ack", ok: true });
  expect(f.relay.permits(await f.authorize())).toBe(true);
});

it("never acknowledges a timed out guest close as a successful purge", async () => {
  const f = await attached();
  vi.useFakeTimers();
  try {
    f.guest.close.mockImplementation(() => {});
    f.receive(purge);
    expect(await f.next()).toMatchObject({ type: "detached" });
    await vi.advanceTimersByTimeAsync(5000);
    expect(await f.next()).toEqual({ type: "purge_ack", purge_id: "clear", ok: false });
    expect(f.partition.clearStorageData).not.toHaveBeenCalled();
  } finally {
    vi.useRealTimers();
  }
});

it("ignores unrelated replies and discards late replies after the authorization deadline", async () => {
  const f = fixture();
  vi.useFakeTimers();
  try {
    const pending = f.relay.authorize(grant.tab_id, grant.product_wc_id);
    const request = await f.next();
    f.receive({ type: "authorize_tab_res" });
    f.receive({ type: "authorize_tab_res", request_id: "unknown" });
    const timedOut = expect(pending).rejects.toThrow("Browser relay timeout");
    await vi.advanceTimersByTimeAsync(30000);
    await timedOut;
    f.receive({ ...request, ...grant, type: "authorize_tab_res" });
    expect(f.relay.permits(await f.authorize())).toBe(true);
  } finally {
    vi.useRealTimers();
  }
});

it.each(["end", "error", "close", "malformed"])(
  "rejects pending authorizations on %s",
  async reason => {
    const f = fixture();
    const pending = f.relay.authorize(grant.tab_id, grant.product_wc_id);
    if (reason === "malformed") f.stream.emit("data", "invalid\n");
    else f.stream.emit(reason);
    await expect(pending).rejects.toThrow("disconnected");
    await expect(f.relay.authorize(grant.tab_id, grant.product_wc_id)).rejects.toThrow(
      "disconnected"
    );
    expect(f.stream.destroyed).toBe(true);
  }
);

it("accepts a split open frame and multiple lines without disclosing private fields", () => {
  const f = fixture();
  const line = JSON.stringify({ ...open, attach_nonce: "private" });
  f.stream.emit("data", line.slice(0, 10));
  expect(f.product.send).not.toHaveBeenCalled();
  f.stream.emit("data", line.slice(10) + "\n" + JSON.stringify(open) + "\n");
  expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:open_tab", {
    tab_id: grant.tab_id,
    driver_gen: grant.driver_gen,
    product_wc_id: grant.product_wc_id,
  });
});

it("disconnects on outbound backpressure without enqueuing an authorization", async () => {
  const f = fixture();
  Object.defineProperty(f.stream, "writableLength", { value: 64 * 1024 * 1024 });
  await expect(f.relay.authorize(grant.tab_id, grant.product_wc_id)).rejects.toThrow(
    "disconnected"
  );
  expect(f.stream.destroyed).toBe(true);
  expect(f.frames).toEqual([]);
});

it("keeps a different partition's guest active during a purge", async () => {
  const f = await attached();
  const other = electronFixture();
  vi.mocked(session.fromPartition).mockReturnValueOnce(other.session);
  f.receive({
    type: "pending_partition_purges",
    purges: [
      {
        partition: "incognito-fedcba9876543210",
        purge_id: "other",
      },
    ],
  });
  expect(await f.next()).toEqual({ type: "purge_ack", purge_id: "other", ok: true });
  expect(other.partition.clearStorageData).toHaveBeenCalledOnce();
  expect(f.guest.close).not.toHaveBeenCalled();
  expect(f.partition.clearStorageData).not.toHaveBeenCalled();
  expect(f.relay.guestForWindow(f.browserWindow, grant.tab_id)).toBe(f.contents);
});

it("reports transport loss once and never requests a runtime change", async () => {
  const f = await attached();
  f.product.send.mockClear();
  f.stream.emit("end");
  f.stream.emit("close");
  expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:disconnected", {
    tab_id: grant.tab_id,
  });
  expect(f.guest.close).toHaveBeenCalledOnce();
  expect(f.frames).toEqual([]);
});

it.each(["l", "r", "f", "[", "]", "=", "+", "-", "0", "w"])(
  "forwards the focused guest shortcut %s once without taking control",
  async key => {
    const f = await attached();
    f.product.send.mockClear();
    const event = { preventDefault: vi.fn() };
    const input = { key, type: "keyDown", meta: true, shift: key === "+" };
    f.guest.emit("before-input-event", event, { ...input, key: "Meta" });
    f.guest.emit("before-input-event", event, input);
    f.guest.emit("before-input-event", event, { ...input, type: "keyUp" });
    expect(event.preventDefault).toHaveBeenCalledTimes(2);
    expect(f.product.send).toHaveBeenCalledExactlyOnceWith("browser:shortcut", {
      tab_id: grant.tab_id,
      key,
      meta: true,
    });
    f.guest.isFocused.mockReturnValue(false);
    f.guest.emit("before-input-event", event, input);
    expect(f.product.send).toHaveBeenCalledOnce();
    f.receive({ ...identity, type: "release" });
    expect(await f.next()).toMatchObject({ type: "detached", reason: "closed" });
  }
);

it("reports operator input only to a daemon that declared input_activity", async () => {
  const current = await attached(["input_activity"]);
  current.receive({ ...identity, type: "prepare_unload", request_id: "unload" });
  expect(await current.next()).toEqual({
    ...identity,
    type: "input_activity",
    request_id: "unload",
    epoch: 1,
    document: "",
    typed: false,
  });
  current.receive({ ...identity, driver_gen: 2, type: "prepare_unload", request_id: "stale" });
  expect(current.frames).toEqual([]);

  const older = await attached();
  older.guest.emit("before-mouse-event", { preventDefault: vi.fn() }, { type: "mouseMove" });
  older.receive({ ...identity, type: "prepare_unload", request_id: "unload" });
  expect(older.frames).toEqual([]);
});

// UT-037 and UT-040.
describe("the owner of page prompts", () => {
  const opening = "Page.javascriptDialogOpening";
  const closed = "Page.javascriptDialogClosed";
  const event = (method: string, params: object) => ({
    ...identity,
    type: "cdp_event",
    method,
    params,
  });
  const reply = (request_id: string, result: object) => ({
    ...identity,
    type: "cdp_reply",
    request_id,
    result,
  });

  async function prompts(capabilities: DesktopCapability[] = ["page_dialogs"]) {
    const box = vi.fn();
    const f = await attached(capabilities, ({ guest }) => guest.on("-run-dialog", box));
    const report = (method: string, params: object) =>
      f.guest.debugger.emit("message", {}, method, params);
    const call = (
      request_id: string,
      method: string,
      params: object | null = {},
      expected_epoch = 1
    ) =>
      f.receive({
        ...identity,
        type: "cdp_call",
        request_id,
        method,
        params,
        expected_epoch,
      });
    return {
      ...f,
      box,
      report,
      call,
      answer: (accept: boolean) => call("answer", "Page.handleJavaScriptDialog", { accept }),
      /** The page tries to unload. Chromium takes the answer at once. */
      leaves() {
        const attempt = { preventDefault: vi.fn() };
        report(opening, { type: "beforeunload", message: "" });
        f.guest.emit("will-prevent-unload", attempt);
        const left = attempt.preventDefault.mock.calls.length > 0;
        report(closed, { result: left, userInput: "" });
        return left;
      },
      operatorTurn: () => f.receive({ ...identity, type: "turn", active: false, human: true }),
      click: () =>
        f.guest.emit("before-mouse-event", { preventDefault: vi.fn() }, { type: "mouseDown" }),
    };
  }
  const question = event(opening, { type: "beforeunload", message: "" });

  it("shows one prompt for a dialog and cancels it once with the relay", async () => {
    const f = await prompts();
    const decide = vi.fn();
    f.report(opening, { type: "confirm", message: "Delete?" });
    f.guest.emit("-run-dialog", { dialogType: "confirm" }, decide);
    expect(await f.next()).toEqual(event(opening, { type: "confirm", message: "Delete?" }));
    expect(f.box).not.toHaveBeenCalled();
    f.answer(true);
    expect(await f.next()).toEqual(reply("answer", {}));
    expect(f.guest.debugger.sendCommand).toHaveBeenLastCalledWith(
      "Page.handleJavaScriptDialog",
      { accept: true },
      undefined
    );
    f.report(closed, { result: true, userInput: "" });
    f.report(opening, { type: "alert", message: "Saved" });
    f.guest.emit("-run-dialog", { dialogType: "alert" }, decide);
    f.relay.close();
    f.relay.close();
    expect(decide).toHaveBeenCalledExactlyOnceWith(false, "");
  });

  it("leaves the message boxes to Electron with an older daemon", async () => {
    const f = await prompts([]);
    f.report(opening, { type: "alert", message: "Saved" });
    f.guest.emit("-run-dialog", { dialogType: "alert" }, vi.fn());
    expect(f.box).toHaveBeenCalledOnce();
    expect(await f.next()).toEqual(event(opening, { type: "alert", message: "Saved" }));
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
  });

  it.each([
    ["Page.navigate", { url: site + "/next" }],
    ["Page.navigateToHistoryEntry", { entryId: 2 }],
  ])("repeats %s one time after Leave", async (method, params) => {
    const f = await prompts();
    f.call("operation", method, params);
    expect(await f.next()).toEqual(reply("operation", {}));
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
    f.guest.debugger.sendCommand.mockClear();
    f.answer(true);
    expect(await f.next()).toEqual(event(closed, { result: true, userInput: "" }));
    expect(await f.next()).toEqual(reply("answer", { leave: "continued" }));
    expect(f.guest.debugger.sendCommand).toHaveBeenCalledExactlyOnceWith(method, params, undefined);
    expect(f.leaves()).toBe(true);
    expect(f.frames).toEqual([]);
    expect(f.leaves()).toBe(false);
  });

  // Chromium reloads the CompozyOS window for `Page.reload` of a webview.
  // The daemon sends null parameters for a command without parameters.
  it("reloads only the page, and one more time after Leave", async () => {
    const f = await prompts();
    f.guest.debugger.sendCommand.mockClear();
    f.call("operation", "Page.reload", null);
    expect(await f.next()).toEqual(reply("operation", {}));
    expect(f.guest.reload).toHaveBeenCalledOnce();
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
    f.answer(true);
    expect(await f.next()).toEqual(event(closed, { result: true, userInput: "" }));
    expect(await f.next()).toEqual(reply("answer", { leave: "continued" }));
    expect(f.guest.reload).toHaveBeenCalledTimes(2);
    expect(f.leaves()).toBe(true);
    f.call("fresh", "Page.reload", { ignoreCache: true });
    expect(await f.next()).toEqual(reply("fresh", {}));
    expect(f.guest.reloadIgnoringCache).toHaveBeenCalledOnce();
    expect(f.guest.reload).toHaveBeenCalledTimes(2);
    expect(f.guest.debugger.sendCommand).not.toHaveBeenCalled();
  });

  it.each([
    { methods: ["POST"], again: "address" },
    // The server redirects the form to a page.
    { methods: ["POST", "GET"], again: "reload" },
  ])("never sends a form again on a reload after $methods", async ({ methods, again }) => {
    const f = await prompts();
    for (const method of methods) {
      const sent = { type: "Document", loaderId: "saved", request: { method } };
      f.report("Network.requestWillBeSent", sent);
      await f.next();
    }
    f.report("Page.frameNavigated", { frame: { id: "main", loaderId: "saved", url: site } });
    await f.next();
    f.guest.debugger.sendCommand.mockClear();
    f.call("operation", "Page.reload", null);
    expect(await f.next()).toEqual(reply("operation", {}));
    const address = [["Page.navigate", { url: site + "/home" }]];
    expect(f.guest.debugger.sendCommand.mock.calls).toEqual(again === "address" ? address : []);
    expect(f.guest.reload).toHaveBeenCalledTimes(again === "reload" ? 1 : 0);
  });

  it("keeps the page after Stay and does not repeat the operation", async () => {
    const f = await prompts();
    f.call("operation", "Page.reload", null);
    await f.next();
    f.leaves();
    await f.next();
    f.guest.debugger.sendCommand.mockClear();
    f.guest.reload.mockClear();
    f.answer(false);
    expect(await f.next()).toEqual(event(closed, { result: false, userInput: "" }));
    expect(await f.next()).toEqual(reply("answer", {}));
    expect(f.guest.debugger.sendCommand).not.toHaveBeenCalled();
    expect(f.guest.reload).not.toHaveBeenCalled();
  });

  /** The operator closes the tab. */
  async function closing() {
    const f = await prompts();
    f.guest.debugger.sendCommand.mockClear();
    f.receive({ ...identity, type: "close_page" });
    const empty = ["Page.navigate", { url: "about:blank" }];
    expect(f.guest.debugger.sendCommand.mock.calls).toEqual([empty]);
    return {
      ...f,
      empty,
      /** Chromium shows the empty page. */
      commit() {
        f.report("Page.frameStartedLoading", { frameId: "main" });
        f.report("Page.frameNavigated", {
          frame: { id: "main", loaderId: "empty", url: "about:blank" },
        });
      },
    };
  }
  const detached = { ...identity, type: "detached", reason: "closed" };

  it("closes a page that does not ask, and hides the empty page from the daemon", async () => {
    const f = await closing();
    f.report("Page.frameNavigated", {
      frame: { id: "ad", parentId: "main", loaderId: "ad", url: "about:blank" },
    });
    f.commit();
    expect(await f.next()).toMatchObject({ params: { frame: { id: "ad" } } });
    expect(await f.next()).toEqual(detached);
    expect(f.frames).toEqual([]);
    expect(f.guest.close).toHaveBeenCalledOnce();
  });

  it.each([true, false])(
    "closes DevTools before a close, and asks if CDP is back: %s",
    async back => {
      const f = await prompts();
      f.guest.emit("devtools-opened");
      const devTools = (shown: boolean) => ({ ...identity, type: "devtools", open: shown });
      expect(await f.next()).toEqual(devTools(true));
      f.guest.closeDevTools.mockImplementation(() => void f.guest.emit("devtools-closed"));
      const leaving = Promise.withResolvers<void>();
      f.guest.debugger.sendCommand.mockImplementation(async method => {
        if (!back) throw new Error("The debugger is not available.");
        if (method === "Page.navigate") leaving.resolve();
        return {};
      });
      f.receive({ ...identity, type: "close_page" });
      expect(await f.next()).toEqual(devTools(!back));
      if (!back) {
        expect(await f.next()).toEqual(detached);
        return;
      }
      await leaving.promise;
      expect(f.leaves()).toBe(false);
      expect(await f.next()).toEqual(question);
      expect(f.guest.close).not.toHaveBeenCalled();
    }
  );

  it.each([true, false])(
    "closes DevTools for the daemon and keeps the page, if CDP is back: %s",
    async back => {
      const f = await prompts();
      f.guest.emit("devtools-opened");
      expect(await f.next()).toMatchObject({ type: "devtools", open: true });
      f.guest.closeDevTools.mockImplementation(() => void f.guest.emit("devtools-closed"));
      f.guest.debugger.sendCommand.mockClear();
      f.guest.debugger.sendCommand.mockImplementation(async () => {
        if (!back) throw new Error("The debugger is not available.");
        return {};
      });
      f.receive({ ...identity, type: "close_devtools" });
      expect(await f.next()).toEqual({ ...identity, type: "devtools", open: !back });
      // The question before the close comes later, with `close_page`.
      const methods = f.guest.debugger.sendCommand.mock.calls.map(([method]) => method);
      expect(methods).not.toContain("Page.navigate");
      expect(f.guest.close).not.toHaveBeenCalled();
      expect(f.frames).toEqual([]);
    }
  );

  it("keeps the tab usable after Stay in a close, and asks again", async () => {
    const f = await closing();
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
    f.answer(false);
    expect(await f.next()).toEqual(event(closed, { result: false, userInput: "" }));
    expect(await f.next()).toEqual(reply("answer", {}));
    expect(f.guest.debugger.sendCommand.mock.calls).toEqual([f.empty]);
    // The page can still open an empty page itself.
    f.commit();
    expect(await f.next()).toMatchObject({ method: "Page.frameStartedLoading" });
    expect(await f.next()).toMatchObject({ method: "Page.frameNavigated" });
    expect(f.guest.close).not.toHaveBeenCalled();
    f.receive({ ...identity, type: "close_page" });
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
  });

  it("closes the tab one time after Leave", async () => {
    const f = await closing();
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
    f.answer(true);
    expect(await f.next()).toEqual(event(closed, { result: true, userInput: "" }));
    expect(await f.next()).toEqual(reply("answer", { leave: "continued" }));
    expect(f.guest.debugger.sendCommand.mock.calls).toEqual([f.empty, f.empty]);
    expect(f.leaves()).toBe(true);
    f.commit();
    expect(await f.next()).toEqual(detached);
    expect(f.frames).toEqual([]);
  });

  it("closes a page without a question after a release while DevTools does not close", async () => {
    const f = await prompts();
    f.guest.emit("devtools-opened");
    expect(await f.next()).toMatchObject({ type: "devtools", open: true });
    f.guest.debugger.attach.mockClear();
    f.receive({ ...identity, type: "close_page" });
    expect(f.guest.closeDevTools).toHaveBeenCalledOnce();
    expect(f.guest.close).not.toHaveBeenCalled();
    f.receive({ ...identity, type: "release" });
    expect(await f.next()).toEqual(detached);
    // DevTools can close late. The close that waited for it must not use the page again.
    f.guest.emit("devtools-closed");
    await new Promise<void>(resolve => setImmediate(resolve));
    expect(f.guest.debugger.attach).not.toHaveBeenCalled();
    expect(f.guest.debugger.sendCommand).not.toHaveBeenCalled();
    expect(f.guest.close).toHaveBeenCalledOnce();
    expect(f.frames).toEqual([]);
  });

  async function permittedPage() {
    const f = await prompts();
    f.operatorTurn();
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
    f.answer(true);
    expect(await f.next()).toMatchObject({ method: closed });
    expect(await f.next()).toEqual(reply("answer", { leave: "repeat_action" }));
    return f;
  }

  it("permits the next navigation of the page after a gesture of the same actor", async () => {
    const f = await permittedPage();
    // A timer of the page has no gesture.
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
    f.answer(false);
    f.click();
    expect(f.leaves()).toBe(true);
    f.click();
    expect(f.leaves()).toBe(false);
  });

  it.each([
    { next: "the same agent", epoch: 1, left: true },
    { next: "another agent", epoch: 2, left: false },
  ])("after Leave of an agent, $next leaves without a question: $left", async ({ epoch, left }) => {
    const f = await prompts();
    f.receive({ ...identity, type: "turn", active: true });
    expect(f.leaves()).toBe(false);
    expect(await f.next()).toEqual(question);
    f.answer(true);
    expect(await f.next()).toMatchObject({ method: closed });
    expect(await f.next()).toEqual(reply("answer", { leave: "repeat_action" }));
    if (epoch > 1) {
      f.receive({ ...identity, type: "fence_drain", epoch, active: true });
      expect(await f.next()).toMatchObject({ type: "fence_drained", epoch });
    }
    const press = { type: "mousePressed", button: "left", x: 1, y: 1 };
    f.call("press", "Input.dispatchMouseEvent", press, epoch);
    expect(await f.next()).toEqual(reply("press", {}));
    expect(f.leaves()).toBe(left);
    expect(f.frames).toEqual(left ? [] : [question]);
  });

  it.each(["30 seconds", "a new document"])("ends the permission after %s", async end => {
    vi.useFakeTimers({ toFake: ["Date"] });
    onTestFinished(() => void vi.useRealTimers());
    const f = await permittedPage();
    if (end === "30 seconds") vi.setSystemTime(Date.now() + 30_000);
    else f.report("Page.frameNavigated", { frame: { id: "main", loaderId: "next" } });
    f.click();
    expect(f.leaves()).toBe(false);
  });

  const challenge = { url: site + "/private" };
  const server = { isProxy: false, host: "a.invalid", port: 443, realm: "Orders" };

  /** The answer that Electron gets. Without arguments, it cancels the sign-in. */
  function decision() {
    const { promise: decided, resolve } = Promise.withResolvers<unknown[]>();
    return { decide: vi.fn((...given: unknown[]) => resolve(given)), decided };
  }

  it("asks the daemon for a sign-in and gives its answer to the page", async () => {
    const f = await prompts(["http_auth"]);
    const signIn = async (answer: object) => {
      const { decide, decided } = decision();
      const login = { preventDefault: vi.fn() };
      f.guest.emit("login", login, challenge, server, decide);
      expect(login.preventDefault).toHaveBeenCalledOnce();
      const request = await f.next();
      expect(request).toEqual({
        ...identity,
        type: "http_auth_req",
        request_id: expect.any(String),
        url: challenge.url,
        realm: "Orders",
        proxy: false,
      });
      f.receive({ ...identity, type: "http_auth_res", request_id: request.request_id, ...answer });
      return decided;
    };
    expect(await signIn({ accept: true, username: "ana", password: "secret" })).toEqual([
      "ana",
      "secret",
    ]);
    expect(await signIn({ accept: false })).toEqual([]);
    expect(await signIn({ accept: true, username: "ana", driver_gen: 9 })).toEqual([]);
  });

  it.each([
    ["the time limit", 5 * 60_000, () => {}],
    ["Stop", 0, (guest: EventEmitter) => guest.emit("did-stop-loading")],
    [
      "another navigation",
      0,
      (guest: EventEmitter) =>
        guest.emit("did-start-navigation", { url: site + "/next", isMainFrame: true }),
    ],
  ])("tells the daemon that a sign-in ended after %s, and asks again", async (_end, wait, act) => {
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    onTestFinished(() => void vi.useRealTimers());
    const f = await prompts(["http_auth"]);
    const signIn = async () => {
      const { decide, decided } = decision();
      f.guest.emit("did-start-navigation", { url: challenge.url + "#total", isMainFrame: true });
      f.guest.emit("login", { preventDefault: vi.fn() }, challenge, server, decide);
      const { request_id } = await f.next();
      return { decided, request_id };
    };
    const first = await signIn();
    await vi.advanceTimersByTimeAsync(wait);
    act(f.guest);
    expect(await first.decided).toEqual([]);
    expect(await f.next()).toEqual({
      ...identity,
      type: "http_auth_end",
      request_id: first.request_id,
    });
    const answer = { ...identity, type: "http_auth_res", accept: true, username: "ana" };
    const second = await signIn();
    f.receive({ ...answer, request_id: first.request_id });
    f.receive({ ...answer, request_id: second.request_id, username: "eva" });
    expect(await second.decided).toEqual(["eva", ""]);
    expect(f.frames).toEqual([]);
  });

  it("keeps the sign-in of a resource when the page stops loading", async () => {
    const f = await prompts(["http_auth"]);
    f.guest.emit("did-start-navigation", { url: site + "/home", isMainFrame: true });
    f.guest.emit("login", { preventDefault: vi.fn() }, challenge, server, vi.fn());
    expect(await f.next()).toMatchObject({ type: "http_auth_req" });
    f.guest.emit("did-stop-loading");
    expect(f.frames).toEqual([]);
  });

  it.each(["release", "lost relay"])("cancels a sign-in once after a %s", async end => {
    const f = await prompts(["http_auth"]);
    const { decide, decided } = decision();
    f.guest.emit("login", { preventDefault: vi.fn() }, challenge, server, decide);
    const { request_id } = await f.next();
    const late = { ...identity, type: "http_auth_res", request_id, accept: true, username: "ana" };
    if (end === "release") f.receive({ ...identity, type: "release" });
    else f.relay.close();
    expect(await decided).toEqual([]);
    f.receive(late);
    expect(decide).toHaveBeenCalledOnce();
    expect(f.frames).not.toContainEqual(expect.objectContaining({ type: "http_auth_end" }));
  });
});

// UT-061, the relay part.
it("ends the wait for the keyboard at once when the control changes", async () => {
  const f = await attached(["input_lease"]);
  f.product.emit("before-input-event", { preventDefault: vi.fn() }, { type: "keyDown", key: "a" });
  f.receive({ ...identity, type: "input_lease_req", request_id: "action", timeout_ms: 10_000 });
  f.receive({ ...identity, type: "fence_drain", epoch: 2, human: true });
  const answers = [await f.next(), await f.next()];
  expect(answers).toContainEqual({
    ...identity,
    type: "input_lease_res",
    request_id: "action",
    ok: false,
    reason: "cancelled",
  });
  expect(answers).toContainEqual({ ...identity, type: "fence_drained", epoch: 2 });
});

// UT-062.
it("sends no new message to a daemon without the new names", async () => {
  const f = await attached();
  const login = { preventDefault: vi.fn() };
  f.guest.emit("login", login, { url: site }, { realm: "Orders" }, vi.fn());
  expect(login.preventDefault).not.toHaveBeenCalled();
  f.receive({ ...identity, type: "input_lease_req", request_id: "action", timeout_ms: 1 });
  expect(f.frames).toEqual([]);
  f.receive(policy);
  for (const resourceType of ["mainFrame", "image", "image"]) {
    const cancelled = f.intercept({ url: site, webContentsId: f.guest.id, resourceType });
    const sent = await f.next();
    expect(sent).toMatchObject({ type: "nav_guard_req" });
    f.receive({ ...sent, type: "nav_guard_res", allow: true });
    expect(await cancelled).toBe(false);
  }
  expect(f.stream.destroyed).toBe(false);
});

// UT-042, the relay part.
it("asks for each resource until the daemon names the workspace of the tab", async () => {
  const f = await attached(["hook_workspaces"]);
  f.receive({ ...policy, hook_workspaces: [] });
  const load = (resourceType: string) =>
    f.intercept({ url: site, webContentsId: f.guest.id, resourceType });
  for (const resourceType of ["mainFrame", "image"]) {
    const cancelled = load(resourceType);
    f.receive({ ...(await f.next()), type: "nav_guard_res", allow: true });
    expect(await cancelled).toBe(false);
  }
  f.receive({ ...open, workspace_id: "shop" });
  expect(await load("image")).toBe(false);
  expect(f.frames).toEqual([]);
});

// UT-063
describe("a page with a saved position", () => {
  const entries = [
    { url: site + "/cart", title: "Cart" },
    { url: site + "/order", title: "Order" },
  ];
  const position = {
    entries: entries.map(entry => ({ ...entry, pageState: "form" })),
    index: 1,
    scroll_y: 800,
  };
  // Electron reports this for a navigation that another one replaces.
  const replaced = Object.assign(new Error("ERR_ABORTED"), { code: "ERR_ABORTED" });

  async function empty() {
    const load = Promise.withResolvers<void>();
    const steps: string[] = [];
    const prepare = ({ guest }: ReturnType<typeof fixture>) => {
      guest.navigationHistory.restore.mockReturnValue(load.promise);
      guest.debugger.sendCommand.mockImplementation(async method => ({ method }));
      guest.loadURL.mockImplementationOnce(async url => {
        steps.push(`load ${url}`);
        throw new Error("ERR_ABORTED");
      });
      guest.stop.mockImplementationOnce(() => void steps.push("stop"));
      guest.debugger.attach.mockImplementationOnce(() => void steps.push("debug"));
    };
    const f = await attached(["page_position"], prepare, { restores: true });
    f.guest.loadURL.mockClear();
    const call = (method: string) =>
      f.receive({ ...identity, type: "cdp_call", request_id: method, method, params: {} });
    const restore = (saved: object = position) =>
      f.receive({ ...identity, type: "restore_page", position: saved });
    return { ...f, call, load, restore, steps };
  }

  async function restored() {
    const f = await empty();
    f.restore();
    f.call("DOM.getDocument");
    return f;
  }
  const reply = (method: string, result: object = { method }) => ({
    ...identity,
    type: "cdp_reply",
    request_id: method,
    result,
  });

  // Chromium connects the debugger to an empty page only after a navigation ends.
  it("ends a navigation without a document before it attaches the debugger", async () => {
    const { steps } = await empty();
    expect(steps).toEqual(["load data:,", "stop", "debug"]);
    const { guest } = await attached(["page_position"]);
    expect(guest.loadURL).not.toHaveBeenCalled();
  });

  it("loads nothing before the daemon restored the cookies and enabled the events", async () => {
    const f = await empty();
    for (const method of ["Network.setCookies", "Page.enable"]) {
      f.call(method);
      expect(await f.next()).toEqual(reply(method));
    }
    expect(f.guest.navigationHistory.restore).not.toHaveBeenCalled();
    f.restore();
    expect(f.guest.navigationHistory.restore).toHaveBeenCalledOnce();
  });

  it("restores the address and the title only, and holds the commands until it has a document", async () => {
    const f = await restored();
    expect(f.guest.navigationHistory.restore).toHaveBeenCalledExactlyOnceWith({
      entries,
      index: 1,
    });
    expect(f.guest.debugger.sendCommand).not.toHaveBeenCalled();
    f.guest.emit("did-fail-provisional-load", {}, -105, "", site + "/frame", false);
    f.guest.emit("did-navigate");
    expect(await f.next()).toEqual(reply("DOM.getDocument"));
    expect(f.guest.loadURL).not.toHaveBeenCalled();
  });

  it("asks the server for the saved entry, and shows the daemon one navigation", async () => {
    const f = await empty();
    const message = (method: string, requestId: string) =>
      f.guest.debugger.emit("message", {}, method, { requestId }, "");
    f.guest.navigationHistory.restore.mockImplementationOnce(() => {
      message("Network.requestWillBeSent", "cached");
      return f.load.promise;
    });
    f.guest.reload.mockImplementationOnce(() => {
      message("Network.loadingFailed", "cached");
      message("Network.requestWillBeSent", "validated");
    });
    f.restore();
    expect(f.guest.reload).toHaveBeenCalledOnce();
    f.call("DOM.getDocument");
    f.load.reject(replaced);
    await expect(f.load.promise).rejects.toThrow("ERR_ABORTED");
    message("Network.loadingFailed", "validated");
    for (const method of ["Network.requestWillBeSent", "Network.loadingFailed"])
      expect(await f.next()).toMatchObject({ method, params: { requestId: "validated" } });
    expect(f.frames).toEqual([]);
    f.guest.emit("did-navigate");
    expect(await f.next()).toEqual(reply("DOM.getDocument"));
    expect(f.guest.loadURL).not.toHaveBeenCalled();
  });

  it("does not reload a saved entry that no server sent", async () => {
    const f = await empty();
    f.restore({ entries: [{ url: "about:blank", title: "" }], index: 0 });
    expect(f.guest.navigationHistory.restore).toHaveBeenCalledOnce();
    expect(f.guest.reload).not.toHaveBeenCalled();
  });

  it("restores the scroll position of the saved entry once", async () => {
    const f = await restored();
    const { executeJavaScript } = f.guest.mainFrame;
    f.guest.emit("did-navigate");
    expect(executeJavaScript).not.toHaveBeenCalled();
    f.guest.emit("dom-ready");
    f.guest.emit("dom-ready");
    // A redirect to a sign-in page keeps the top of that page.
    expect(executeJavaScript).toHaveBeenCalledExactlyOnceWith(
      `location.href === "${site}/order" && scrollTo({"left":0,"top":800,"behavior":"instant"})`
    );
  });

  it("stops the load of a server that does not answer", async () => {
    const f = await restored();
    f.call("Page.stopLoading");
    expect(await f.next()).toEqual(reply("Page.stopLoading"));
    expect(f.frames).toEqual([]);
    f.load.reject(replaced);
    f.guest.emit("did-stop-loading");
    expect(await f.next()).toEqual(reply("DOM.getDocument"));
  });

  // An import or a removal of logins can use this page for its whole browser profile.
  it.each(["Network.getAllCookies", "Network.setCookies", "Network.deleteCookies"])(
    "runs %s while the server does not answer",
    async method => {
      const f = await restored();
      f.call(method);
      expect(await f.next()).toEqual(reply(method));
      expect(f.frames).toEqual([]);
    }
  );

  it.each([
    { method: "Page.navigate", end: "did-navigate", blank: [] },
    { method: "Page.navigateToHistoryEntry", end: "did-navigate", blank: [] },
    // The app reloads the page without the debugger.
    { method: "Page.reload", end: "did-navigate", blank: [], result: {} },
    // For example, the new address is a download.
    { method: "Page.navigate", end: "did-stop-loading", blank: [["about:blank"]] },
  ])("lets $method replace the saved entry at once, until $end", async options => {
    const { method, end, blank, result } = options;
    const f = await restored();
    f.receive({
      ...identity,
      type: "cdp_call",
      request_id: method,
      method,
      params: {},
      expected_epoch: 1,
    });
    expect(await f.next()).toEqual(reply(method, result));
    f.load.reject(replaced);
    await expect(f.load.promise).rejects.toThrow("ERR_ABORTED");
    expect(f.guest.loadURL).not.toHaveBeenCalled();
    expect(f.frames).toEqual([]);
    f.guest.emit(end);
    expect(await f.next()).toEqual(reply("DOM.getDocument"));
    expect(f.guest.loadURL.mock.calls).toEqual(blank);
  });

  it.each([
    { entries: [], index: 0 },
    { entries: [{ url: site, title: "Home" }], index: 1 },
    { entries: [{ url: site }], index: 0 },
  ])("closes the empty page for a malformed position %j", async saved => {
    const f = await empty();
    f.restore(saved);
    expect(await f.next()).toMatchObject({ type: "detached", reason: "crashed" });
    expect(f.guest.navigationHistory.restore).not.toHaveBeenCalled();
  });

  it("shows the error page of an entry that does not load", async () => {
    const f = await restored();
    f.guest.emit("did-fail-provisional-load", {}, -102, "", entries[1]!.url, true);
    f.load.reject(new Error("ERR_CONNECTION_REFUSED"));
    expect(await f.next()).toEqual(reply("DOM.getDocument"));
    expect(f.guest.loadURL).not.toHaveBeenCalled();
  });

  it("opens a blank page for an entry without a document", async () => {
    const f = await restored();
    f.load.reject(replaced);
    await expect(f.load.promise).rejects.toThrow("ERR_ABORTED");
    expect(f.guest.loadURL).not.toHaveBeenCalled();
    f.guest.emit("did-stop-loading");
    expect(await f.next()).toEqual(reply("DOM.getDocument"));
    expect(f.guest.loadURL).toHaveBeenCalledExactlyOnceWith("about:blank");
  });

  it("opens a blank page when Electron refuses the saved history", async () => {
    const f = await restored();
    f.load.reject(new Error("Failed to restore navigation history"));
    expect(await f.next()).toEqual(reply("DOM.getDocument"));
    expect(f.guest.loadURL).toHaveBeenCalledExactlyOnceWith("about:blank");
  });

  it("sends no command after the page closes during the restore", async () => {
    const f = await restored();
    f.receive({ ...identity, type: "release" });
    f.load.reject(new Error("closed"));
    await expect(f.load.promise).rejects.toThrow("closed");
    expect(await f.next()).toMatchObject({ type: "detached" });
    expect(f.guest.debugger.sendCommand).not.toHaveBeenCalled();
    expect(f.guest.loadURL).not.toHaveBeenCalled();
  });
});

// UT-064, the relay part.
describe("trust of a certificate", () => {
  const code = "net::ERR_CERT_AUTHORITY_INVALID";

  async function refused(capabilities: DesktopCapability[] = ["certificate_trust"]) {
    const f = await attached(capabilities);
    const leave = () =>
      f.guest.emit("did-start-navigation", { isMainFrame: true, isSameDocument: false });
    const visit = (served = 0) => {
      leave();
      return new Promise<boolean>(resolve => {
        const certificate = certificateOf(rootCertificates[served]!);
        const event = { preventDefault: vi.fn() };
        f.guest.emit("certificate-error", event, site + "/", code, certificate, resolve, true);
      });
    };
    async function decide(error: Record<string, unknown>, change: Record<string, unknown> = {}) {
      const { request_id: challenge_id, origin, error_code, fingerprint } = error;
      f.receive({
        ...identity,
        type: "certificate_trust_req",
        request_id: "decision",
        challenge_id,
        origin,
        error_code,
        fingerprint,
        ...change,
      });
      return f.next();
    }
    return { ...f, leave, visit, decide };
  }
  const answer = (ok: boolean) => ({
    ...identity,
    type: "certificate_trust_res",
    request_id: "decision",
    ok,
  });

  it("reports the certificate and loads the site after the decision of the operator", async () => {
    vi.mocked(dialog.showMessageBox).mockClear();
    const f = await refused();
    expect(await f.visit()).toBe(false);
    const error = await f.next();
    expect(error).toMatchObject({
      ...identity,
      type: "certificate_error",
      request_id: expect.any(String),
      url: site + "/",
      origin: site,
      error_code: code,
      fingerprint: expect.stringMatching(/^.{95}$/),
    });
    for (const change of [
      { challenge_id: "other" },
      { challenge_id: undefined },
      { origin: "https://b.invalid" },
      { error_code: "net::ERR_CERT_DATE_INVALID" },
      { fingerprint: "00" },
    ])
      expect(await f.decide(error, change)).toEqual(answer(false));
    expect(await f.decide(error)).toEqual(answer(true));
    expect(await f.decide(error)).toEqual(answer(false));
    expect(await f.visit()).toBe(true);
    expect(f.frames).toEqual([]);
    expect(dialog.showMessageBox).not.toHaveBeenCalled();
  });

  it("refuses the decision for an earlier navigation", async () => {
    const f = await refused();
    expect(await f.visit()).toBe(false);
    const earlier = await f.next();
    expect(await f.visit()).toBe(false);
    const current = await f.next();
    expect(await f.decide(earlier)).toEqual(answer(false));
    expect(await f.decide(current)).toEqual(answer(true));
  });

  it("saves nothing when the server replaced the certificate before the decision", async () => {
    const f = await refused();
    expect(await f.visit()).toBe(false);
    const shown = await f.next();
    expect(await f.decide(shown)).toEqual(answer(true));
    expect(await f.visit(1)).toBe(false);
    const replaced = await f.next();
    expect(replaced).toMatchObject({ type: "certificate_error" });
    expect(replaced.fingerprint).not.toBe(shown.fingerprint);
    // The first certificate returns, and the operator did not accept it for this load.
    expect(await f.visit()).toBe(false);
    expect(await f.next()).toMatchObject({ fingerprint: shown.fingerprint });
  });

  it("uses a decision for the next navigation only", async () => {
    const f = await refused();
    expect(await f.visit()).toBe(false);
    expect(await f.decide(await f.next())).toEqual(answer(true));
    f.leave();
    expect(await f.visit()).toBe(false);
    expect(await f.next()).toMatchObject({ type: "certificate_error" });
  });

  it("asks in a message box with an older daemon", async () => {
    vi.mocked(dialog.showMessageBox)
      .mockClear()
      .mockResolvedValue({ response: 1, checkboxChecked: false });
    const f = await refused([]);
    expect(await f.visit()).toBe(true);
    expect(dialog.showMessageBox).toHaveBeenCalledOnce();
    expect(f.frames).toEqual([]);
  });
});
