import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { toast } from "@compozy/ui";
import { afterEach, describe, expect, it, vi } from "vitest";
import * as api from "@/lib/api-client";
import { browserKeys } from "../../lib/query-keys";
import { browserTabFixture } from "../../mocks/browser-wire-fixtures";
import { browserApi } from "../browser-api";
import { BrowserApiError, browserStreamUrl } from "../browser-http";

const scope = { workspaceId: "store 2", computerId: "runner", profile: "testing" };
const page = {
  browser_profile: "default",
  url: "https://example.com",
  runtime: "auto",
  ephemeral: false,
  reuse_existing: false,
  reveal: true,
  viewport: { mode: "fill", width: 0, height: 0 },
};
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
    const user = new URL(browserStreamUrl({ ...scope, workspaceId: "@user" }, "brw_a", "once"));
    expect(user.pathname).toBe("/c/runner/api/workspaces/@user/browsers/brw_a/stream");
  });
  it("sends the search to the selected tab and preserves the match index", async () => {
    const matches = { count: 4, active_index: 2, truncated: false };
    const request = respond(matches);
    const signal = new AbortController().signal;
    const body = { query: "order", direction: "backward" };
    await expect(browserApi.find(scope, "tab/2", body, signal)).resolves.toEqual(matches);
    expect(request).toHaveBeenCalledWith(
      api.computerApiBaseUrl("runner") +
        "/api/workspaces/store%202/browsers/tab%2F2/find?profile=testing",
      expect.objectContaining({ method: "POST", body: JSON.stringify(body), signal })
    );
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
  it.each([{}, { code: "route_not_remote" }])(
    "reports an unsupported remote route without a workspace fallback for %o",
    async body => {
      const request = respond(body, 404);
      await expect(browserApi.profiles(scope)).rejects.toMatchObject({
        status: 501,
        code: "browser_scope_unavailable",
      });
      expect(request).toHaveBeenCalledTimes(1);
    }
  );
  it("preserves a typed remote resource failure on an aggregate route", async () => {
    respond({ code: "browser_tab_not_found", message: "Tab closed." }, 404);
    await expect(
      browserApi.list({ ...scope, workspaceId: "global" }, { limit: 1 })
    ).rejects.toMatchObject({
      code: "browser_tab_not_found",
      status: 404,
    });
  });
  it("shares the profile catalog and queries All Projects without a project pin", async () => {
    const all = { ...scope, workspaceId: "global" };
    expect(browserKeys.profiles(all)).toEqual(browserKeys.profiles(scope));
    expect(browserKeys.engine(all)).toEqual(browserKeys.engine(scope));
    expect(browserKeys.tabs(all)).not.toEqual(browserKeys.tabs(scope));
    const request = respond({ tabs: [], total: 0, pending_logins: 0 });
    await browserApi.list(all, { limit: 1 });
    const url = new URL(String(request.mock.calls[0]?.[0]));
    expect(url.pathname).toBe("/c/runner/api/browsers");
    expect(url.searchParams.get("all_workspaces")).toBe("true");
  });
  it("scopes journal facets and encodes the active search without a page cursor", async () => {
    const result = { tabs: [], sessions: [], actors: [], kinds: [], outcomes: [] };
    const request = respond(result);
    const signal = new AbortController().signal;
    const filters = { actor_kind: "agent", outcome: "failed", q: "A+B & C" } as const;
    await expect(browserApi.facets(scope, filters, signal)).resolves.toEqual(result);
    const url = new URL(String(request.mock.calls[0]?.[0]));
    expect(url.pathname).toBe("/c/runner/api/workspaces/store%202/browser-journal/facets");
    expect(Object.fromEntries(url.searchParams)).toEqual({ ...filters, profile: "testing" });
    expect(request.mock.calls[0]?.[1]?.signal).toBe(signal);
    expect(browserKeys.facets(scope, filters)).not.toEqual(browserKeys.facets(scope));
  });
  it("accepts journal facets from a daemon without outcome counts", async () => {
    const facets = { tabs: [], sessions: [], actors: [], kinds: [] };
    respond(facets);
    await expect(browserApi.facets(scope)).resolves.toEqual({ ...facets, outcomes: [] });
  });
  it("separates download lists, visits and thumbnail variants in the cache", () => {
    expect(browserKeys.downloads(scope, "one")).not.toEqual(browserKeys.downloads(scope, "two"));
    expect(browserKeys.recentVisits(scope)).not.toEqual(
      browserKeys.recentVisits({ ...scope, profile: "other" })
    );
    const preview = browserKeys.thumbnail(scope, "image", 320);
    expect(preview).not.toEqual(browserKeys.thumbnail(scope, "image", 480));
    expect(preview).not.toEqual(browserKeys.artifact(scope, "image"));
  });
  it("targets only the selected download when the operator dismisses it", async () => {
    const request = respond({ ok: true });
    await browserApi.dismissDownload(scope, "tab/2", "file#1");
    expect(request).toHaveBeenCalledWith(
      api.computerApiBaseUrl("runner") +
        "/api/workspaces/store%202/browsers/tab%2F2/downloads/file%231/dismiss?profile=testing",
      expect.objectContaining({ method: "POST" })
    );
  });
  it("reads a tab without the HTTP cache, which holds a second read during a wake", async () => {
    const request = respond({ tab_id: "tab" });
    await browserApi.get(scope, "tab");
    expect(request).toHaveBeenCalledExactlyOnceWith(
      expect.stringContaining("/browsers/tab?"),
      expect.objectContaining({ cache: "no-store" })
    );
  });
  it("keeps the close reason when a tab no longer exists", async () => {
    respond({ code: "browser_tab_not_found", message: "Tab closed.", reason: "idle" }, 404);
    await expect(browserApi.get(scope, "tab")).rejects.toMatchObject({
      code: "browser_tab_not_found",
      status: 404,
      reason: "idle",
    });
  });
  it.each([
    { result: "the page asks before it closes", closed: false, life: 3, open: true },
    { result: "the tab reopened in another life", closed: false, life: 4, open: false },
    { result: "the tab closed", closed: true, life: 3, open: false },
  ])("reads the answer of a close when $result", async ({ closed, life, open }) => {
    const tab = browserTabFixture({ life });
    respond({ tab_id: tab.tab_id, closed, tab });
    const answer = await browserApi.closeTab(scope, { tab_id: tab.tab_id, life: 3 });
    expect(answer).toEqual(open ? tab : undefined);
  });
  it.each([
    { locale: "en", message: "The tab closed, but the journal could not record it." },
    { locale: "pt-BR", message: "A aba foi fechada, mas o histórico não registrou a ação." },
  ] as const)(
    "warns in $locale without retrying a committed close",
    async ({ locale, message }) => {
      const previous = getLocalePreference();
      const warning = vi.spyOn(toast, "warning").mockReturnValue("warning");
      try {
        setLocalePreference(locale);
        const request = respond({
          tab_id: "tab",
          closed: true,
          outcome: "applied_unrecorded",
          journal_warning: { code: "applied_unrecorded", retryable: false },
        });
        await expect(
          browserApi.closeTab(scope, { tab_id: "tab", life: 3, window_close: true })
        ).resolves.toBeUndefined();
        expect(request).toHaveBeenCalledOnce();
        expect(warning).toHaveBeenCalledExactlyOnceWith(message);
      } finally {
        setLocalePreference(previous);
      }
    }
  );
  it("asks for a guarded close and keeps the new lifetime when another client reopened the page", async () => {
    const tab = browserTabFixture({ life: 4 });
    const request = respond({ tab_id: tab.tab_id, closed: false, tab });
    const answer = await browserApi.closeTab(scope, {
      tab_id: tab.tab_id,
      life: 3,
      window_close: true,
    });
    expect(answer).toEqual(tab);
    const url = new URL(String(request.mock.calls[0]?.[0]));
    expect(url.searchParams.get("window_close")).toBe("true");
    expect(url.searchParams.get("life")).toBe("3");
  });
  it.each([200, 404])(
    "distinguishes an earlier close from a window close with status %i",
    async status => {
      const tab = browserTabFixture({ life: 3 });
      respond(
        status === 200
          ? { tab_id: tab.tab_id, closed: false }
          : { code: "browser_tab_not_found", message: "Tab closed." },
        status
      );
      const answer = await browserApi.closeTab(scope, {
        tab_id: tab.tab_id,
        life: tab.life,
        window_close: true,
      });
      expect(answer).toBeNull();
    }
  );
  it("identifies the lifetime that the window closed when it reopens a tab", async () => {
    const tab = browserTabFixture({ life: 5 });
    const request = respond(tab);
    const answer = await browserApi.reopenTab(scope, { tab_id: tab.tab_id, life: 3 });
    expect(answer).toEqual(tab);
    const url = new URL(String(request.mock.calls[0]?.[0]));
    expect(url.pathname).toContain("/browsers/" + tab.tab_id + "/reopen");
    expect(url.searchParams.get("life")).toBe("3");
  });
  it("reads the profile preview without sending the clear request", async () => {
    const preview: Awaited<ReturnType<typeof browserApi.previewProfileClear>> = {
      id: "work",
      affected_tabs: 3,
      closed_tabs: 0,
      blockers: [],
      cleared: false,
      deleted: false,
      partial: false,
    };
    const request = respond(preview);
    const signal = new AbortController().signal;
    await expect(browserApi.previewProfileClear(scope, "work", signal)).resolves.toEqual(preview);
    const path = api.computerApiBaseUrl("runner") + "/api/browser-profiles/work/clear";
    expect(request).toHaveBeenCalledExactlyOnceWith(
      path + "-preview?profile=testing",
      expect.objectContaining({ signal })
    );
    expect(request.mock.calls[0]?.[1]?.method ?? "GET").toBe("GET");
    expect(request.mock.calls[0]?.[1]?.body).toBeUndefined();
    request.mockResolvedValueOnce(Response.json({ ...preview, closed_tabs: 3, cleared: true }));
    await browserApi.clearProfile(scope, "work");
    expect(request).toHaveBeenLastCalledWith(
      path + "?profile=testing",
      expect.objectContaining({ method: "POST", body: "{}" })
    );
  });
  it.each([
    { partial: false, closed_tabs: 0, blockers: ["login", "monitor"] },
    { partial: true, closed_tabs: 1, blockers: [] },
  ])("preserves profile clear details when $closed_tabs of two tabs closed", async details => {
    const clearResult = {
      id: "work",
      cleared: false,
      deleted: false,
      affected_tabs: 2,
      ...details,
    };
    const error = {
      code: "browser_profile_runtime_conflict",
      message: "The browser could not clear all profile data.",
      clear_result: clearResult,
    };
    respond(details.partial ? { error } : error, 409);
    await expect(browserApi.clearProfile(scope, "work")).rejects.toMatchObject({
      status: 409,
      code: error.code,
      message: error.message,
      clearResult,
    });
  });
  it.each([
    [false, "The operator is typing in the app. The action did not run."],
    [true, "The operator started to type, so the action stopped."],
  ])("tells if an action ran while the operator types (%s)", async (effect, message) => {
    const code = "browser_operator_typing";
    respond({ code, message: "raw", effect_may_have_committed: effect }, 409);
    await expect(
      browserApi.act(scope, "tab", { action: "press", key: "Enter" })
    ).rejects.toMatchObject({ code, message: expect.stringContaining(message) });
  });
  it("tells the operator, not an agent, how to finish a removal that keeps a page closed", async () => {
    respond(
      { code: "browser_login_removal_pending", message: "Ask the operator to retry it." },
      409
    );
    await expect(browserApi.get(scope, "asleep")).rejects.toMatchObject({
      status: 409,
      code: "browser_login_removal_pending",
      message:
        "This page cannot open, because the browser did not remove imported logins. Retry the removal in Settings, Browser.",
    });
  });
  it("submits a dialog answer for the original document", async () => {
    const request = respond({ ok: true });
    const dialog = { dialog_id: "prompt", document_gen: 9, accept: false };
    await browserApi.answerDialog(scope, "tab", dialog);
    expect(request.mock.calls[0]?.[1]?.body).toBe(JSON.stringify({ action: "dialog", dialog }));
  });
  it("keeps a 202 install response separate from an open tab", async () => {
    const installing = { code: "installing", status: { engine: { state: "installing" } } };
    respond(installing, 202);
    await expect(browserApi.open(scope, page)).resolves.toEqual(installing);
  });
  it.each([
    { computerId: "runner", code: "invalid_request" },
    { computerId: "local", code: "invalid_request" },
    { computerId: "runner", code: "browser_timeout" },
  ])("submits a tab opening once on $computerId after $code", async ({ computerId, code }) => {
    const request = respond({ code, message: "Refused." }, 400);
    await expect(browserApi.open({ ...scope, computerId }, page)).rejects.toMatchObject({ code });
    expect(request).toHaveBeenCalledTimes(1);
    expect(JSON.parse(String(request.mock.calls[0]?.[1]?.body))).toEqual({
      ...page,
      readiness: "none",
    });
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
  it("shows a refusal of the daemon in the language of the operator", async () => {
    const previous = getLocalePreference();
    const refusal = { code: "browser_devtools_open", message: "Close DevTools first." };
    const local = { ...scope, computerId: "local" };
    const request = vi.spyOn(globalThis, "fetch");
    try {
      setLocalePreference("pt-BR");
      for (const body of [refusal, { error: refusal }]) {
        request.mockResolvedValueOnce(Response.json(body, { status: 409 }));
        await expect(browserApi.get(local, "tab")).rejects.toMatchObject({
          code: refusal.code,
          message: "Feche primeiro as ferramentas de desenvolvedor desta aba.",
        });
      }
    } finally {
      setLocalePreference(previous);
    }
  });
  it("sends the chooser id before file bytes without overriding the multipart boundary", async () => {
    const request = respond({ ok: true });
    const file = new File(["hello"], "note.txt");
    await browserApi.uploads(scope, "tab", "chooser", [file], undefined, 7);
    const url = new URL(String(request.mock.calls[0]?.[0]));
    expect(url.searchParams.get("document_gen")).toBe("7");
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
