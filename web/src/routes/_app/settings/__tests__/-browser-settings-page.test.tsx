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
import { toast, UIProvider } from "@compozy/ui";
import type { OperationResponse } from "@/lib/api-contract";
import { renderWithTopbar } from "@/test/render-with-topbar";
import { settingsGeneralSectionFixture } from "@/systems/settings/mocks/fixtures";
import {
  importedLoginStatusFixture,
  LOGIN_BROWSERS,
  LOGIN_SOURCES,
  loginSitesFixture,
  loginStatusFixture,
} from "@/systems/browser/mocks/browser-login-import";
import { browserStatusFixture } from "@/systems/browser/mocks/browser-wire-fixtures";
import type { BrowserLoginImportStatus, BrowserLoginRemoval } from "@/systems/browser/types";
import { BrowserSettingsPage } from "../-browser-settings-page";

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
  vi.restoreAllMocks();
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
const clearPreview: OperationResponse<"browserProfileClearPreviewForProfile", 200> = {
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
const loginsPath = "/api/browser/logins";
const removal: BrowserLoginRemoval = {
  removed_sites: 42,
  failed_destinations: [],
  waiting_destinations: [],
};
const agentsJar = { browser_profile: "compozy_agents", runtime: "headless" } as const;
const desktopJar = { browser_profile: "default", runtime: "desktop" } as const;

function renderPage({
  named = 1,
  agents = false,
  viewer = false,
  disabled = false,
  policyOutage = false,
  preview = clearPreview,
  logins = loginStatusFixture(),
  imported,
  removed = [],
  retried = [],
  siteReads = [],
  promptRequired = false,
}: {
  named?: number;
  agents?: boolean;
  viewer?: boolean;
  disabled?: boolean;
  policyOutage?: boolean;
  preview?: typeof clearPreview;
  logins?: BrowserLoginImportStatus;
  /** The status after an import on this page. Without it, the status stays. */
  imported?: BrowserLoginImportStatus;
  /** The answers to each full removal. */
  removed?: BrowserLoginRemoval[];
  /** The answers to each retry of the open removals. */
  retried?: BrowserLoginRemoval[];
  /** Each read of the site list waits for the next of these. */
  siteReads?: Promise<void>[];
  /** A change of the import needs the announced macOS prompt. */
  promptRequired?: boolean;
} = {}) {
  let profiles = [
    { ...profile("default"), name: "Default" },
    ...(agents ? [{ ...profile("compozy_agents"), name: "Agents" }] : []),
    ...Array.from({ length: named }, (_, i) => profile("qa-" + i)),
  ];
  let policyReads = 0;
  let policies: OperationResponse<"browserVaultPoliciesForProfile", 200>["policies"] = [];
  let config = {
    ...settingsGeneralSectionFixture.config,
    native_apps_enabled: true,
    browser: { ...browser, cookie_import_enabled: !disabled },
  };
  const writes: { path: string; method: string; params: URLSearchParams; body: unknown }[] = [];
  const previewReads: string[] = [];
  let status = logins;
  let chosenSites: string[] | null = null;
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
      } satisfies OperationResponse<"browserProfilesForProfile", 200>);
    }
    if (path === policiesPath) {
      if (method === "GET" && ++policyReads === 1 && policyOutage)
        return Response.json({ code: "unavailable" }, { status: 503 });
      if (viewer) return Response.json({ code: "remote_scope_denied" }, { status: 403 });
      if (method === "PUT") {
        const policy: OperationResponse<"browserVaultPutForProfile", 200> = {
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
          "browserVaultDeleteForProfile",
          200
        >);
      }
      return Response.json({ policies });
    }
    if (path === "/api/vault/secrets" && url.searchParams.get("namespace") === "browser")
      return Response.json({ secrets: [{ ref, namespace: "browser" }] });
    if (path === loginsPath + "/source-profiles")
      return Response.json({ source_profiles: LOGIN_SOURCES.slice(0, 1) });
    if (path === loginsPath + "/sites") {
      await siteReads.shift();
      const sites = loginSitesFixture(3).map(item => ({
        ...item,
        selected: chosenSites?.includes(item.site) ?? true,
      }));
      return Response.json({ sites });
    }
    if (path === loginsPath + "/import") {
      chosenSites = body.sites;
      status = imported ?? status;
    }
    if (path.startsWith(loginsPath)) {
      if (method === "PATCH" && promptRequired && !body.prompt_announced)
        return Response.json({ code: "browser_login_import_prompt_required" }, { status: 409 });
      if (method === "DELETE") {
        const retries = url.searchParams.get("outstanding") === "true";
        const answer = (retries ? retried : removed).shift() ?? removal;
        const open = [...answer.waiting_destinations, ...answer.failed_destinations];
        // A retry changes no import. Without an open page a jar keeps the result of its last try.
        status = {
          ...(retries ? status : loginStatusFixture({ offer: false })),
          removing_destinations: open,
          failed_destinations: retries
            ? status.failed_destinations?.filter(jar => open.includes(jar))
            : answer.failed_destinations,
        };
        return Response.json(answer);
      }
      return Response.json({ ...status, enabled: config.browser.cookie_import_enabled });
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

  it("Should translate the names of the built-in profiles in their rows and as login destinations", async () => {
    const previous = getLocalePreference();
    renderPage({ agents: true });
    try {
      await screen.findByRole("button", { name: "Delete Agents" });
      expect(screen.getAllByText("Default")).not.toHaveLength(0);
      expect(await screen.findByText(/The logins go to Default and Agents\./)).toBeInTheDocument();
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("button", { name: "Excluir Agentes" })).toBeEnabled();
      expect(screen.queryByText("Default")).toBeNull();
      expect(screen.getByText(/Os logins vão para Padrão e Agentes\./)).toBeInTheDocument();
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
    // The daemon refuses a desktop app key from another computer.
    expect(JSON.stringify(writes[0]?.body)).not.toContain("native_apps_");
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
    expect(screen.queryByText("Browser logins")).toBeNull();
    expect(screen.queryByRole("link", { name: "New browser secret" })).toBeNull();
  });

  it("Should offer the import of the browser logins after the operator turns it on", async () => {
    const { user } = renderPage({ disabled: true });
    expect(await screen.findByText("The import is off on this computer.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Import from Chrome" })).toBeNull();
    await user.click(screen.getByRole("switch", { name: "Browser login import" }));
    await user.click(screen.getByTestId("settings-page-browser-save"));
    expect(await screen.findByRole("button", { name: "Import from Chrome" })).toBeEnabled();
  });

  it("Should show the source, the sites, the last sync and the sync switch of an active import", async () => {
    const { user, writes } = renderPage({ logins: importedLoginStatusFixture() });
    expect(
      await screen.findByText(/^Chrome \/ Northstar · 42 sites · Last sync /)
    ).toBeInTheDocument();
    const sync = screen.getByRole("switch", { name: "Keep in sync" });
    expect(sync).toBeChecked();
    expect(screen.queryByRole("button", { name: "Import from Chrome" })).toBeNull();
    await user.click(sync);
    await waitFor(() =>
      expect(writes).toMatchObject([
        { method: "PATCH", path: loginsPath, body: { keep_in_sync: false } },
      ])
    );
    expect(writes[0]?.params.get("profile")).toBe("work");
  });

  it("Should name Dia in each text of an import from Dia", async () => {
    const { user } = renderPage({
      logins: importedLoginStatusFixture({
        source: "dia",
        sources: LOGIN_BROWSERS,
        state: "paused",
        paused_reason: "file_access",
      }),
    });
    expect(await screen.findByText(/^Dia \/ Northstar · 42 sites/)).toBeInTheDocument();
    expect(screen.getByText(/Turn on Dia for CompozyOS/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Remove imported logins" }));
    const dialog = await screen.findByRole("dialog", { name: "Remove imported logins?" });
    expect(dialog).toHaveTextContent("Dia does not change.");
    expect(screen.queryByText(/Google Chrome/)).toBeNull();
  });

  it.each([
    ["key_access", /has no access to the Chrome key/, "Allow sync"],
    ["key_lost", /The macOS keychain was reset/, "Import from Chrome"],
    ["key_locked", /The macOS keychain is locked/, null],
    ["protection_missing", /cannot protect the imported logins/, null],
    ["source_missing", /The Chrome profile Northstar does not exist/, "Try again"],
    ["format_unknown", /needs an update to read this version of Chrome/, "Try again"],
    ["file_access", /macOS does not let CompozyOS read Chrome/, "Try again"],
  ] as const)(
    "Should show why the sync is paused for %s, with only its own action",
    async (paused_reason, reason, action) => {
      const { user, writes } = renderPage({
        logins: importedLoginStatusFixture({
          state: "paused",
          paused_reason,
          needs_macos_prompt: paused_reason === "key_access" || paused_reason === "key_lost",
        }),
      });
      expect(await screen.findByText("The sync is paused")).toBeInTheDocument();
      expect(screen.getByText(reason)).toBeInTheDocument();
      for (const name of ["Allow sync", "Import from Chrome", "Try again"])
        if (name !== action) expect(screen.queryByRole("button", { name })).toBeNull();
      const settings = screen.queryByRole("button", { name: "Open System Settings" });
      expect(settings?.getAttribute("href")).toBe(
        paused_reason === "file_access"
          ? "x-apple.systempreferences:com.apple.preference.security?Privacy_FilesAndFolders"
          : undefined
      );
      // The operator reads the notice before each click that can open the macOS prompt.
      const asks = action === "Allow sync" || action === "Import from Chrome";
      expect(screen.queryAllByText(/^macOS will ask once/)).toHaveLength(asks ? 1 : 0);
      if (!action) return;
      await user.click(screen.getByRole("button", { name: action }));
      const expected = {
        "Allow sync": {
          method: "PATCH",
          path: loginsPath,
          body: { keep_in_sync: true, prompt_announced: true, source: "chrome" },
        },
        "Try again": { method: "PATCH", path: loginsPath, body: { keep_in_sync: true } },
        "Import from Chrome": {
          method: "POST",
          path: loginsPath + "/import",
          body: {
            source: "chrome",
            source_profile: "Default",
            sites: null,
            prompt_announced: true,
          },
        },
      }[action];
      await waitFor(() => expect(writes).toMatchObject([expected]));
    }
  );

  it("Should keep the link to the macOS settings when a retry needs the macOS prompt", async () => {
    const { user } = renderPage({
      logins: importedLoginStatusFixture({ state: "paused", paused_reason: "file_access" }),
      promptRequired: true,
    });
    await user.click(await screen.findByRole("button", { name: "Try again" }));
    expect(await screen.findByRole("button", { name: "Allow sync" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Open System Settings" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
  });

  it.each([[false], [undefined]])(
    "Should let the operator choose the sites again after a lost key when all_sites is %s",
    async all_sites => {
      const { user, writes } = renderPage({
        logins: importedLoginStatusFixture({
          state: "paused",
          paused_reason: "key_lost",
          all_sites,
        }),
      });
      await user.click(await screen.findByRole("button", { name: "Import from Chrome" }));
      const dialog = await screen.findByRole("dialog", { name: "Choose sites" });
      expect(await within(dialog).findByRole("button", { name: "Import 3 sites" })).toBeEnabled();
      expect(writes.map(({ path }) => path)).toEqual([loginsPath + "/source-profiles"]);
    }
  );

  it("Should read the sites again at each opening, so a cleared site does not return", async () => {
    let answer = () => {};
    const held = new Promise<void>(resolve => {
      answer = resolve;
    });
    const { user, writes } = renderPage({
      logins: importedLoginStatusFixture(),
      siteReads: [Promise.resolve(), held],
    });
    await user.click(await screen.findByRole("button", { name: "Choose sites" }));
    const first = await screen.findByRole("dialog", { name: "Choose sites" });
    expect(await within(first).findByRole("button", { name: "Import 3 sites" })).toBeEnabled();
    fireEvent.change(within(first).getByRole("searchbox", { name: "Search sites" }), {
      target: { value: "site-1.example" },
    });
    await user.click(within(first).getByRole("checkbox", { name: "Select all" }));
    await user.click(within(first).getByRole("button", { name: "Import 2 sites" }));
    await waitFor(() => expect(first).not.toBeInTheDocument());
    expect(writes.at(-1)).toMatchObject({
      path: loginsPath + "/import",
      body: { sites: ["site-2.example", "site-3.example"] },
    });

    await user.click(await screen.findByRole("button", { name: "Choose sites" }));
    const second = await screen.findByRole("dialog", { name: "Choose sites" });
    expect(await within(second).findByText("Loading sites")).toBeInTheDocument();
    expect(within(second).getByRole("button", { name: /^Import/ })).toBeDisabled();
    answer();
    expect(await within(second).findByRole("button", { name: "Import 2 sites" })).toBeEnabled();
  });

  it("Should ask for the access to Dia for an import from Dia, also if only Chrome is installed", async () => {
    const { user, writes } = renderPage({
      logins: importedLoginStatusFixture({
        source: "dia",
        sources: LOGIN_BROWSERS.filter(({ id }) => id === "chrome"),
        state: "paused",
        paused_reason: "key_access",
        needs_macos_prompt: true,
      }),
    });
    expect(await screen.findByText(/^macOS will ask once for access to Dia/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Allow sync" }));
    await waitFor(() => expect(writes[0]?.body).toMatchObject({ source: "dia" }));
  });

  it("Should ask for the access to the current import after an import from a different browser failed", async () => {
    // The answer keeps the import from Chrome, the same as after a failure.
    const { user, writes } = renderPage({
      logins: importedLoginStatusFixture({
        sources: LOGIN_BROWSERS,
        state: "paused",
        paused_reason: "key_access",
        needs_macos_prompt: true,
      }),
    });
    await user.click(await screen.findByRole("button", { name: "Choose sites" }));
    const dialog = await screen.findByRole("dialog", { name: "Choose sites" });
    await within(dialog).findByRole("button", { name: "Import 3 sites" });
    await user.click(within(dialog).getByRole("combobox", { name: "Source browser" }));
    await user.click(await screen.findByRole("option", { name: "Dia" }));
    await user.click(await within(dialog).findByRole("button", { name: "Import 3 sites" }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(writes.at(-1)).toMatchObject({ path: loginsPath + "/import", body: { source: "dia" } });

    expect(screen.getByText(/^macOS will ask once for access to Chrome/)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Allow sync" }));
    await waitFor(() =>
      expect(writes.at(-1)).toMatchObject({ method: "PATCH", body: { source: "chrome" } })
    );
  });

  it.each([
    ["key_access", "Allow sync"],
    ["key_lost", "Import from Chrome"],
  ] as const)(
    "Should name no browser to a daemon that lists none when the sync is paused for %s",
    async (paused_reason, action) => {
      const { user, writes } = renderPage({
        logins: importedLoginStatusFixture({
          sources: undefined,
          state: "paused",
          paused_reason,
          needs_macos_prompt: true,
        }),
      });
      await user.click(await screen.findByRole("button", { name: action }));
      await waitFor(() =>
        expect(writes.at(-1)).toMatchObject({ body: { prompt_announced: true } })
      );
      expect(writes.at(-1)?.body).not.toHaveProperty("source");
    }
  );

  it("Should open with the current import again after a different browser was not imported", async () => {
    const { user, writes } = renderPage({
      logins: importedLoginStatusFixture({ sources: LOGIN_BROWSERS }),
    });
    await user.click(await screen.findByRole("button", { name: "Choose sites" }));
    const first = await screen.findByRole("dialog", { name: "Choose sites" });
    await within(first).findByRole("button", { name: "Import 3 sites" });
    await user.click(within(first).getByRole("combobox", { name: "Source browser" }));
    await user.click(await screen.findByRole("option", { name: "Dia" }));
    await waitFor(() => expect(writes.at(-1)?.params.get("source")).toBe("dia"));
    await user.click(within(first).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(first).not.toBeInTheDocument());

    await user.click(screen.getByRole("button", { name: "Choose sites" }));
    const second = await screen.findByRole("dialog", { name: "Choose sites" });
    expect(await within(second).findByRole("button", { name: "Import 3 sites" })).toBeEnabled();
    expect(within(second).getByRole("combobox", { name: "Source browser" })).toHaveTextContent(
      "Chrome"
    );
  });

  it.each([
    ["everywhere", [], null],
    ["with a browser that failed", [agentsJar], /Could not remove the imported logins from Agents/],
  ] as const)(
    "Should remove the imported logins %s only after a confirmation",
    async (_name, failed, warning) => {
      const { user, writes } = renderPage({
        logins: importedLoginStatusFixture(),
        removed: [{ ...removal, failed_destinations: [...failed] }],
      });
      await user.click(await screen.findByRole("button", { name: "Remove imported logins" }));
      const dialog = await screen.findByRole("dialog", { name: "Remove imported logins?" });
      expect(writes).toHaveLength(0);
      await user.click(within(dialog).getByRole("button", { name: "Remove imported logins" }));
      await waitFor(() => expect(dialog).not.toBeInTheDocument());
      expect(writes).toMatchObject([{ method: "DELETE", path: loginsPath }]);
      expect(writes[0]?.params.has("outstanding")).toBe(false);
      expect(await screen.findByRole("button", { name: "Import from Chrome" })).toBeEnabled();
      if (warning) expect(screen.getByText(warning)).toBeInTheDocument();
      else expect(screen.queryByText(/Could not remove/)).toBeNull();
    }
  );

  it.each([
    [
      "that a browser refused",
      [desktopJar, agentsJar],
      [agentsJar],
      /^Default \(this computer\) and Agents: no page was open/,
      [
        /^Default \(this computer\): the browser deletes the removed logins/,
        /^Could not remove the imported logins from Agents\.$/,
      ],
    ],
    [
      "that no browser refused since the start",
      [agentsJar],
      [],
      /^Agents: no page was open/,
      [/^Agents: the browser deletes the removed logins/],
    ],
  ] as const)(
    "Should finish only an open removal %s with Try again, so a later import stays",
    async (_name, removing, failed, unreached, notes) => {
      const success = vi.spyOn(toast, "success");
      const { user, writes } = renderPage({
        logins: importedLoginStatusFixture({
          waiting_destinations: [agentsJar],
          removing_destinations: [...removing],
          failed_destinations: [...failed],
        }),
        retried: [{ ...removal, waiting_destinations: [...removing] }, removal],
      });
      expect(await screen.findByText(/^Agents: the imported logins arrive/)).toBeInTheDocument();
      for (const note of notes) expect(screen.getByText(note)).toBeInTheDocument();

      await user.click(screen.getByRole("button", { name: "Try again" }));
      expect(await screen.findByText(unreached)).toBeInTheDocument();
      for (const note of notes) expect(screen.getByText(note)).toBeInTheDocument();
      expect(success).not.toHaveBeenCalled();

      await user.click(screen.getByRole("button", { name: "Try again" }));
      await waitFor(() =>
        expect(success).toHaveBeenCalledExactlyOnceWith("Imported logins removed")
      );
      expect(screen.queryByRole("button", { name: "Try again" })).toBeNull();
      for (const note of notes) expect(screen.queryByText(note)).toBeNull();
      expect(screen.getByRole("switch", { name: "Keep in sync" })).toBeChecked();
      expect(writes.map(({ method, path }) => [method, path])).toEqual([
        ["DELETE", loginsPath],
        ["DELETE", loginsPath],
      ]);
      for (const { params } of writes) expect(params.get("outstanding")).toBe("true");
    }
  );

  it("Should name each browser of a second removal after a retry of the first one", async () => {
    const { user } = renderPage({
      logins: importedLoginStatusFixture(),
      imported: importedLoginStatusFixture({ removing_destinations: [desktopJar] }),
      removed: [
        { ...removal, waiting_destinations: [desktopJar] },
        { ...removal, waiting_destinations: [desktopJar, agentsJar] },
      ],
      retried: [{ ...removal, waiting_destinations: [desktopJar] }],
    });
    async function remove() {
      await user.click(await screen.findByRole("button", { name: "Remove imported logins" }));
      const dialog = await screen.findByRole("dialog", { name: "Remove imported logins?" });
      await user.click(within(dialog).getByRole("button", { name: "Remove imported logins" }));
      await waitFor(() => expect(dialog).not.toBeInTheDocument());
    }
    await remove();
    const first = /^Default \(this computer\): the browser deletes the removed logins/;
    expect(await screen.findByText(first)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText(/no page was open/)).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Import from Chrome" }));
    await remove();
    const second = /^Default \(this computer\) and Agents: the browser deletes the removed logins/;
    expect(await screen.findByText(second)).toBeInTheDocument();
    expect(screen.queryByText(/no page was open/)).toBeNull();
  });
});
