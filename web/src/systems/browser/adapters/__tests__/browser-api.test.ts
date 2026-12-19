import { afterEach, describe, expect, it, vi } from "vitest";
import * as api from "@/lib/api-client";
import { browserKeys } from "../../lib/query-keys";
import { browserApi } from "../browser-api";
import { BrowserApiError, browserStreamUrl } from "../browser-http";

const scope = { workspaceId: "store 2", computerId: "runner", profile: "testing" };
function respond(body: unknown, status = 200) {
  return vi.spyOn(api, "daemonFetch").mockResolvedValue(Response.json(body, { status }));
}
afterEach(() => {
  vi.restoreAllMocks();
});
describe("browserApi", () => {
  it("binds requests to the computer, workspace and profile and encodes resource ids", async () => {
    const request = respond({ control: { owner: "human:operator" } });
    const signal = new AbortController().signal;
    await browserApi.control(scope, "tab#2", { action: "take" }, signal);
    expect(request).toHaveBeenCalledWith(
      api.computerApiBaseUrl("runner") +
        "/api/workspaces/store%202/browsers/tab%232/control?profile=testing",
      expect.objectContaining({
        method: "POST",
        body: JSON.stringify({ action: "take" }),
        signal,
      })
    );
    const url = new URL(browserStreamUrl(scope, "tab#2", "one+use"));
    expect(url.pathname).toBe("/c/runner/api/workspaces/store%202/browsers/tab%232/stream");
    expect(url.searchParams.get("ticket")).toBe("one+use");
    expect(url.searchParams.get("profile")).toBe("testing");
  });
  it("does not cache the same tab across accounts, workspaces or computers", () => {
    const key = browserKeys.tab(scope, "tab");
    for (const other of [
      { profile: "production" },
      { workspaceId: "other" },
      { computerId: "local" },
    ]) {
      expect(browserKeys.tab({ ...scope, ...other }, "tab")).not.toEqual(key);
    }
  });
  it("keeps a 202 install response separate from an open tab", async () => {
    const installing = { code: "installing", status: { engine: { state: "installing" } } };
    respond(installing, 202);
    await expect(
      browserApi.open(scope, {
        browser_profile: "default",
        url: "https://example.com",
        runtime: "auto",
        ephemeral: false,
        reuse_existing: false,
        reveal: true,
        viewport: { mode: "fill", width: 0, height: 0 },
      })
    ).resolves.toEqual(installing);
  });
  it("does not turn an invalid or auto placement into a local request", () => {
    const request = respond({});
    expect(() => browserApi.get(scope, "..")).toThrow(BrowserApiError);
    expect(() => browserStreamUrl({ ...scope, computerId: "auto" }, "tab", "token")).toThrow(
      BrowserApiError
    );
    expect(request).not.toHaveBeenCalled();
  });
  it("preserves the daemon error code and remediation", async () => {
    respond(
      {
        error: {
          message: "Setup required",
          code: "setup",
          remediation_command: "compozy browser setup",
        },
      },
      409
    );
    await expect(browserApi.get(scope, "t")).rejects.toMatchObject({
      code: "setup",
      status: 409,
      message: "Setup required",
      remediation: "compozy browser setup",
    });
  });
  it("sends the chooser id before file bytes without overriding the multipart boundary", async () => {
    const request = respond({ ok: true });
    const file = new File(["hello"], "note.txt");
    await browserApi.uploads(scope, "tab", "chooser", [file]);
    const options = request.mock.calls[0]?.[1];
    const data = options?.body;
    expect(options?.headers).toBeUndefined();
    expect(data).toBeInstanceOf(FormData);
    if (data instanceof FormData) {
      expect(Array.from(data.keys())).toEqual(["chooser_id", "files"]);
      expect(data.get("chooser_id")).toBe("chooser");
    }
  });
  it("exports a binary archive with the same tab and time filters", async () => {
    const request = vi.spyOn(api, "daemonFetch").mockResolvedValue(new Response("zip"));
    const blob = await browserApi.exportJournal(
      scope,
      { tab_id: "closed", since: "2026-12-01T12:00:00Z" },
      "json-zip"
    );
    expect(await blob.text()).toBe("zip");
    const url = new URL(String(request.mock.calls[0]?.[0]));
    expect(url.searchParams.get("format")).toBe("json-zip");
    expect(url.searchParams.get("tab_id")).toBe("closed");
    expect(url.searchParams.get("since")).toBe("2026-12-01T12:00:00Z");
  });
});
