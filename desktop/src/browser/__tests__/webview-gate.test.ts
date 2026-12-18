import type { WebPreferences } from "electron";
import { describe, expect, it, vi } from "vitest";

import { attachURL, validateWebviewAttach, type AttachGrant } from "../webview-gate";

vi.mock("electron", () => ({ app: {}, session: {}, dialog: {} }));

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
      additionalArguments: ["unsafe"],
    };
    expect(validateWebviewAttach(entries, 7, params, prefs, "/pick.cjs", 99)).toEqual(grant);
    expect(prefs).toMatchObject({
      sandbox: true,
      preload: "/pick.cjs",
      contextIsolation: true,
      webSecurity: true,
      nodeIntegration: false,
      nodeIntegrationInSubFrames: false,
      webviewTag: false,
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

  it("expires the nonce at the deadline", () => {
    const params = { src: attachURL(grant), partition: grant.partition };
    expect(validateWebviewAttach(grants(), 7, params, {}, "/pick.cjs", 100)).toBeNull();
  });
});
