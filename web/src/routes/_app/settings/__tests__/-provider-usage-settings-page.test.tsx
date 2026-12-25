// Suite: Settings › Provider usage route page (UT-066)
// Invariant: a provider switch saves `provider_usage.providers.<id>.enabled`
// with the whole config through PATCH /api/settings/provider-usage; a rejected
// apply shows the daemon's message and keeps the draft; Antigravity offers credential access on
// every supported host, while Claude asks for a new grant on macOS; the feature switch hides the cadence but providers stay
// editable; aliases eligible by config are listed with their collector family's logo.
// Boundary IN: the route page, its page hook, and the settings/usage adapters
// over a stubbed `fetch`. Boundary OUT: the router (only route matching).
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";
import type { ProviderUsageEnvelope } from "@/systems/provider-usage";
import { codexOkTarget, usageEnvelope } from "@/systems/provider-usage/mocks";
import { resetProfileViews } from "@/systems/profiles";
import type { SettingsProviderUsageSection } from "@/systems/settings";

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useMatchRoute: () => () => false,
}));

import { ProviderUsageSettingsPage } from "../-provider-usage-settings-page";

const SECTION: SettingsProviderUsageSection = {
  section: "provider-usage",
  scope: "user",
  available_scopes: ["user"],
  keychain_supported: false,
  config: {
    enabled: true,
    refresh_interval: "5m0s",
    providers: { cursor: { enabled: false } },
  },
};

const PROVIDERS = {
  providers: [
    { name: "codex", settings: {} },
    { name: "cursor", settings: { display_name: "Cursor" } },
    { name: "opencode", settings: { display_name: "OpenCode" } },
  ],
};

// Aliases: one per eligibility rule. Ineligible ones must not be listed.
const ALIAS_PROVIDERS = {
  providers: [
    ...PROVIDERS.providers,
    {
      name: "claude-mm1",
      settings: {
        display_name: "Claude (mm1)",
        runtime_provider: "claude",
        auth_mode: "native_cli",
      },
    },
    { name: "claude-keyed", settings: { runtime_provider: "claude", auth_mode: "bound_secret" } },
    { name: "orphan", settings: { runtime_provider: "unknown-runtime" } },
    {
      name: "openrouter-team",
      settings: {
        runtime_provider: "openrouter",
        credential_slots: [
          { name: "token", target_env: "OPENROUTER_API_KEY", secret_ref: "env:T", required: true },
        ],
      },
    },
    {
      name: "openrouter-alt",
      settings: {
        runtime_provider: "openrouter",
        auth_mode: "bound_secret",
        credential_slots: [
          {
            name: "api_key",
            target_env: "OPENROUTER_API_KEY",
            secret_ref: "env:K",
            required: true,
          },
        ],
      },
    },
  ],
};

const NOW = Date.now();

interface Daemon {
  /** The shell's remembered profile. */
  activeProfile?: string;
  /** The profile-selection answer; held back to keep that read pending, or one per read. */
  profileSelection?: Promise<Response> | (() => Response);
  /** The configured-providers answer; held back to keep that read pending, or one per read. */
  providers?: Promise<Response> | (() => Response);
  section: SettingsProviderUsageSection;
  usage: ProviderUsageEnvelope;
  patch: (body: unknown) => Response;
}

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

const APPLIED = {
  section: "provider-usage",
  scope: "user",
  write_target: "user",
  restart_required: false,
  warnings: [],
};

function serve(daemon: Daemon) {
  vi.mocked(globalThis.fetch).mockImplementation(async input => {
    const request = input as Request;
    const { pathname } = new URL(request.url);
    if (pathname === "/api/settings/provider-usage") {
      return request.method === "PATCH"
        ? daemon.patch(await request.clone().json())
        : json(daemon.section);
    }
    if (pathname === "/api/settings/providers") {
      return typeof daemon.providers === "function"
        ? daemon.providers()
        : (daemon.providers ?? json(PROVIDERS));
    }
    if (pathname === "/api/profiles/selection") {
      if (typeof daemon.profileSelection === "function") {
        return daemon.profileSelection();
      }
      if (daemon.profileSelection) {
        return daemon.profileSelection.then(response => response.clone());
      }
      return json([{ scope: "global", profile: daemon.activeProfile ?? "default" }]);
    }
    if (pathname === "/api/provider-usage") return json(daemon.usage);
    // The apply-record reader behind the restart notice: nothing pending.
    if (pathname === "/api/settings/apply") return json({ entries: [] });
    return json({ error: "not found", code: "not_found" }, 404);
  });
}

function patchBodies(): Promise<unknown[]> {
  return Promise.all(
    vi
      .mocked(globalThis.fetch)
      .mock.calls.map(([input]) => input as Request)
      .filter(request => request.method === "PATCH")
      .map(request => request.clone().json())
  );
}

function renderPage(daemon: Partial<Daemon> = {}) {
  serve({
    activeProfile: daemon.activeProfile,
    profileSelection: daemon.profileSelection,
    providers: daemon.providers,
    section: daemon.section ?? SECTION,
    usage: daemon.usage ?? usageEnvelope([codexOkTarget(NOW)], {}, NOW),
    patch: daemon.patch ?? (() => json(APPLIED)),
  });
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <UIProvider reducedMotion="never" skipAnimations>
        <ProviderUsageSettingsPage />
      </UIProvider>
    </QueryClientProvider>
  );
}

beforeEach(() => {
  resetProfileViews();
  vi.stubGlobal("fetch", vi.fn());
});

afterEach(() => {
  // Unmount before clearing profileViewStore so a still-mounted useActiveProfileView
  // effect cannot re-enter the previous test's cached profile into the store.
  cleanup();
  resetProfileViews();
  vi.unstubAllGlobals();
});

describe("ProviderUsageSettingsPage", () => {
  it("Should explain refresh on open without requiring help or changing the interval", async () => {
    const user = userEvent.setup();
    renderPage();

    const interval = await screen.findByRole("combobox", { name: "Refresh in the background" });
    expect(interval).toHaveAccessibleDescription(/checks for stale data/i);
    expect(screen.getByText(/checks for stale data/i)).toBeVisible();
    expect(screen.queryByText(/select refresh in the popover/i)).not.toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "About background refresh" }));
    const hint = await screen.findByText(/select refresh in the popover/i);
    await user.keyboard("{Escape}");
    await waitFor(() => expect(hint).not.toBeInTheDocument());
    expect(interval).toHaveValue("5m");
    expect(interval).toHaveAccessibleDescription(/checks for stale data/i);
  });

  it("Should save a provider turned off with the whole config (UT-066)", async () => {
    const user = userEvent.setup();
    renderPage();

    const codex = await screen.findByTestId("settings-provider-usage-provider-codex");
    expect(codex).toBeChecked();
    // Named as the usage rows name it, not by the bare provider ID.
    expect(await screen.findByRole("switch", { name: "Codex" })).toBe(codex);
    expect(screen.getByTestId("settings-provider-usage-provider-cursor")).not.toBeChecked();
    expect(screen.queryByTestId("settings-provider-usage-provider-opencode")).toBeNull();
    expect(screen.getByTestId("settings-provider-usage-interval")).toHaveValue("5m");

    await user.click(codex);
    await user.selectOptions(screen.getByTestId("settings-provider-usage-interval"), "10m");
    await user.click(screen.getByTestId("settings-page-provider-usage-save"));

    await waitFor(async () =>
      expect(await patchBodies()).toEqual([
        {
          config: {
            enabled: true,
            refresh_interval: "10m",
            providers: { cursor: { enabled: false }, codex: { enabled: false } },
          },
        },
      ])
    );
    await waitFor(() =>
      expect(screen.getByTestId("settings-page-provider-usage-save-message")).toHaveTextContent(
        /applied/
      )
    );
  });

  // Invariant: the page is one loading area. Its section and the provider list its rows come from
  // arrive together, so the Providers group is never inserted into a page that already rendered.
  it("Should hold the loading shape until the provider list has answered too", async () => {
    let release!: (response: Response) => void;
    const providers = new Promise<Response>(resolve => {
      release = resolve;
    });
    renderPage({ providers });

    const loading = await screen.findByTestId("settings-page-provider-usage-loading");
    expect(loading).toHaveAttribute("aria-busy", "true");
    // The section itself answers at once; the page still waits for the provider list.
    await waitFor(() =>
      expect(
        vi
          .mocked(globalThis.fetch)
          .mock.calls.some(([input]) =>
            (input as Request).url.endsWith("/api/settings/provider-usage")
          )
      ).toBe(true)
    );
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 0));
    });
    expect(screen.getByTestId("settings-page-provider-usage-loading")).toBe(loading);
    expect(screen.queryByTestId("settings-page-provider-usage")).toBeNull();

    release(json(PROVIDERS));

    expect(await screen.findByTestId("settings-provider-usage-provider-codex")).toBeInTheDocument();
    expect(screen.queryByTestId("settings-page-provider-usage-loading")).toBeNull();
    expect(screen.getByTestId("settings-provider-usage-provider-cursor")).toBeInTheDocument();
  });

  it("Should keep collection controls and retry a failed provider list in its section", async () => {
    const user = userEvent.setup();
    let reads = 0;
    renderPage({
      providers: () =>
        ++reads === 1
          ? json({ error: "providers denied", code: "forbidden" }, 403)
          : json(PROVIDERS),
    });

    const error = await screen.findByTestId("settings-provider-usage-providers-error");
    expect(screen.queryByTestId("settings-page-provider-usage-error")).toBeNull();
    expect(screen.getByTestId("settings-provider-usage-enabled")).toBeEnabled();
    await user.click(within(error).getByRole("button", { name: "Try again" }));

    expect(
      await screen.findByTestId("settings-provider-usage-provider-cursor")
    ).toBeInTheDocument();
    expect(screen.queryByTestId("settings-provider-usage-providers-error")).toBeNull();
    expect(reads).toBe(2);
  });

  it("Should keep the draft and show the daemon's message when the apply is rejected", async () => {
    const user = userEvent.setup();
    renderPage({
      patch: () =>
        json(
          {
            error: "provider_usage.providers.codex.enabled: unknown canonical provider ID",
            code: "validation_error",
          },
          400
        ),
    });

    const codex = await screen.findByTestId("settings-provider-usage-provider-codex");
    await user.click(codex);
    await user.click(screen.getByTestId("settings-page-provider-usage-save"));

    await waitFor(() =>
      expect(screen.getByTestId("settings-page-provider-usage-save-message")).toHaveTextContent(
        /unknown canonical provider ID/
      )
    );
    expect(codex).not.toBeChecked();
  });

  it("Should offer Antigravity consent on both host types and new Claude consent only on macOS", async () => {
    const view = renderPage();
    expect(
      await screen.findByRole("switch", { name: "Antigravity credential access" })
    ).not.toBeChecked();
    expect(screen.queryByTestId("settings-provider-usage-keychain-claude")).toBeNull();
    view.unmount();

    const mac = renderPage({ section: { ...SECTION, keychain_supported: true } });
    expect(await screen.findByTestId("settings-provider-usage-keychain-claude")).not.toBeChecked();
    expect(screen.getByTestId("settings-provider-usage-keychain-agy")).not.toBeChecked();
    mac.unmount();

    // Consent stays withdrawable wherever it was saved, without showing the other provider.
    renderPage({
      section: {
        ...SECTION,
        config: { ...SECTION.config, providers: { agy: { keychain_access: true } } },
      },
    });
    expect(await screen.findByTestId("settings-provider-usage-keychain-agy")).toBeChecked();
    expect(screen.queryByTestId("settings-provider-usage-keychain-claude")).toBeNull();
  });

  it("Should hide the cadence but keep providers editable while the feature is off (UT-012)", async () => {
    const user = userEvent.setup();
    renderPage({
      providers: Promise.resolve(json(ALIAS_PROVIDERS)),
      section: { ...SECTION, config: { ...SECTION.config, enabled: false } },
    });

    const mm1 = await screen.findByTestId("settings-provider-usage-provider-claude-mm1");
    expect(screen.queryByTestId("settings-provider-usage-interval")).toBeNull();
    expect(mm1).toBeChecked();

    await user.click(mm1);
    await user.click(screen.getByTestId("settings-page-provider-usage-save"));

    await waitFor(async () =>
      expect(await patchBodies()).toEqual([
        {
          config: {
            enabled: false,
            refresh_interval: "5m0s",
            providers: { cursor: { enabled: false }, "claude-mm1": { enabled: false } },
          },
        },
      ])
    );
  });

  // UT-031: a provider turned off in Settings → Providers shows that instead of its switch, and
  // its stored usage opt-in is left as it is.
  it("Should show Provider disabled instead of the switch for a disabled provider (UT-031)", async () => {
    const user = userEvent.setup();
    renderPage({
      providers: Promise.resolve(
        json({
          providers: [
            { name: "codex", settings: { enabled: false } },
            { name: "cursor", settings: { display_name: "Cursor", enabled: false } },
          ],
        })
      ),
    });

    const row = await screen.findByTestId("settings-provider-usage-provider-codex-row");
    expect(within(row).getByText("Provider disabled")).toBeInTheDocument();
    expect(within(row).queryByRole("switch")).toBeNull();
    expect(screen.queryByTestId("settings-provider-usage-provider-cursor")).toBeNull();

    await user.selectOptions(screen.getByTestId("settings-provider-usage-interval"), "10m");
    await user.click(screen.getByTestId("settings-page-provider-usage-save"));
    await waitFor(async () =>
      expect(await patchBodies()).toEqual([
        {
          config: {
            enabled: true,
            refresh_interval: "10m",
            providers: { cursor: { enabled: false } },
          },
        },
      ])
    );
  });

  it("Should list aliases eligible by config with their family logo (UT-010, UT-011)", async () => {
    renderPage({
      providers: Promise.resolve(json(ALIAS_PROVIDERS)),
      section: {
        ...SECTION,
        config: { ...SECTION.config, providers: { "gone-alias": { enabled: false } } },
      },
    });

    const list = await screen.findByTestId("settings-provider-usage-providers");
    const ids = [...list.querySelectorAll("[data-testid$='-row']")].map(row =>
      row.getAttribute("data-testid")?.replace(/^settings-provider-usage-provider-|-row$/g, "")
    );
    expect(ids).toEqual(["codex", "cursor", "claude-mm1", "gone-alias", "openrouter-alt"]);
    const mm1 = screen.getByTestId("settings-provider-usage-provider-claude-mm1-row");
    expect(mm1).toHaveTextContent("Claude (mm1)");
    expect(mm1.querySelector("[data-slot=provider-logo]")).toHaveAttribute("data-kind", "claude");
    expect(
      screen
        .getByTestId("settings-provider-usage-provider-openrouter-alt-row")
        .querySelector("[data-slot=provider-logo]")
    ).toHaveAttribute("data-kind", "openrouter");
  });

  it("Should save Antigravity Keychain consent under the agy provider", async () => {
    const user = userEvent.setup();
    renderPage({ section: { ...SECTION, keychain_supported: true } });

    await user.click(await screen.findByTestId("settings-provider-usage-keychain-agy"));
    await user.click(screen.getByTestId("settings-page-provider-usage-save"));

    const patch = await waitFor(() => {
      const request = vi
        .mocked(globalThis.fetch)
        .mock.calls.map(([input]) => input as Request)
        .find(candidate => candidate.method === "PATCH");
      expect(request).toBeDefined();
      return request as Request;
    });
    const body = (await patch.clone().json()) as {
      config: { providers: Record<string, { keychain_access?: boolean }> };
    };
    expect(body.config.providers.agy?.keychain_access).toBe(true);
    expect(body.config.providers.claude?.keychain_access).not.toBe(true);
  });

  it("Should carry the active profile into the consent apply", async () => {
    const user = userEvent.setup();
    let releaseProfile!: (response: Response) => void;
    const profileSelection = new Promise<Response>(resolve => {
      releaseProfile = resolve;
    });
    renderPage({
      profileSelection,
      section: { ...SECTION, keychain_supported: true },
    });

    const loading = await screen.findByTestId("settings-page-provider-usage-loading");
    expect(loading).toHaveAttribute("aria-busy", "true");
    // Even after the section and provider list answer, the page holds its loading shape until
    // profile selection resolves so Save never submits against the unresolved "default" fallback.
    await waitFor(() => {
      const urls = vi.mocked(globalThis.fetch).mock.calls.map(([input]) => (input as Request).url);
      expect(urls.some(url => url.endsWith("/api/settings/provider-usage"))).toBe(true);
      expect(urls.some(url => url.endsWith("/api/settings/providers"))).toBe(true);
    });
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 0));
    });
    expect(screen.getByTestId("settings-page-provider-usage-loading")).toBe(loading);
    expect(screen.queryByTestId("settings-provider-usage-keychain-claude")).toBeNull();
    expect(
      vi
        .mocked(globalThis.fetch)
        .mock.calls.some(
          ([input]) => new URL((input as Request).url).pathname === "/api/provider-usage"
        )
    ).toBe(false);

    releaseProfile(json([{ scope: "global", profile: "work" }]));

    await user.click(await screen.findByTestId("settings-provider-usage-keychain-claude"));
    await user.click(screen.getByTestId("settings-page-provider-usage-save"));

    await waitFor(() => {
      const calls = vi.mocked(globalThis.fetch).mock.calls.map(([input]) => input as Request);
      const patch = calls.find(request => request.method === "PATCH");
      expect(patch?.url ? new URL(patch.url).searchParams.get("collection_profile") : null).toBe(
        "work"
      );
      expect(
        calls.some(request => {
          const parsed = new URL(request.url);
          return (
            parsed.pathname === "/api/provider-usage" &&
            parsed.searchParams.get("profile") === "work"
          );
        })
      ).toBe(true);
    });
  });

  it("Should fall back to the default profile when profile selection fails to load", async () => {
    const user = userEvent.setup();
    renderPage({
      profileSelection: () => json({ error: "selection unavailable", code: "unavailable" }, 503),
      section: { ...SECTION, keychain_supported: true },
    });

    await user.click(await screen.findByTestId("settings-provider-usage-keychain-claude"));
    await user.click(screen.getByTestId("settings-page-provider-usage-save"));

    await waitFor(() => {
      const patch = vi
        .mocked(globalThis.fetch)
        .mock.calls.map(([input]) => input as Request)
        .find(request => request.method === "PATCH");
      expect(patch?.url ? new URL(patch.url).searchParams.get("collection_profile") : null).toBe(
        "default"
      );
    });
  });
});
