// Suite: Browser settings. The page binds mutations to the selected computer and profile.
// Boundary: the real route view and Query adapters use a synthetic daemon transport.
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from "@tanstack/react-router";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";
import type { OperationResponse } from "@/lib/api-contract";
import { renderWithTopbar } from "@/test/render-with-topbar";
import { settingsGeneralSectionFixture } from "@/systems/settings/mocks/fixtures";
import { browserStatusFixture } from "@/systems/browser/mocks/browser-wire-fixtures";
import { BrowserSettingsPage } from "../-browser-settings-page";
import { browserSettingsApi } from "../-browser-settings-api";

vi.mock("@/systems/workspace/hooks/use-active-workspace", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/workspace/hooks/use-active-workspace")>()),
  useActiveWorkspace: () => ({
    activeWorkspace: { id: "ws-one", name: "Example" },
    dataScope: { kind: "project" },
  }),
}));
vi.mock("@/systems/profiles/hooks/use-profile-read-scope", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles/hooks/use-profile-read-scope")>()),
  useProfileReadScope: () => ({ destination: "work" }),
}));

afterEach(() => {
  vi.unstubAllGlobals();
});

const browser = {
  default_runtime: "auto",
  link_target: "app",
  terminal_open: false,
  search_engine: "duckduckgo",
  custom_search_url: "",
  default_viewport: "fill",
  default_zoom: 1,
  default_appearance: "system",
  journal_retention_days: 30,
  cookie_import_enabled: true,
  idle_tab_timeout: "30m0s",
  finished_tab_timeout: "2m0s",
  human_control_timeout: "30s",
  remote: { enabled: true, max_fps: 15, max_quality: 60, max_width: 1440 },
};
const ref = "vault:browser/checkout";
const profilePath = "/api/browser-profiles";
const policiesPath = "/api/browser-vault-policies";
const profile = (id: string) => ({ id, name: id, kind: "persistent", cookie_count: 0 });
const clearPreview: OperationResponse<"browserProfileClearPreview", 200> = {
  id: "default",
  affected_tabs: 0,
  closed_tabs: 0,
  blockers: [],
  cleared: false,
  deleted: false,
  partial: false,
};
const engineStatus = browserStatusFixture({
  active_tabs: 0,
  desktop_bridge: true,
  dev_servers: [],
  engine: {
    state: "installed",
    version: "123",
    executable_path: "/test/chromium",
    remediation_command: "",
    bytes_downloaded: 0,
    bytes_total: 0,
  },
});
const importSources: OperationResponse<"browserImportSources", 200> = {
  sources: [
    {
      id: "chrome",
      name: "Chrome",
      status: "ready",
      profiles: [{ id: "work-source", name: "Fixture", cookie_count: 5 }],
    },
    { id: "edge", name: "Edge", status: "browser_running", profiles: [] },
  ],
};

function renderPage({
  named = 1,
  agents = false,
  deny = false,
  viewer = false,
  disabled = false,
  policyOutage = false,
  preview = clearPreview,
} = {}) {
  let profiles = [
    { ...profile("default"), name: "Default" },
    ...(agents ? [{ ...profile("compozy_agents"), name: "Agents" }] : []),
    ...Array.from({ length: named }, (_, i) => profile("qa-" + i)),
  ];
  let policyReads = 0;
  let policies: OperationResponse<"browserVaultPolicies", 200>["policies"] = [];
  let config = {
    ...settingsGeneralSectionFixture.config,
    browser: { ...browser, cookie_import_enabled: !disabled },
  };
  const writes: { path: string; method: string; params: URLSearchParams; body: unknown }[] = [];
  const previewReads: string[] = [];
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost");
    const path = url.pathname;
    const method = init?.method ?? "GET";
    const body = typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
    if (method !== "GET") writes.push({ path, method, params: url.searchParams, body });
    if (path === "/api/settings/general") {
      if (method === "PATCH") {
        config = body.config;
        return Response.json({ applied: true });
      }
      return Response.json({ ...settingsGeneralSectionFixture, config, revision: "r1" });
    }
    if (path.startsWith("/api/browser/engine")) return Response.json(engineStatus);
    if (method === "GET" && path.endsWith("/clear-preview")) {
      previewReads.push(path + url.search);
      return Response.json(preview);
    }
    if (path === profilePath) {
      if (method === "POST") {
        profiles = [...profiles, profile(body.id)];
        return Response.json(profile(body.id));
      }
      return Response.json({
        profiles: [...profiles, { ...profile("incognito"), kind: "ephemeral", name: "Incognito" }],
      } satisfies OperationResponse<"browserProfiles", 200>);
    }
    if (path === policiesPath) {
      if (method === "GET" && ++policyReads === 1 && policyOutage)
        return Response.json({ code: "unavailable" }, { status: 503 });
      if (viewer) return Response.json({ code: "remote_scope_denied" }, { status: 403 });
      if (method === "PUT") {
        const policy: OperationResponse<"browserVaultPut", 200> = {
          ref: body.ref,
          allowed_origins: body.allowed_origins,
          workspace_id: "ws-one",
          profile_id: "work",
        };
        policies = [policy];
        return Response.json(policy);
      }
      if (method === "DELETE") {
        policies = [];
        return Response.json({ deleted: true, ref } satisfies OperationResponse<
          "browserVaultDelete",
          200
        >);
      }
      return Response.json({ policies });
    }
    if (path === "/api/vault/secrets" && url.searchParams.get("namespace") === "browser")
      return Response.json({ secrets: [{ ref, namespace: "browser" }] });
    if (path === "/api/browser/import-sources") return Response.json(importSources);
    if (path.endsWith("/import")) {
      if (body.confirm) return Response.json({ import_consent_id: "grant" });
      if (deny) return Response.json({ code: "browser_import_keychain_denied" }, { status: 403 });
      return Response.json({
        imported_count: 4,
        skipped_count: 1,
        skipped_hosts: ["skip.example"],
      });
    }
    if (method === "DELETE") profiles = profiles.filter(item => !path.endsWith("/" + item.id));
    return Response.json({ cleared: true });
  });
  vi.stubGlobal("fetch", fetch);
  const router = createRouter({
    routeTree: createRootRoute({ component: BrowserSettingsPage }),
    history: createMemoryHistory({ initialEntries: ["/"] }),
  });
  renderWithTopbar(
    <UIProvider skipAnimations reducedMotion="never">
      <RouterProvider router={router} />
    </UIProvider>
  );
  return { writes, previewReads, user: userEvent.setup(), policyReads: () => policyReads };
}

describe("BrowserSettingsPage", () => {
  it("Should re-verify Chromium and limit the CompozyOS profile to 24 named browser profiles", async () => {
    const { user, writes } = renderPage({ named: 24 });
    const verify = await screen.findByRole("button", { name: "Verify installation" });
    expect(screen.getByRole("group", { name: "Chromium" })).toContainElement(verify);
    await user.click(verify);
    await waitFor(() => expect(writes[0]?.path).toBe("/api/browser/engine/install"));
    expect(screen.queryByRole("combobox", { name: "Workspace" })).toBeNull();
    expect(screen.getByText("24 / 24")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Create profile" })).toBeDisabled();
    expect(screen.queryByRole("button", { name: "Delete Default" })).toBeNull();
    expect(screen.getByText("Incognito")).toBeInTheDocument();
  });

  it.each([
    { named: 23, full: false },
    { named: 24, full: true },
  ])(
    "Should not count the profile of the agents with $named named profiles",
    async ({ named, full }) => {
      const { user, writes } = renderPage({ named, agents: true });
      expect(await screen.findByText(named + " / 24")).toBeInTheDocument();
      const create = screen.getByRole("button", { name: "Create profile" });
      if (full) expect(create).toBeDisabled();
      else expect(create).toBeEnabled();
      await user.click(screen.getByRole("button", { name: "Delete Agents" }));
      await user.click(await screen.findByRole("button", { name: "Delete profile" }));
      await waitFor(() =>
        expect(writes[0]).toMatchObject({
          method: "DELETE",
          path: profilePath + "/compozy_agents",
        })
      );
    }
  );

  it("Should translate the names of the built-in profiles in their rows and as import destinations", async () => {
    const previous = getLocalePreference();
    const { user } = renderPage({ agents: true });
    try {
      await screen.findByRole("button", { name: "Delete Agents" });
      expect(screen.getAllByText("Default")).not.toHaveLength(0);
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("button", { name: "Excluir Agentes" })).toBeEnabled();
      expect(screen.queryByText("Default")).toBeNull();
      await user.click(
        screen.getByRole("button", { name: "Importar cookies de outro navegador…" })
      );
      await user.click(await screen.findByRole("combobox", { name: "Perfil do navegador" }));
      expect(await screen.findByRole("option", { name: "Agentes" })).toBeInTheDocument();
      expect(screen.getByRole("option", { name: "Padrão" })).toBeInTheDocument();
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should persist a profile and require confirmation before deletion", async () => {
    const { user, writes } = renderPage();
    await user.click(await screen.findByRole("button", { name: "Create profile" }));
    await user.type(screen.getByRole("textbox", { name: "Profile name" }), "staging");
    await user.click(screen.getByRole("button", { name: "Create" }));
    await user.click(await screen.findByRole("button", { name: "Delete staging" }));
    expect(writes).toHaveLength(1);
    expect(writes[0]).toMatchObject({
      path: profilePath,
      method: "POST",
      body: { id: "staging", name: "staging" },
    });
    expect(writes[0].params.get("profile")).toBe("work");
    await user.click(await screen.findByRole("button", { name: "Delete profile" }));
    await waitFor(() =>
      expect(writes[1]).toMatchObject({ method: "DELETE", path: profilePath + "/staging" })
    );
  });

  it("Should preview the selected profile once and leave its tabs intact on Cancel", async () => {
    const { user, writes, previewReads } = renderPage({
      preview: { ...clearPreview, id: "qa-0", affected_tabs: 2 },
    });
    const controls = await screen.findAllByRole("button", { name: "Clear cookies and cache" });
    expect(previewReads).toHaveLength(0);
    await user.click(controls[1]);
    const dialog = await screen.findByRole("dialog", { name: "Clear browser data?" });
    await within(dialog).findByText(/This closes 2 tabs in qa-0/);
    expect(within(dialog).getByRole("button", { name: "Clear data" })).toBeEnabled();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(previewReads).toEqual([profilePath + "/qa-0/clear-preview?profile=work"]);
    expect(writes).toHaveLength(0);
  });

  it("Should require confirmation before clearing a profile with no tabs", async () => {
    const { user, writes, previewReads } = renderPage();
    const controls = await screen.findAllByRole("button", { name: "Clear cookies and cache" });
    await user.click(controls[0]);
    const dialog = await screen.findByRole("dialog");
    await within(dialog).findByText(/This closes 0 tabs in Default/);
    expect(previewReads).toEqual([profilePath + "/default/clear-preview?profile=work"]);
    expect(writes).toHaveLength(0);
    await user.click(within(dialog).getByRole("button", { name: "Clear data" }));
    await waitFor(() =>
      expect(writes[0]).toMatchObject({ method: "POST", path: profilePath + "/default/clear" })
    );
    expect(writes).toHaveLength(1);
    expect(writes[0].params.get("profile")).toBe("work");
  });

  it("Should prevent clearing when the preview reports an active monitor", async () => {
    const { user, writes } = renderPage({
      preview: { ...clearPreview, affected_tabs: 1, blockers: ["monitor"] },
    });
    const controls = await screen.findAllByRole("button", { name: "Clear cookies and cache" });
    await user.click(controls[0]);
    const dialog = await screen.findByRole("dialog");
    await within(dialog).findByText(/Stop the active browser monitor/);
    expect(within(dialog).getByRole("button", { name: "Clear data" })).toBeDisabled();
    expect(writes).toHaveLength(0);
  });

  it("Should reject paths and wildcards and delete the last exact origin", async () => {
    const { user, writes } = renderPage();
    const input = await screen.findByPlaceholderText("https://staging.example.com");
    expect(screen.getByRole("link", { name: "New browser secret" })).toHaveAttribute(
      "href",
      "/vault?namespace=browser"
    );
    const approve = screen.getByRole("button", { name: "Approve origin" });
    for (const value of ["https://*.example.com", "https://example.com/path"]) {
      fireEvent.change(input, { target: { value } });
      expect(approve).toBeDisabled();
    }
    fireEvent.change(input, { target: { value: "https://example.com" } });
    await user.click(approve);
    const remove = await screen.findByRole("button", { name: "Remove" });
    expect(screen.getByRole("group", { name: "https://example.com" })).toContainElement(remove);
    await waitFor(() => expect(remove).toBeEnabled());
    await user.click(remove);
    expect(writes[0]).toMatchObject({
      method: "PUT",
      path: policiesPath,
      body: { ref, allowed_origins: ["https://example.com"] },
    });
    await waitFor(() => expect(writes[1]?.params.get("ref")).toBe(ref));
    expect(writes[1].method).toBe("DELETE");
  });

  it("Should group Browser settings by task with the engine last", async () => {
    renderPage({ disabled: true });
    await screen.findByRole("combobox", { name: "Search engine" });
    const groups = [
      "Sleep and control",
      "General",
      "New tabs",
      "Profiles and sign-ins",
      "Site access",
      "Journal",
      "Remote computers",
      "Engine",
    ].map(name => screen.getAllByText(name)[0]!);
    for (const [index, group] of groups.entries())
      if (index > 0)
        expect(
          groups[index - 1]!.compareDocumentPosition(group) & Node.DOCUMENT_POSITION_FOLLOWING
        ).toBeTruthy();
  });

  it("Should save valid preferences against the loaded revision and keep unrelated settings", async () => {
    const { user, writes } = renderPage({ disabled: true });
    const search = await screen.findByRole("combobox", { name: "Search engine" });
    const importCookies = screen.getByRole("button", { name: /Import cookies from/ });
    expect(screen.getByRole("group", { name: "Import cookies" })).toContainElement(importCookies);
    expect(importCookies).toBeDisabled();
    await user.click(search);
    await user.click(await screen.findByRole("option", { name: "Custom" }));
    expect(screen.getByTestId("settings-page-browser-save")).toBeDisabled();
    fireEvent.change(screen.getByPlaceholderText("https://search.example/?q=%s"), {
      target: { value: "https://example.com/?q=%s" },
    });
    await user.click(screen.getByTestId("settings-page-browser-save"));
    await waitFor(() =>
      expect(writes[0]).toMatchObject({
        method: "PATCH",
        body: {
          expected_revision: "r1",
          config: {
            terminal: settingsGeneralSectionFixture.config.terminal,
            browser: { search_engine: "custom", cookie_import_enabled: false },
          },
        },
      })
    );
  });

  it("Should save changed sleep and control times and reject a time out of range", async () => {
    const { user, writes } = renderPage();
    const control = await screen.findByRole("spinbutton", { name: "Your control ends after" });
    const finished = screen.getByRole("spinbutton", { name: "Finished agents' tabs sleep after" });
    expect(screen.getByRole("spinbutton", { name: "Unused tabs sleep after" })).toHaveValue(30);
    fireEvent.change(control, { target: { value: "2" } });
    expect(screen.getByText("Enter a value from 5 to 3,600 s.")).toBeVisible();
    const save = screen.getByTestId("settings-page-browser-save");
    expect(save).toBeDisabled();
    fireEvent.change(control, { target: { value: "45" } });
    fireEvent.change(finished, { target: { value: "0" } });
    await user.click(save);
    await waitFor(() =>
      expect(writes[0]).toMatchObject({
        body: {
          config: {
            browser: {
              idle_tab_timeout: "30m0s",
              finished_tab_timeout: "0s",
              human_control_timeout: "45s",
            },
          },
        },
      })
    );
  });

  it("Should keep failed origin policies visible until the operator retries", async () => {
    const { user, policyReads } = renderPage({ policyOutage: true });
    const retry = await screen.findByRole("button", { name: "Retry" });
    expect(policyReads()).toBe(1);
    await user.click(retry);
    await screen.findByRole("group", { name: "Chromium" });
    await waitFor(() => expect(screen.queryByRole("button", { name: "Retry" })).toBeNull());
    expect(policyReads()).toBe(2);
  });

  it("Should hide operator actions from viewers", async () => {
    renderPage({ viewer: true });
    await screen.findByText("Only operators can change browser settings.");
    expect(screen.queryByRole("button", { name: "Create profile" })).toBeNull();
    expect(screen.queryByRole("button", { name: /Import cookies from/ })).toBeNull();
    expect(screen.queryByRole("link", { name: "New browser secret" })).toBeNull();
  });

  it.each([false, true])("Should require consent before one import with denied=%s", async deny => {
    const { user, writes } = renderPage({ deny });
    await user.click(await screen.findByRole("button", { name: /Import cookies from/ }));
    const source = await screen.findByRole("combobox", { name: "Browser and profile" });
    await user.click(source);
    expect(await screen.findByRole("option", { name: /Edge/ })).toHaveAttribute(
      "aria-disabled",
      "true"
    );
    await user.click(screen.getByRole("option", { name: "Chrome · Fixture" }));
    const destination = screen.getByRole("combobox", { name: "Browser profile" });
    expect(within(destination).queryByRole("option", { name: "Incognito" })).toBeNull();
    await user.click(destination);
    await user.click(await screen.findByRole("option", { name: "qa-0" }));
    const host = screen.getByPlaceholderText("example.com");
    fireEvent.change(host, { target: { value: "https://example.com" } });
    expect(screen.getByRole("button", { name: "Review import" })).toBeDisabled();
    fireEvent.change(host, { target: { value: "example.com" } });
    await user.click(screen.getByRole("button", { name: "Review import" }));
    expect(screen.getByText(/expires after 60 seconds/)).toBeVisible();
    expect(writes).toHaveLength(0);
    await user.click(screen.getByRole("button", { name: "Allow and import" }));
    if (deny) expect(await screen.findByText(/Keychain denied access/)).toBeVisible();
    else expect(await screen.findByText(/4 cookies imported/)).toBeVisible();
    const selection = {
      source: "chrome",
      source_profile: "work-source",
      host_filter: "example.com",
    };
    expect(writes.map(({ path, body }) => ({ path, body }))).toEqual([
      { path: profilePath + "/qa-0/cookies/import", body: { ...selection, confirm: true } },
      {
        path: profilePath + "/qa-0/cookies/import",
        body: { ...selection, import_consent_id: "grant" },
      },
    ]);
  });

  it("Should scope the remote consent and batch to the same computer and destination", async () => {
    const api = browserSettingsApi({
      computerId: "studio",
      profile: "work",
    });
    const fetch = vi
      .fn()
      .mockResolvedValueOnce(Response.json({ import_consent_id: "grant" }))
      .mockResolvedValueOnce(
        Response.json({ imported_count: 1, skipped_count: 0, skipped_hosts: [] })
      );
    vi.stubGlobal("fetch", fetch);
    await api.importCookies(
      "qa-0",
      { source: "chrome", source_profile: "fixture" },
      new AbortController().signal
    );
    const path = "/c/studio" + profilePath + "/qa-0";
    expect(fetch.mock.calls.map(([url]) => url)).toEqual([
      path + "/cookies/import?profile=work",
      path + "/cookies/import-batch?profile=work",
    ]);
  });
});
