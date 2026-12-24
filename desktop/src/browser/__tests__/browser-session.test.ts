import { mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { rootCertificates } from "node:tls";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import { BrowserSession, browserUserAgent, PartitionGrants, tlsKey } from "../browser-session";
import { GuestGestures } from "../guest-gestures";
import { NavigationGuard } from "../navigation";
import type { UntrustedCertificate } from "../page-certificates";
import { certificateOf, electronFixture, origin, policy, userAgent } from "./browser-fixture";

const a = "https://a.invalid";
const b = "https://b.invalid";

describe("partition decisions", () => {
  it("binds exceptions to origin, fingerprint and error and forgets them on purge", async () => {
    const root = mkdtempSync(join(tmpdir(), "guest-grants-"));
    try {
      const key = tlsKey(a, "first", "expired");
      const partition = "persist:browser-0123456789abcdef0123";
      const incognito = new PartitionGrants(root, "incognito-0123456789abcdef");
      expect(await incognito.request(key, async () => false)).toBe(false);
      expect(await incognito.request(key, async () => true)).toBe(true);
      expect(readdirSync(root)).toEqual([]);
      const grants = new PartitionGrants(root, partition);
      expect(grants.permits(key)).toBe(false);
      await grants.request(key, async () => true);
      const reopened = new PartitionGrants(root, partition);
      expect(reopened.permits(key)).toBe(true);
      expect(reopened.permits(tlsKey(a, "second", "expired"))).toBe(false);
      expect(reopened.permits(tlsKey(b, "first", "expired"))).toBe(false);
      expect(reopened.permits(tlsKey(a, "first", "invalid"))).toBe(false);
      const pending = reopened.request("pending", async () => true);
      reopened.clear();
      expect(await pending).toBe(false);
      expect(new PartitionGrants(root, partition).permits(key)).toBe(false);
    } finally {
      rmSync(root, { recursive: true, force: true });
    }
  });
});

describe("guest navigation", () => {
  it("keeps static blocks and required policy on disconnect and rejects stale replies", async () => {
    const guard = new NavigationGuard(["http://localhost:4190", "https://hosted.invalid"]);
    for (const url of [
      "javascript:void(0)",
      "data:text/plain,blocked",
      "file:///tmp",
      "http://127.1:4190",
      "ws://[::1]:4190",
      "blob:https://hosted.invalid/id",
    ]) {
      expect(guard.staticAllowed(url, true)).toBe(false);
    }
    const policy = {
      policy_version: 1,
      chain_timeout_ms: 1000,
      has_required_pre_navigate_hook: true,
    };
    const disconnect = async () => {
      throw new Error("disconnected");
    };
    const url = "http://127.0.0.1:3000";
    expect(await guard.allows(url, true, disconnect)).toBe(false);
    guard.update(policy);
    expect(await guard.allows(url, true, disconnect)).toBe(false);
    const stale = guard.allows(url, true, async () => true);
    guard.update({ ...policy, policy_version: 2, has_required_pre_navigate_hook: false });
    expect(await stale).toBe(false);
    expect(await guard.allows(url, true, disconnect)).toBe(true);
    guard.update(policy);
    expect(await guard.allows(url, true, async () => true)).toBe(false);
  });
});

function attachedSession(grants = new PartitionGrants("", "incognito-0123456789abcdef")) {
  const electron = electronFixture();
  const session = new BrowserSession(electron.session, grants);
  const guard = new NavigationGuard([origin]);
  guard.update(policy);
  const gestures = new GuestGestures(() => {});
  const guestPolicy = {
    guard,
    workspace: vi.fn<() => string | undefined>(() => "shop"),
    window: electron.browserWindow,
    check: vi.fn(async () => true),
    prompt: vi.fn(async () => true),
    open: vi.fn(),
    dependent: vi.fn(() => true),
    dependents: vi.fn(),
    pressed: vi.fn(() => gestures.dependentPressed()),
    operatorActed: (pressedAt?: number) => gestures.operatorActed(pressedAt),
    download: vi.fn(() => true),
  };
  session.attach(electron.contents, guestPolicy);
  function certificate(data: string, main = true, url = a, error = "expired") {
    const event = { preventDefault: vi.fn() };
    const { promise: result, resolve } = Promise.withResolvers<boolean>();
    const answer = vi.fn(resolve);
    electron.guest.emit("certificate-error", event, url, error, certificateOf(data), answer, main);
    expect(event.preventDefault).toHaveBeenCalledOnce();
    // Electron still uses the request after the event, and the answer deletes it.
    expect(answer).not.toHaveBeenCalled();
    return result;
  }
  return { ...electron, session, grants, gestures, guestPolicy, certificate };
}

describe("Electron partition handlers", () => {
  it.each([
    ["media", "use your camera and microphone"],
    ["geolocation", "access your location"],
    ["clipboard-read", "read the clipboard"],
  ])(
    "names the site and action only for a same-origin main frame requesting %s",
    async (permission, action) => {
      const { request, guestPolicy, check } = attachedSession();
      expect(await request(permission, { requestingUrl: b })).toBe(false);
      expect(await request(permission, { isMainFrame: false })).toBe(false);
      expect(guestPolicy.prompt).not.toHaveBeenCalled();
      expect(await request(permission)).toBe(true);
      expect(guestPolicy.prompt).toHaveBeenCalledExactlyOnceWith(`Allow ${a} to ${action}?`);
      expect(check(permission)).toBe(true);
    }
  );

  // UT-039
  it.each(["clipboard-sanitized-write", "fullscreen", "pointerLock"])(
    "gives %s to a recent press of the operator only, without a prompt or a stored grant",
    async permission => {
      vi.useFakeTimers();
      onTestFinished(() => void vi.useRealTimers());
      const { check, gestures, grants, guest, guestPolicy, request } = attachedSession();
      const answers = async (options = {}) => [
        check(permission, options),
        await request(permission, options),
      ];
      const denied = [false, false];
      const allowed = [true, true];
      expect(await answers()).toEqual(denied);

      gestures.operatorPressed(true);
      expect(await answers()).toEqual(allowed);
      expect(await answers({ isMainFrame: false, requestingUrl: b })).toEqual(allowed);
      expect(await request(permission, { requestingUrl: "about:blank" })).toBe(false);
      guest.isFocused.mockReturnValue(false);
      expect(await answers()).toEqual(denied);
      guest.isFocused.mockReturnValue(true);

      gestures.agentActed();
      expect(await answers()).toEqual(denied);
      vi.advanceTimersByTime(1);
      gestures.operatorPressed(true);
      expect(await answers()).toEqual(allowed);
      vi.advanceTimersByTime(5000);
      expect(await answers()).toEqual(denied);

      gestures.operatorPressed(true);
      gestures.documentChanged("next");
      expect(await answers()).toEqual(denied);
      expect(guestPolicy.prompt).not.toHaveBeenCalled();
      expect(grants.permits(JSON.stringify([a, permission]))).toBe(false);
    }
  );

  it("permits a copy only in the window that the operator pressed", async () => {
    vi.useFakeTimers();
    onTestFinished(() => void vi.useRealTimers());
    const { check, childWindow, contents, gestures, guestPolicy, request } = attachedSession();
    const { contents: child, navigate, press } = childWindow();
    const copies = async (wc: typeof contents) => {
      const permission = "clipboard-sanitized-write";
      const answers = [check(permission, {}, wc), await request(permission, {}, wc)];
      expect(answers[0]).toBe(answers[1]);
      return answers[0];
    };
    const windows = async () => ({ page: await copies(contents), child: await copies(child) });

    gestures.operatorPressed(true);
    expect(await windows()).toEqual({ page: true, child: false });
    vi.advanceTimersByTime(5000);
    press();
    expect(guestPolicy.pressed).toHaveBeenCalledOnce();
    expect(await windows()).toEqual({ page: false, child: true });
    navigate();
    expect(await windows()).toEqual({ page: false, child: false });

    // The agent can reach the other window through the page.
    press();
    vi.advanceTimersByTime(1);
    gestures.agentActed();
    gestures.documentChanged("next");
    expect(await windows()).toEqual({ page: false, child: false });
    vi.advanceTimersByTime(1);
    press();
    expect(await windows()).toEqual({ page: false, child: true });
    vi.advanceTimersByTime(5000);
    expect(await windows()).toEqual({ page: false, child: false });
  });

  // UT-041, the desktop part.
  it("names neither the app nor Electron and keeps the true Chromium version", () => {
    const { partition } = attachedSession();
    const identity =
      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/148.0.7778.97 Safari/537.36";
    expect(partition.setUserAgent).toHaveBeenCalledExactlyOnceWith(identity);
    expect(browserUserAgent(identity)).toBe(identity);
    expect(browserUserAgent(userAgent.replace("CompozyOS/0.9.0", "Compozy OS/0.9.0"))).toBe(
      identity
    );
  });

  it.each(["notifications", "local-fonts", "hid", "usb", "serial"])(
    "denies %s without a prompt",
    async permission => {
      const { request, guestPolicy, check } = attachedSession();
      expect(await request(permission)).toBe(false);
      expect(check(permission)).toBe(false);
      expect(guestPolicy.prompt).not.toHaveBeenCalled();
    }
  );

  it("isolates device access and only caches visible, same-origin main-frame grants", async () => {
    const { partition, check, request, guestPolicy, window, guest, productContents } =
      attachedSession();
    const top = { embeddingOrigin: a, securityOrigin: a };
    expect(partition.setDevicePermissionHandler.mock.calls[0]![0]()).toBe(false);
    expect(check("media", top)).toBe(false);
    expect(await request("media")).toBe(true);
    expect(guestPolicy.prompt).toHaveBeenCalledOnce();
    guestPolicy.prompt.mockClear();
    expect(check("media", top)).toBe(true);
    expect(check("media", {}, null)).toBe(false);
    expect(check("media", {}, productContents)).toBe(false);
    expect(check("media", { embeddingOrigin: b })).toBe(false);
    expect(check("media", { securityOrigin: b })).toBe(false);
    expect(check("geolocation")).toBe(false);
    expect(await request("geolocation", { requestingUrl: b })).toBe(false);
    expect(await request("geolocation", { isMainFrame: false })).toBe(false);
    expect(guestPolicy.prompt).not.toHaveBeenCalled();
    expect(await request("geolocation")).toBe(true);
    expect(check("geolocation")).toBe(true);
    expect(await request("geolocation")).toBe(true);
    expect(guestPolicy.prompt).toHaveBeenCalledOnce();
    window.isVisible.mockReturnValue(false);
    expect(check("geolocation")).toBe(false);
    expect(await request("geolocation")).toBe(false);
    window.isVisible.mockReturnValue(true);
    window.isDestroyed.mockReturnValue(true);
    expect(check("geolocation")).toBe(false);
    expect(await request("media")).toBe(false);
    window.isDestroyed.mockReturnValue(false);
    guest.close();
    expect(await request("media")).toBe(false);
  });

  it("rejects permission replies after navigation, destruction or a failed prompt", async () => {
    const { guest, request, guestPolicy } = attachedSession();
    guestPolicy.prompt.mockRejectedValueOnce(new Error("window closed"));
    expect(await request("media")).toBe(false);
    guestPolicy.prompt.mockResolvedValueOnce(false);
    expect(await request("media")).toBe(false);
    const moved = request("media");
    guest.getURL.mockReturnValue(b);
    expect(await moved).toBe(false);
    guest.getURL.mockReturnValue(a);
    const closed = request("clipboard-read");
    guest.close();
    expect(await closed).toBe(false);
  });

  it("blocks protected navigations and delegates only permitted popups to the product", () => {
    const { guest, popup, guestPolicy } = attachedSession();
    const preventDefault = vi.fn();
    guest.emit("will-navigate", { url: a, preventDefault });
    expect(preventDefault).not.toHaveBeenCalled();
    guest.emit("will-navigate", { url: origin, preventDefault });
    expect(preventDefault).toHaveBeenCalledOnce();
    expect(popup("javascript:void(0)")).toEqual({ action: "deny" });
    expect(popup(b)).toEqual({ action: "deny" });
    expect(guestPolicy.open).toHaveBeenCalledExactlyOnceWith(b, true);
  });

  it("loads only bundled inspector resources for Electron tooling in the active partition", async () => {
    const { guest, intercept, guestPolicy } = attachedSession();
    const request = {
      url: "devtools://devtools/bundled/devtools_app.html",
      resourceType: "mainFrame",
      webContentsId: 17,
      webContents: { getType: () => "remote" as const, session: guest.session },
    };
    expect(await intercept(request)).toBe(false);
    expect(await intercept({ ...request, url: "devtools://theme/colors.css?sets=ui" })).toBe(false);
    expect(await intercept({ ...request, url: "devtools://theme/other.css" })).toBe(true);
    expect(await intercept({ ...request, url: a })).toBe(true);
    expect(await intercept({ ...request, url: "devtools://devtools/remote/inspector.js" })).toBe(
      true
    );
    expect(await intercept({ ...request, webContentsId: guest.id })).toBe(true);
    const other = { ...request.webContents, session: electronFixture().session };
    expect(await intercept({ ...request, webContents: other })).toBe(true);
    const page = { ...request.webContents, getType: () => "webview" as const };
    expect(await intercept({ ...request, webContents: page })).toBe(true);
    expect(guestPolicy.check).not.toHaveBeenCalled();
    guest.close();
    expect(await intercept(request)).toBe(true);
  });

  it("cancels unowned requests, rejected checks and requests whose guest disappears", async () => {
    const { intercept, guest, guestPolicy } = attachedSession();
    const request = { url: a, resourceType: "mainFrame" };
    expect(await intercept(request)).toBe(true);
    expect(await intercept({ ...request, webContentsId: 1 })).toBe(true);
    const owned = { ...request, webContentsId: guest.id };
    expect(await intercept({ ...owned, url: origin })).toBe(true);
    expect(guestPolicy.check).not.toHaveBeenCalled();
    expect(await intercept(owned)).toBe(false);
    expect(guestPolicy.check).toHaveBeenCalledWith(a, "mainFrame", true, policy);
    guestPolicy.check.mockResolvedValueOnce(false);
    expect(await intercept({ ...owned, resourceType: "image" })).toBe(true);
    expect(guestPolicy.check).toHaveBeenLastCalledWith(a, "image", false, policy);
    vi.spyOn(guestPolicy.guard, "allows").mockRejectedValueOnce(new Error("disconnected"));
    expect(await intercept(owned)).toBe(true);
    const late = intercept(owned);
    guest.close();
    expect(await late).toBe(true);
  });

  it("binds certificate decisions to the fingerprint, error, origin and living guest", async () => {
    const { certificate, window, guestPolicy, guest } = attachedSession();
    const pem = rootCertificates[0]!;
    expect(await certificate("invalid")).toBe(false);
    expect(await certificate(pem, false)).toBe(false);
    expect(await certificate(pem, true, "http://a.invalid")).toBe(false);
    window.isVisible.mockReturnValue(false);
    expect(await certificate(pem)).toBe(false);
    window.isVisible.mockReturnValue(true);
    expect(guestPolicy.prompt).not.toHaveBeenCalled();
    expect(await certificate(pem)).toBe(true);
    expect(await certificate(pem, true, a + "/next")).toBe(true);
    expect(guestPolicy.prompt).toHaveBeenCalledExactlyOnceWith(expect.stringContaining("SHA-256 "));
    guestPolicy.prompt.mockRejectedValueOnce(new Error("window closed"));
    expect(await certificate(pem, true, a, "untrusted")).toBe(false);
    const stale = certificate(pem, true, b);
    guest.close();
    expect(await stale).toBe(false);
  });

  // UT-064, the partition file.
  it("saves a trusted certificate in the partition file while its page is open", async () => {
    const root = mkdtempSync(join(tmpdir(), "guest-grants-"));
    onTestFinished(() => rmSync(root, { recursive: true, force: true }));
    const partition = "persist:browser-0123456789abcdef0123";
    const { certificate, guest, guestPolicy, window } = attachedSession(
      new PartitionGrants(root, partition)
    );
    const untrusted = vi.fn<(certificate: UntrustedCertificate) => boolean>(() => false);
    Object.assign(guestPolicy, { untrusted });
    const pem = rootCertificates[0]!;
    // The operator can open the card later, so a hidden window does not matter.
    window.isVisible.mockReturnValue(false);
    expect(await certificate(pem)).toBe(false);
    const { failure, trust } = untrusted.mock.lastCall![0];
    expect(failure).toEqual({
      url: a,
      origin: a,
      error_code: "expired",
      fingerprint: expect.stringMatching(/^([0-9A-F]{2}:){31}[0-9A-F]{2}$/),
      subject: "a.invalid",
      issuer: "Orchard CA",
      expires_at: "2027-01-01T00:00:00.000Z",
    });
    const saved = (url: string) =>
      new PartitionGrants(root, partition).permits(tlsKey(url, failure.fingerprint, "expired"));
    expect(saved(a)).toBe(false);
    expect(trust()).toBe(true);
    expect(saved(a)).toBe(true);
    expect(await certificate(pem)).toBe(true);
    expect(await certificate(pem, false, a + "/app.js")).toBe(true);
    expect(await certificate(pem, false, b)).toBe(false);
    expect(untrusted).toHaveBeenCalledOnce();

    expect(await certificate(pem, true, b)).toBe(false);
    guest.close();
    expect(untrusted.mock.lastCall![0].trust()).toBe(false);
    expect(saved(b)).toBe(false);
    expect(guestPolicy.prompt).not.toHaveBeenCalled();
  });

  it("serializes purge, drops grants and releases the partition even on failure", async () => {
    const { session, partition, guest, guestPolicy, grants, check } = attachedSession();
    await expect(session.purge()).rejects.toThrow("in use");
    guest.close();
    const foreign = electronFixture();
    expect(() => session.attach(foreign.contents, guestPolicy)).toThrow("unavailable");
    await grants.request("prior", async () => true);
    partition.clearStorageData.mockRejectedValueOnce(new Error("storage failure"));
    const failed = session.purge();
    expect(check("fullscreen")).toBe(false);
    expect(() => session.attach(foreign.contents, guestPolicy)).toThrow("unavailable");
    await expect(session.purge()).rejects.toThrow("in use");
    await expect(failed).rejects.toThrow("storage failure");
    expect(grants.permits("prior")).toBe(false);
    expect(partition.clearCache).not.toHaveBeenCalled();
    await session.purge();
    expect(partition.clearCache).toHaveBeenCalledOnce();
    expect(partition.clearAuthCache).toHaveBeenCalledOnce();
    expect(partition.closeAllConnections).toHaveBeenCalledOnce();
  });
});

it("keeps the opener for guarded popups and routes downloads to the bound guest", () => {
  const { guest, partition, contents, window, guestPolicy } = attachedSession();
  const [open] = guest.setWindowOpenHandler.mock.calls[0]!;
  expect(open({ url: b, disposition: "new-window" })).toMatchObject({
    action: "allow",
    outlivesOpener: false,
  });
  expect(open({ url: origin, disposition: "new-window" })).toEqual({ action: "deny" });
  guestPolicy.dependent.mockReturnValueOnce(false);
  expect(open({ url: b, disposition: "new-window" })).toEqual({ action: "deny" });
  const event = { preventDefault: vi.fn() };
  const item = { getURL: () => b, setSaveDialogOptions: vi.fn() };
  partition.emit("will-download", event, item, contents);
  expect(item.setSaveDialogOptions).not.toHaveBeenCalled();
  expect(guestPolicy.download).toHaveBeenCalledExactlyOnceWith(item);
  expect(event.preventDefault).not.toHaveBeenCalled();
  window.isVisible.mockReturnValue(false);
  partition.emit("will-download", event, item, contents);
  expect(guestPolicy.download).toHaveBeenCalledTimes(2);
  expect(event.preventDefault).not.toHaveBeenCalled();
  guestPolicy.download.mockReturnValue(false);
  partition.emit("will-download", event, item, contents);
  partition.emit("will-download", event, item, null);
  expect(event.preventDefault).toHaveBeenCalledTimes(2);
});

// UT-042, the desktop part.
describe("requests without a navigation hook", () => {
  const hooks = { ...policy, policy_version: 2, hook_workspaces: ["other"] };

  function page(update: object = hooks) {
    const session = attachedSession();
    const { guest, guestPolicy, intercept } = session;
    guestPolicy.guard.update({ ...policy, ...update });
    const request = async (url: string, resourceType = "image") =>
      !(await intercept({ url, resourceType, webContentsId: guest.id }));
    return { ...session, request };
  }

  it("asks the daemon for the document and for none of its resources", async () => {
    const { guestPolicy, request } = page();
    // The document that is on the screen before the first check has no permission.
    expect(await request(a + "/early.png")).toBe(true);
    expect(guestPolicy.check).toHaveBeenCalledOnce();
    expect(await request(a, "mainFrame")).toBe(true);
    guestPolicy.check.mockClear();
    for (let index = 0; index < 500; index++) expect(await request(`${b}/${index}.png`)).toBe(true);
    // A public page can use a private address on another port.
    expect(await request("http://192.168.1.20:8080/", "xhr")).toBe(true);
    expect(guestPolicy.check).not.toHaveBeenCalled();
  });

  it.each([
    { name: "a hook in the workspace of the tab", update: { hook_workspaces: ["shop"] } },
    { name: "an older daemon", update: { hook_workspaces: undefined } },
    { name: "an unknown workspace", update: {}, workspace: undefined },
  ])("asks for each resource with $name", async ({ update, ...options }) => {
    const { guestPolicy, request } = page({ ...hooks, ...update });
    if ("workspace" in options) guestPolicy.workspace.mockReturnValue(undefined);
    expect(await request(a, "mainFrame")).toBe(true);
    expect(await request(a + "/one.png")).toBe(true);
    expect(await request(a + "/two.png")).toBe(true);
    expect(guestPolicy.check).toHaveBeenCalledTimes(3);
  });

  it("asks for each resource of a document that only a late hook let through", async () => {
    const { guestPolicy, request } = page({ ...hooks, has_required_pre_navigate_hook: false });
    guestPolicy.check.mockRejectedValueOnce(new Error("late"));
    expect(await request(a, "mainFrame")).toBe(true);
    expect(await request(a + "/one.png")).toBe(true);
    expect(guestPolicy.check).toHaveBeenCalledTimes(2);
  });

  it("asks again after a newer rule version, until the daemon permits a document under it", async () => {
    const { guestPolicy, request } = page();
    expect(await request(a, "mainFrame")).toBe(true);
    guestPolicy.guard.update({ ...hooks, policy_version: 3 });
    guestPolicy.check.mockClear();
    guestPolicy.check.mockResolvedValueOnce(false);
    expect(await request(a + "/one.png")).toBe(false);
    expect(await request(a + "/two.png")).toBe(true);
    expect(guestPolicy.check).toHaveBeenCalledTimes(2);
    expect(await request(a, "mainFrame")).toBe(true);
    guestPolicy.check.mockClear();
    expect(await request(a + "/three.png")).toBe(true);
    expect(guestPolicy.check).not.toHaveBeenCalled();
  });

  it("denies a resource after an older rule version", async () => {
    const { guestPolicy, request } = page();
    expect(await request(a, "mainFrame")).toBe(true);
    guestPolicy.guard.update(policy);
    expect(await request(a + "/one.png")).toBe(false);
  });

  it.each([
    "http://rebind.invalid:4190/",
    "http://192.168.1.20:4190/",
    "ws://rebind.invalid:4190/",
    "blob:http://rebind.invalid:4190/id",
  ])("leaves %s to the daemon, and a late answer denies it", async url => {
    const { guestPolicy, request } = page({ ...hooks, has_required_pre_navigate_hook: false });
    expect(await request(a, "mainFrame")).toBe(true);
    guestPolicy.check.mockClear();
    expect(await request(url)).toBe(true);
    guestPolicy.check.mockResolvedValueOnce(false);
    expect(await request(url)).toBe(false);
    guestPolicy.check.mockRejectedValueOnce(new Error("late"));
    expect(await request(url)).toBe(false);
    expect(guestPolicy.check).toHaveBeenCalledTimes(3);
  });
});
