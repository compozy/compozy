import { mkdtempSync, readdirSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import { guestPermission, PartitionGrants, tlsKey } from "../browser-session";
import { NavigationGuard } from "../navigation";

const a = "https://a.invalid";
const b = "https://b.invalid";

describe("partition decisions", () => {
  it.each(["clipboard-sanitized-write", "fullscreen", "pointerLock"])(
    "allows only same-origin main frame %s",
    permission => {
      expect(guestPermission(permission, a, a, true)).toBe("allow");
      expect(guestPermission(permission, a, b, true)).toBe("deny");
      expect(guestPermission(permission, a, a, false)).toBe("deny");
    }
  );

  it.each(["media", "geolocation", "clipboard-read"])("requires approval for %s", permission => {
    expect(guestPermission(permission, a, a, true)).toBe("prompt");
    expect(guestPermission(permission, a, b, false)).toBe("deny");
  });

  it.each(["notifications", "local-fonts", "hid", "usb", "serial"])("denies %s", permission => {
    expect(guestPermission(permission, a, a, true)).toBe("deny");
  });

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
