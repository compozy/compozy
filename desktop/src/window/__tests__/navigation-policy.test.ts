import { EventEmitter } from "node:events";

import { shell, type BrowserWindow, type Session } from "electron";
import { describe, expect, it, vi } from "vitest";

import { classifyNavigation, safeExternalURL } from "../navigation-policy";
import { applyDefaultDenyPermissions, guardWindowNavigation } from "../security";

vi.mock("electron", () => ({ shell: { openExternal: vi.fn(async () => {}) } }));

// Invariant: product navigation stays on the daemon origin; only parsed HTTP(S) URLs and the exact
// Accessibility and Files & Folders settings links leave through the operating system. Same-origin API/bytes
// documents cannot replace the SPA; this suite owns the desktop navigation boundary.
describe("navigation policy", () => {
  it.each([
    ["http://127.0.0.1:2123/sessions/abc", "allow"],
    ["http://127.0.0.1:2123/", "allow"],
    ["http://127.0.0.1:2123/api", "deny"],
    ["http://127.0.0.1:2123/%61pi/sessions", "deny"],
    ["http://127.0.0.1:2123/api%2Fworkspaces/ws/attachments/att/bytes", "deny"],
    ["http://127.0.0.1:2123/%invalid", "deny"],
    ["http://127.0.0.1:2123/api/sessions", "deny"],
    ["http://127.0.0.1:2123/api/workspaces/ws/sessions/sess/attachments/att/bytes", "deny"],
    [
      "http://127.0.0.1:2123/api/workspaces/ws/sessions/sess/attachments/att/bytes?download=1",
      "deny",
    ],
    ["http://127.0.0.1:2123/api/../sessions/abc", "allow"],
    ["http://127.0.0.1:2123/sessions/abc?return=/api/sessions", "allow"],
    ["https://compozy.com/docs", "external"],
    ["http://localhost:2123/", "external"],
    ["x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility", "external"],
    ["x-apple.systempreferences:com.apple.preference.security?Privacy_FilesAndFolders", "external"],
    ["x-apple.systempreferences:com.apple.preference.security?Privacy_AllFiles", "deny"],
    ["file:///etc/passwd", "deny"],
    ["mailto:test@example.com", "deny"],
    ["javascript:alert(1)", "deny"],
  ])("Should classify %s as %s", (target, expected) => {
    expect(classifyNavigation(target, "http://127.0.0.1:2123")).toBe(expected);
  });

  it("Should reject malformed and non-web external URLs", () => {
    expect(safeExternalURL("not a url")).toBeNull();
    expect(safeExternalURL("file:///tmp/a")).toBeNull();
    expect(safeExternalURL("x-apple.systempreferences:com.apple.preference.security")).toBeNull();
  });

  it.each([
    ["a product page", "http://127.0.0.1:2123/sessions", true, false, false],
    ["an API document", "http://127.0.0.1:2123/api/status", true, true, false],
    ["another site", "https://example.com/", true, true, true],
    ["another site in a frame", "https://example.com/", false, false, false],
  ])(
    "Should apply the same rule to a redirect to %s",
    (_label, url, isMainFrame, blocked, opened) => {
      vi.mocked(shell.openExternal).mockClear();
      const webContents = Object.assign(new EventEmitter(), { setWindowOpenHandler: vi.fn() });
      const onError = vi.fn();
      guardWindowNavigation(
        { webContents } as unknown as BrowserWindow,
        "http://127.0.0.1:2123",
        onError
      );
      const preventDefault = vi.fn();
      webContents.emit("will-redirect", { url, isMainFrame, preventDefault });
      expect(preventDefault).toHaveBeenCalledTimes(blocked ? 1 : 0);
      expect(shell.openExternal).toHaveBeenCalledTimes(opened ? 1 : 0);
      expect(onError).not.toHaveBeenCalled();
    }
  );
});

// Invariant: both Electron permission paths allow only product main-frame notifications,
// clipboard writes, and installed-font reads. Unknown permissions, foreign origins, and subframes
// remain default-denied.
describe("product window permissions", () => {
  it.each([
    ["notifications", "http://127.0.0.1:2123/", true, true],
    ["clipboard-sanitized-write", "http://127.0.0.1:2123/sessions", true, true],
    ["local-fonts", "http://127.0.0.1:2123/settings/appearance", true, true],
    ["local-fonts", "https://example.com/", true, false],
    ["notifications", "https://example.com/", true, false],
    ["notifications", "http://127.0.0.1:2124/", true, false],
    ["notifications", "http://127.0.0.1:2123/", false, false],
    ["clipboard-sanitized-write", "http://127.0.0.1:2123/", false, false],
    ["notifications", "invalid", true, false],
    ["notifications", "", true, false],
    ["media", "http://127.0.0.1:2123/", true, false],
    ["geolocation", "http://127.0.0.1:2123/", true, false],
  ])("Should handle %s from %s (main frame: %s)", (permission, url, isMainFrame, allowed) => {
    const check = vi.fn();
    const request = vi.fn();
    const session = {
      setPermissionCheckHandler: check,
      setPermissionRequestHandler: request,
    } as unknown as Session;
    for (const productOrigin of ["http://127.0.0.1:2123", undefined]) {
      applyDefaultDenyPermissions(session, productOrigin);
      const expected = Boolean(productOrigin) && allowed;
      expect(check.mock.lastCall?.[0](null, permission, url, { isMainFrame })).toBe(expected);
      const callback = vi.fn();
      request.mock.lastCall?.[0](null, permission, callback, {
        requestingUrl: url,
        isMainFrame,
      });
      expect(callback).toHaveBeenCalledExactlyOnceWith(expected);
    }
  });
});

// Invariant: composer dictation gets the microphone, never the camera. `media` is granted only
// for audio-only requests from the product main frame; video, mixed, or untyped requests and
// foreign origins stay denied on both Electron permission paths.
describe("product window microphone permission", () => {
  it.each([
    ["audio only from the product", "http://127.0.0.1:2123/sessions", true, ["audio"], true],
    ["video from the product", "http://127.0.0.1:2123/sessions", true, ["video"], false],
    ["audio and video from the product", "http://127.0.0.1:2123/", true, ["audio", "video"], false],
    ["an untyped media request", "http://127.0.0.1:2123/", true, [], false],
    ["audio from a foreign origin", "https://example.com/", true, ["audio"], false],
    ["audio from a subframe", "http://127.0.0.1:2123/", false, ["audio"], false],
  ])("Should handle %s", (_label, url, isMainFrame, mediaTypes, allowed) => {
    const check = vi.fn();
    const request = vi.fn();
    const session = {
      setPermissionCheckHandler: check,
      setPermissionRequestHandler: request,
    } as unknown as Session;
    applyDefaultDenyPermissions(session, "http://127.0.0.1:2123");
    if (mediaTypes.length <= 1) {
      expect(
        check.mock.lastCall?.[0](null, "media", url, { isMainFrame, mediaType: mediaTypes[0] })
      ).toBe(allowed);
    }
    const callback = vi.fn();
    request.mock.lastCall?.[0](null, "media", callback, {
      requestingUrl: url,
      isMainFrame,
      mediaTypes,
    });
    expect(callback).toHaveBeenCalledExactlyOnceWith(allowed);
  });
});
