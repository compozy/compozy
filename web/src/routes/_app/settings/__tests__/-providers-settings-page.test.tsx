// Suite: Settings › Providers route page — enabled switch, disabled group, Status filter
// (UT-021, UT-022, UT-023, UT-024, UT-026, UT-032) — and the Provider proxy group (UT-027).
// Invariant: disabled providers leave the grid for a collapsed "Disabled (N)" group and the header
// counts each state, one provider in the singular; the "Disabled" status filter shows only them; the
// card switch PATCHes `/api/settings/providers/{name}/enabled`, reverts with an inline error when the
// save fails, and is locked on the default provider.
// The adapter switch PATCHes `/api/settings/provider-adapters` with the revision it read and reverts
// when the save fails.
// The Provider proxy group states what the proxy does and the one step that repairs it, in each
// locale. It warns about cleartext before a key leaves the form, keeps no key after the form closes,
// sends the present route of each provider with an edit, and changes nothing after a refusal. A
// provider that uses the proxy shows its route in place of its sign-in. Accounts that are counted and
// not available are not ready. A hidden inventory does not say that.
// Boundary IN: the route page, its page hook, the settings adapters over a stubbed `fetch`.
// Boundary OUT: the router (only route matching).
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { isValidElement, type ReactElement } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { toast, TooltipProvider, UIProvider } from "@compozy/ui";
import type { ProviderProxyStatus } from "@/systems/provider-usage";
import {
  changedProxyStatus,
  connectedProxyStatus,
  disconnectedProxyStatus,
  hiddenProxyStatus,
  proxyProblem,
  proxyProvider,
} from "@/systems/provider-usage/mocks";
import { ProviderProxyGroup, type SettingsProviderEntry } from "@/systems/settings";

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useMatchRoute: () => () => false,
}));

import {
  ProvidersSettingsPage,
  type ProvidersSettingsPageProps,
} from "../-providers-settings-page";

function provider(
  name: string,
  {
    enabled = true,
    isDefault = false,
    displayName,
    authState = "none",
  }: Partial<{
    enabled: boolean;
    isDefault: boolean;
    displayName: string;
    authState: NonNullable<SettingsProviderEntry["auth_status"]>["state"];
  }> = {}
): SettingsProviderEntry {
  return {
    name,
    default: isDefault,
    command_available: true,
    auth_status: {
      mode: "none",
      env_policy: "filtered",
      home_policy: "operator",
      state: authState,
      login: { configured: false, presence: "unknown" },
    },
    settings: { enabled, ...(displayName ? { display_name: displayName } : {}) },
    source_metadata: {
      available_targets: ["global-config"],
      effective_source: { kind: "global-config", scope: "user" },
      shadowed_sources: [],
    },
  };
}

const APPLY = {
  section: "providers",
  scope: "user",
  write_target: "user",
  restart_required: false,
  warnings: [],
};

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

/** The proxy half of the daemon. It records each change; `refusal` answers them all with a 400. */
function proxyDaemon(initial: ProviderProxyStatus, refusal?: { code: string; error: string }) {
  const requests: Array<{ method: string; path: string; body: unknown }> = [];
  let status = initial;
  const answer = async (request: Request): Promise<Response> => {
    if (request.method === "GET") return json(status);
    const text = await request.clone().text();
    const body = text === "" ? null : JSON.parse(text);
    requests.push({ method: request.method, path: new URL(request.url).pathname, body });
    if (refusal) return json(refusal, 400);
    if (request.method === "PUT") {
      status = connectedProxyStatus({ base_url: body.base_url });
    } else if (request.method === "PATCH") {
      status = changedProxyStatus(status, body);
    } else if (request.method === "DELETE") {
      status = disconnectedProxyStatus();
    }
    return json(status);
  };
  return { answer, requests };
}

type ProxyDaemon = ReturnType<typeof proxyDaemon>;

/** A daemon whose provider list follows accepted PATCHes; `patchStatus` forces a failure. */
function serve(providers: SettingsProviderEntry[], patchStatus = 200, proxy?: ProxyDaemon) {
  const state = { providers: [...providers], autoUpdate: true };
  vi.mocked(globalThis.fetch).mockImplementation(async input => {
    const request = input as Request;
    const { pathname } = new URL(request.url);
    if (proxy && pathname.startsWith("/api/provider-proxy")) return proxy.answer(request);
    const toggle = /^\/api\/settings\/providers\/([^/]+)\/enabled$/.exec(pathname);
    if (toggle && request.method === "PATCH") {
      if (patchStatus !== 200) return json({ error: "config write failed" }, patchStatus);
      const { enabled } = (await request.clone().json()) as { enabled: boolean };
      const name = decodeURIComponent(toggle[1] ?? "");
      state.providers = state.providers.map(entry =>
        entry.name === name ? { ...entry, settings: { ...entry.settings, enabled } } : entry
      );
      const updated = state.providers.find(entry => entry.name === name);
      return json({ provider: updated, apply: APPLY });
    }
    if (pathname === "/api/settings/provider-adapters") {
      if (request.method === "PATCH") {
        if (patchStatus !== 200) return json({ error: "config write failed" }, patchStatus);
        const { config } = (await request.clone().json()) as { config: { auto_update: boolean } };
        state.autoUpdate = config.auto_update;
        return json({ ...APPLY, section: "provider-adapters" });
      }
      return json({
        section: "provider-adapters",
        scope: "user",
        available_scopes: ["user"],
        config: { auto_update: state.autoUpdate },
        revision: "rev-1",
      });
    }
    if (pathname === "/api/settings/providers") return json({ providers: state.providers });
    if (pathname === "/api/settings/apply") return json({ entries: [] });
    return json({ error: "not found", code: "not_found" }, 404);
  });
}

function patchRequests(): Promise<Array<{ path: string; body: unknown }>> {
  return Promise.all(
    vi
      .mocked(globalThis.fetch)
      .mock.calls.map(([input]) => input as Request)
      .filter(request => request.method === "PATCH")
      .map(async request => ({
        path: new URL(request.url).pathname,
        body: await request.clone().json(),
      }))
  );
}

function renderPage(
  providers: SettingsProviderEntry[],
  patchStatus?: number,
  proxy?: ProxyDaemon,
  page: ProvidersSettingsPageProps | ReactElement = {}
) {
  serve(providers, patchStatus, proxy);
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const view = render(
    <QueryClientProvider client={queryClient}>
      <UIProvider reducedMotion="never" skipAnimations>
        <TooltipProvider>
          {isValidElement(page) ? page : <ProvidersSettingsPage {...page} />}
        </TooltipProvider>
      </UIProvider>
    </QueryClientProvider>
  );
  return { ...view, queryClient };
}

const grid = () => screen.getByTestId("settings-page-providers-list");

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe("ProvidersSettingsPage", () => {
  it("Should group disabled providers after the grid and count them in the header (UT-021)", async () => {
    const user = userEvent.setup();
    renderPage([
      provider("claude", { isDefault: true }),
      provider("codex"),
      provider("gemini", { enabled: false }),
      provider("cursor", { enabled: false }),
    ]);

    await screen.findByTestId("settings-page-providers-list");
    expect(screen.getByTestId("settings-page-providers-disabled")).toHaveTextContent("2 disabled");
    expect(within(grid()).getByTestId("settings-page-providers-card-claude")).toBeInTheDocument();
    expect(within(grid()).queryByTestId("settings-page-providers-card-gemini")).toBeNull();

    const toggle = screen.getByTestId("settings-page-providers-disabled-toggle");
    expect(toggle).toHaveTextContent("Disabled (2)");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await user.click(toggle);
    const group = screen.getByTestId("settings-page-providers-disabled-list");
    expect(
      within(group).getByTestId("settings-page-providers-card-gemini-status")
    ).toHaveTextContent("Disabled");
    expect(within(group).getByTestId("settings-page-providers-card-cursor")).toBeInTheDocument();
  });

  it("Should count one provider in the singular and several in the plural", async () => {
    const counts = () =>
      ["ready", "needs-setup", "disabled"].map(
        name => screen.getByTestId(`settings-page-providers-${name}`).textContent
      );
    const providers = [
      provider("claude", { isDefault: true }),
      provider("codex", { authState: "missing_credential" }),
      provider("gemini", { enabled: false }),
    ];
    const previous = getLocalePreference();
    try {
      const { unmount } = renderPage(providers);
      await screen.findByTestId("settings-page-providers-list");
      expect(counts()).toEqual(["1 ready", "1 needs setup", "1 disabled"]);
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(counts()).toEqual(["1 pronto", "1 precisa de configuração", "1 desativado"]);
      unmount();

      renderPage([
        ...providers,
        provider("opencode"),
        provider("cursor", { authState: "missing_credential" }),
        provider("goose", { enabled: false }),
      ]);
      await screen.findByTestId("settings-page-providers-list");
      expect(counts()).toEqual(["2 prontos", "2 precisam de configuração", "2 desativados"]);
      act(() => {
        setLocalePreference("en");
      });
      expect(counts()).toEqual(["2 ready", "2 need setup", "2 disabled"]);
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should show no group and no suffix when nothing is disabled (UT-022)", async () => {
    renderPage([provider("claude", { isDefault: true }), provider("codex")]);

    await screen.findByTestId("settings-page-providers-list");
    expect(screen.queryByTestId("settings-page-providers-disabled")).toBeNull();
    expect(screen.queryByTestId("settings-page-providers-disabled-group")).toBeNull();
  });

  it("Should keep only the default in the grid when every other provider is off (UT-022)", async () => {
    renderPage([
      provider("claude", { isDefault: true }),
      provider("codex", { enabled: false }),
      provider("gemini", { enabled: false }),
      provider("cursor", { enabled: false }),
    ]);

    await screen.findByTestId("settings-page-providers-list");
    expect(grid().querySelectorAll('[data-slot="catalog-card"]')).toHaveLength(1);
    expect(within(grid()).getByTestId("settings-page-providers-card-claude")).toBeInTheDocument();
    expect(screen.getByTestId("settings-page-providers-disabled-toggle")).toHaveTextContent(
      "Disabled (3)"
    );
  });

  it("Should show only disabled providers, without the group, for the Disabled filter (UT-023)", async () => {
    const user = userEvent.setup();
    renderPage([
      provider("claude", { isDefault: true }),
      provider("codex"),
      provider("gemini", { enabled: false }),
    ]);

    await user.click(await screen.findByTestId("settings-providers-status-filter"));
    await user.click(await screen.findByTestId("settings-providers-status-disabled"));

    await waitFor(() =>
      expect(within(grid()).getByTestId("settings-page-providers-card-gemini")).toBeInTheDocument()
    );
    expect(within(grid()).queryByTestId("settings-page-providers-card-claude")).toBeNull();
    expect(within(grid()).queryByTestId("settings-page-providers-card-codex")).toBeNull();
    expect(screen.queryByTestId("settings-page-providers-disabled-group")).toBeNull();
  });

  it("Should PATCH the switch off, move the card to the group and confirm with a toast (UT-024)", async () => {
    const user = userEvent.setup();
    const success = vi.spyOn(toast, "success");
    renderPage([
      provider("claude", { isDefault: true }),
      provider("gemini", { displayName: "Gemini" }),
    ]);

    const toggle = await screen.findByTestId("settings-providers-enabled-gemini");
    expect(toggle).toBeChecked();
    await user.click(toggle);

    await waitFor(async () =>
      expect(await patchRequests()).toEqual([
        { path: "/api/settings/providers/gemini/enabled", body: { enabled: false } },
      ])
    );
    await waitFor(() =>
      expect(screen.getByTestId("settings-page-providers-disabled-toggle")).toHaveTextContent(
        "Disabled (1)"
      )
    );
    expect(within(grid()).queryByTestId("settings-page-providers-card-gemini")).toBeNull();
    expect(success).toHaveBeenCalledWith(
      "Gemini disabled. Running sessions keep going; new ones can't use it."
    );
  });

  it("Should revert the switch and show the error inline when the save fails (UT-026)", async () => {
    const user = userEvent.setup();
    renderPage([provider("claude", { isDefault: true }), provider("gemini")], 500);

    const toggle = await screen.findByTestId("settings-providers-enabled-gemini");
    await user.click(toggle);

    expect(await screen.findByTestId("settings-providers-enabled-gemini-error")).toHaveTextContent(
      "config write failed"
    );
    expect(screen.getByTestId("settings-providers-enabled-gemini")).toBeChecked();
    expect(within(grid()).getByTestId("settings-page-providers-card-gemini")).toBeInTheDocument();
    expect(screen.queryByTestId("settings-page-providers-disabled-group")).toBeNull();
  });

  it("Should lock the default provider's switch with the reason (UT-032)", async () => {
    const user = userEvent.setup();
    renderPage([provider("claude", { isDefault: true }), provider("codex")]);

    const toggle = await screen.findByTestId("settings-providers-enabled-claude");
    expect(toggle).toHaveAttribute("data-disabled");
    expect(toggle).toBeChecked();

    const reason = "Choose another default provider before disabling this one";
    expect(toggle).toHaveAccessibleDescription(reason);
    expect(screen.getAllByText(reason)).toHaveLength(1);
    await user.hover(screen.getByTestId("settings-providers-enabled-claude-locked"));
    await waitFor(() => expect(screen.getAllByText(reason)).toHaveLength(2));
    expect(await patchRequests()).toEqual([]);
  });

  it("Should save the automatic adapter update choice with the revision it read", async () => {
    const user = userEvent.setup();
    renderPage([provider("claude", { isDefault: true })]);

    const toggle = await screen.findByRole("switch", { name: "Update adapters automatically" });
    await waitFor(() => expect(toggle).not.toHaveAttribute("data-disabled"));
    expect(toggle).toBeChecked();
    await user.click(toggle);

    await waitFor(async () => expect(await patchRequests()).toHaveLength(1));
    await waitFor(() => expect(toggle).not.toHaveAttribute("data-disabled"));
    expect(toggle).not.toBeChecked();
    expect(await patchRequests()).toEqual([
      {
        path: "/api/settings/provider-adapters",
        body: { config: { auto_update: false }, expected_revision: "rev-1" },
      },
    ]);
  });

  it("Should keep the saved adapter update choice when the save fails", async () => {
    const user = userEvent.setup();
    renderPage([provider("claude", { isDefault: true })], 500);

    const toggle = await screen.findByRole("switch", { name: "Update adapters automatically" });
    await waitFor(() => expect(toggle).not.toHaveAttribute("data-disabled"));
    await user.click(toggle);

    expect(
      await within(screen.getByTestId("settings-provider-adapters-auto-update-row")).findByText(
        "config write failed"
      )
    ).toBeVisible();
    expect(toggle).toBeChecked();
  });
});

// Invented values. The page must not keep them after the form closes.
const CLIENT_KEY = "invented-client-key";
const MANAGEMENT_KEY = "invented-management-key";
const PROXY_PATH = "/api/provider-proxy";

const PROXY_PROVIDERS = [
  provider("claude", { isDefault: true, displayName: "Claude" }),
  provider("codex", { displayName: "Codex" }),
  provider("agy", { displayName: "Google Antigravity" }),
];

const proxyPart = (name: string) => screen.getByTestId(`settings-provider-proxy-${name}`);
const findProxyPart = (name: string) => screen.findByTestId(`settings-provider-proxy-${name}`);

/** Codex got accounts after the connection, so it still uses its direct sign-in. */
function codexDirectStatus(): ProviderProxyStatus {
  return connectedProxyStatus({
    providers: [
      proxyProvider("claude"),
      proxyProvider("codex", { route: "direct", active_route: "direct" }),
      proxyProvider("agy", { active_route: "custom_command", command_override: true }),
    ],
  });
}

describe("ProvidersSettingsPage provider proxy (UT-027)", () => {
  const previousLocale = getLocalePreference();

  afterEach(() => {
    act(() => {
      setLocalePreference(previousLocale);
    });
  });

  it("Should warn about cleartext before it sends a key, connect, and keep no key", async () => {
    const user = userEvent.setup();
    const proxy = proxyDaemon(disconnectedProxyStatus());
    const { queryClient } = renderPage(PROXY_PROVIDERS, 200, proxy);

    await user.click(await findProxyPart("connect"));
    const save = await findProxyPart("editor-save");
    expect(save).toHaveTextContent("Check and connect");
    const address = screen.getByLabelText("Address");
    await user.type(address, "http://127.0.0.1:8317");
    expect(screen.queryByTestId("settings-provider-proxy-cleartext")).toBeNull();
    expect(save).toBeDisabled();

    await user.clear(address);
    await user.type(address, "http://192.168.1.20:8317");
    expect(proxyPart("cleartext")).toHaveTextContent("This connection is not encrypted");
    await user.type(screen.getByLabelText("Client key"), CLIENT_KEY);
    await user.type(screen.getByLabelText("Management key"), MANAGEMENT_KEY);
    expect(proxy.requests).toEqual([]);

    await user.click(save);
    await waitFor(() => expect(proxyPart("state")).toHaveTextContent("Connected"));
    expect(proxy.requests).toEqual([
      {
        method: "PUT",
        path: PROXY_PATH,
        body: {
          base_url: "http://192.168.1.20:8317",
          // The operator saw the warning. A loopback address sends no confirmation.
          acknowledge_private_http: true,
          client_key: CLIENT_KEY,
          management_key: MANAGEMENT_KEY,
        },
      },
    ]);
    // The warning stays with the saved address, because sessions use it from now on.
    expect(proxyPart("cleartext")).toBeInTheDocument();
    expect(screen.queryByTestId("settings-provider-proxy-editor")).toBeNull();
    await waitFor(() => {
      const kept = JSON.stringify([
        { ...window.localStorage },
        { ...window.sessionStorage },
        window.location.href,
        queryClient
          .getQueryCache()
          .getAll()
          .map(query => [query.queryKey, query.state.data]),
        queryClient
          .getMutationCache()
          .getAll()
          .map(mutation => mutation.state.variables),
        document.body.innerHTML,
      ]);
      expect(kept).not.toContain(CLIENT_KEY);
      expect(kept).not.toContain(MANAGEMENT_KEY);
    });
  });

  it.each([
    "http://proxy.example:8317",
    // The daemon compares the typed host, so it refuses each form that a browser rewrites.
    "http://LOCALHOST:8317",
    "http://127.1:8317",
    "http://0177.0.0.1:8317",
    "http://10.1:8317",
  ])("Should refuse the cleartext address %s before it sends a key", async address => {
    const user = userEvent.setup();
    renderPage(PROXY_PROVIDERS, 200, proxyDaemon(disconnectedProxyStatus()));

    await user.click(await findProxyPart("connect"));
    await user.type(await screen.findByLabelText("Address"), address);
    await user.type(screen.getByLabelText("Client key"), CLIENT_KEY);

    expect(screen.getByLabelText("Address")).toHaveAccessibleDescription(
      "Use https, or http to an address on this computer or your private network."
    );
    expect(proxyPart("editor-save")).toBeDisabled();
  });

  it.each([
    {
      code: "provider_proxy_unreachable",
      error: "The provider proxy does not answer.",
      field: "Address",
      text: "The provider proxy at http://127.0.0.1:8317 does not answer. CompozyOS did not save the change.",
    },
    {
      code: "provider_proxy_private_http_acknowledgement_required",
      error: "Confirm that this address is not encrypted.",
      field: "Address",
      text: "Confirm that this address is not encrypted.",
    },
    {
      code: "provider_proxy_client_key_refused",
      error: "The provider proxy refused the client key.",
      field: "Client key",
      text: "The provider proxy refused the client key.",
    },
  ])("Should keep the form and put $code on its field", async ({ code, error, field, text }) => {
    const user = userEvent.setup();
    renderPage(PROXY_PROVIDERS, 200, proxyDaemon(disconnectedProxyStatus(), { code, error }));

    await user.click(await findProxyPart("connect"));
    await user.type(await screen.findByLabelText("Address"), "http://127.0.0.1:8317");
    await user.type(screen.getByLabelText("Client key"), CLIENT_KEY);
    await user.click(proxyPart("editor-save"));

    await waitFor(() => expect(screen.getByLabelText(field)).toHaveAccessibleDescription(text));
    expect(screen.getByLabelText("Address")).toHaveValue("http://127.0.0.1:8317");
    expect(screen.getByLabelText("Client key")).toHaveValue(CLIENT_KEY);
    expect(proxyPart("intro")).toBeInTheDocument();
  });

  it.each([
    {
      name: "not reachable",
      status: connectedProxyStatus(proxyProblem("unreachable", "No answer.")),
      en: ["Not reachable", "The proxy does not answer", "Check now"],
      pt: ["Sem resposta", "O proxy não responde", "Verificar agora"],
    },
    {
      name: "client key refused",
      status: connectedProxyStatus(proxyProblem("client_key_refused", "Refused.")),
      en: ["Client key refused", "Client key refused", "Enter the client key"],
      pt: ["Chave do cliente recusada", "Chave do cliente recusada", "Digitar a chave do cliente"],
    },
    {
      name: "management key refused",
      status: hiddenProxyStatus(proxyProblem("management_key_refused", "Refused.")),
      en: ["Management key refused", "Management key refused", "Enter the management key"],
      pt: [
        "Chave de gerenciamento recusada",
        "Chave de gerenciamento recusada",
        "Digitar a chave de gerenciamento",
      ],
    },
    {
      name: "update required",
      status: connectedProxyStatus(proxyProblem("update_required", "Old server.")),
      en: ["Update required", "Update required", "Check now"],
      pt: ["Atualização necessária", "Atualização necessária", "Verificar agora"],
    },
    {
      name: "no management key",
      status: hiddenProxyStatus({ has_management_key: false }),
      en: ["Connected", "Accounts are not visible", "Add management key"],
      pt: ["Conectado", "As contas não estão visíveis", "Adicionar chave de gerenciamento"],
    },
  ])("Should state $name with its one step in both locales", async ({ status, en, pt }) => {
    renderPage(PROXY_PROVIDERS, 200, proxyDaemon(status));
    await findProxyPart("state");
    for (const [locale, [state = "", title = "", step = ""]] of [
      ["en", en],
      ["pt-BR", pt],
    ] as const) {
      act(() => {
        setLocalePreference(locale);
      });
      expect(proxyPart("state")).toHaveTextContent(state);
      expect(proxyPart("notice")).toHaveTextContent(title);
      expect(within(proxyPart("notice")).getByRole("button", { name: step })).toBeEnabled();
      // One step only: the actions below do not repeat it.
      expect(screen.getAllByRole("button", { name: step })).toHaveLength(1);
    }
  });

  it("Should show the route, the accounts and the custom command of each provider", async () => {
    renderPage(PROXY_PROVIDERS, 200, proxyDaemon(connectedProxyStatus()));

    expect(await findProxyPart("provider-claude")).toHaveTextContent(
      "Through the provider proxy · 3 of 5 accounts available"
    );
    expect(proxyPart("provider-codex")).toHaveTextContent(
      /0 of 2 accounts available · First returns in 1h/
    );
    expect(proxyPart("provider-codex")).toHaveTextContent(
      "compozy config unset providers.codex.command"
    );
    expect(proxyPart("provider-agy")).toHaveTextContent(
      "This provider stays on its custom command."
    );
    expect(proxyPart("provider-agy")).toHaveTextContent(
      "compozy config unset providers.agy.command"
    );
    act(() => {
      setLocalePreference("pt-BR");
    });
    expect(proxyPart("provider-claude")).toHaveTextContent(
      "Pelo proxy dos provedores · 3 de 5 contas disponíveis"
    );
  });

  it("Should say in both locales that the proxy has no Antigravity model, on that row only", async () => {
    const providers = PROXY_PROVIDERS.map(entry =>
      entry.name === "codex"
        ? { ...entry, settings: { ...entry.settings, auth_mode: "bound_secret" } }
        : entry
    );
    const status = connectedProxyStatus({
      providers: [
        proxyProvider("claude"),
        proxyProvider("codex", { route: "direct", active_route: "direct" }),
        proxyProvider("agy", { active_route: "direct" }),
      ],
      warnings: ["agy_no_models"],
    });
    renderPage(providers, 200, proxyDaemon(status));

    await findProxyPart("provider-agy");
    for (const [locale, direct, noModels, ownKey] of [
      [
        "en",
        "Direct sign-in",
        "The proxy has no Antigravity model that CompozyOS can use.",
        "This provider uses its own API key.",
      ],
      [
        "pt-BR",
        "Login direto",
        "O proxy não tem nenhum modelo do Antigravity que o CompozyOS possa usar.",
        "Este provedor usa a própria chave de API.",
      ],
    ] as const) {
      act(() => {
        setLocalePreference(locale);
      });
      expect(proxyPart("provider-agy")).toHaveTextContent(direct);
      expect(proxyPart("provider-agy")).toHaveTextContent(noModels);
      expect(proxyPart("provider-claude")).not.toHaveTextContent(noModels);
      expect(proxyPart("provider-codex")).not.toHaveTextContent(noModels);
      expect(proxyPart("provider-codex")).toHaveTextContent(ownKey);
    }
  });

  it("Should keep the custom command reason when the proxy also has no Antigravity model", async () => {
    const status = connectedProxyStatus({ warnings: ["agy_no_models"] });
    renderPage(PROXY_PROVIDERS, 200, proxyDaemon(status));

    expect(await findProxyPart("provider-agy")).toHaveTextContent(
      "This provider stays on its custom command."
    );
    expect(proxyPart("provider-agy")).not.toHaveTextContent("no Antigravity model");
  });

  it("Should open at the management key and send it with the present routes only", async () => {
    const user = userEvent.setup();
    const proxy = proxyDaemon({ ...codexDirectStatus(), has_management_key: false });
    const onProxyTargetShown = vi.fn();
    renderPage(PROXY_PROVIDERS, 200, proxy, { proxyTarget: "management-key", onProxyTargetShown });

    const key = await screen.findByLabelText("Management key");
    await waitFor(() => expect(key).toHaveFocus());
    expect(onProxyTargetShown).toHaveBeenCalledOnce();
    // A saved key is a word, never dots that look like a value.
    expect(proxyPart("client-key-presence")).toHaveTextContent("Saved");
    expect(proxyPart("client-key-presence")).not.toHaveTextContent("•");
    await user.type(key, MANAGEMENT_KEY);
    await user.click(proxyPart("editor-save"));

    await waitFor(() =>
      expect(proxy.requests).toEqual([
        {
          method: "PUT",
          path: PROXY_PATH,
          body: {
            base_url: "http://127.0.0.1:8317",
            keys_from_vault: true,
            management_key: MANAGEMENT_KEY,
            providers: { claude: "automatic", codex: "direct", agy: "automatic" },
          },
        },
      ])
    );
  });

  it("Should send a changed exception with the client key that a saved address did not have", async () => {
    const user = userEvent.setup();
    const proxy = proxyDaemon({
      ...codexDirectStatus(),
      enabled: false,
      has_client_key: false,
      state: "off",
    });
    renderPage(PROXY_PROVIDERS, 200, proxy);

    await user.click(await findProxyPart("edit"));
    await user.click(await screen.findByRole("switch", { name: "Use the direct sign-in Codex" }));
    // The daemon cannot test the connection without a client key.
    expect(proxyPart("editor-save")).toBeDisabled();
    await user.type(screen.getByLabelText("Client key"), CLIENT_KEY);
    await user.click(proxyPart("editor-save"));

    await waitFor(() =>
      expect(proxy.requests).toEqual([
        {
          method: "PUT",
          path: PROXY_PATH,
          body: {
            base_url: "http://127.0.0.1:8317",
            // The form shows the management key as saved, so the daemon must keep it.
            keys_from_vault: true,
            client_key: CLIENT_KEY,
            providers: { claude: "automatic", codex: "automatic", agy: "automatic" },
          },
        },
      ])
    );
  });

  it("Should save an exception, and return a provider to the proxy only when asked", async () => {
    const user = userEvent.setup();
    const proxy = proxyDaemon(connectedProxyStatus());
    renderPage(PROXY_PROVIDERS, 200, proxy);

    await user.click(await findProxyPart("edit"));
    await user.click(await screen.findByRole("switch", { name: "Use the direct sign-in Codex" }));
    await user.click(proxyPart("editor-save"));
    await waitFor(() => expect(proxyPart("provider-codex")).toHaveTextContent("Direct sign-in"));
    await waitFor(() => expect(proxyPart("use-codex")).toBeEnabled());
    await user.click(proxyPart("use-codex"));

    await waitFor(() =>
      expect(proxyPart("provider-codex")).toHaveTextContent("Through the provider proxy")
    );
    expect(proxy.requests).toEqual([
      { method: "PATCH", path: PROXY_PATH, body: { providers: { codex: "direct" } } },
      { method: "PATCH", path: PROXY_PATH, body: { providers: { codex: "automatic" } } },
    ]);
  });

  it("Should turn the proxy off, keep the address, and disconnect after a confirmation", async () => {
    const user = userEvent.setup();
    const proxy = proxyDaemon(connectedProxyStatus());
    renderPage(PROXY_PROVIDERS, 200, proxy);

    await user.click(await screen.findByRole("switch", { name: "Use the provider proxy" }));
    await waitFor(() => expect(proxyPart("state")).toHaveTextContent("Off"));
    expect(proxyPart("address-value")).toHaveTextContent("http://127.0.0.1:8317");

    await waitFor(() => expect(proxyPart("disconnect")).toBeEnabled());
    await user.click(proxyPart("disconnect"));
    expect(proxy.requests).toHaveLength(1);
    await user.click(await findProxyPart("disconnect-confirm"));

    expect(await findProxyPart("intro")).toBeInTheDocument();
    expect(proxy.requests).toEqual([
      { method: "PATCH", path: PROXY_PATH, body: { enabled: false } },
      { method: "DELETE", path: PROXY_PATH, body: null },
    ]);
  });

  it("Should keep the saved switch and give the reason after a refusal", async () => {
    const user = userEvent.setup();
    const error = "Only the operator can change the provider proxy.";
    renderPage(
      PROXY_PROVIDERS,
      200,
      proxyDaemon(connectedProxyStatus(), { code: "provider_proxy_operator_only", error })
    );

    const resume = await screen.findByRole("switch", {
      name: "Continue sessions when quota returns",
    });
    await user.click(resume);

    expect(await within(proxyPart("resume-row")).findByText(error)).toBeVisible();
    expect(resume).toBeChecked();
  });

  it("Should offer no change to a client that is not the local operator", async () => {
    renderPage(
      PROXY_PROVIDERS,
      200,
      proxyDaemon(codexDirectStatus()),
      <ProviderProxyGroup providers={PROXY_PROVIDERS} readOnly />
    );

    expect(await findProxyPart("read-only")).toHaveTextContent(
      "You can change the provider proxy only on the computer that runs CompozyOS."
    );
    expect(screen.queryAllByRole("button")).toEqual([]);
    for (const toggle of screen.getAllByRole("switch")) {
      expect(toggle).toHaveAttribute("data-disabled");
    }
  });

  it.each([
    {
      name: "no available account as unavailable",
      total: 1,
      states: ["Unavailable", "Indisponível"],
      ready: "0 ready",
      summary: "Through the provider proxy · 0 of 1 account",
    },
    {
      name: "a hidden inventory as ready",
      total: 0,
      states: ["Ready", "Disponível"],
      ready: "1 ready",
      summary: "Through the provider proxy",
    },
  ])("Should show $name in both locales", async ({ total, states, ready, summary }) => {
    const status = connectedProxyStatus({
      has_management_key: total > 0,
      providers: [
        proxyProvider("claude", {
          pool: {
            state: "unknown",
            accounts_total: total,
            accounts_available: 0,
            reopens_at: null,
          },
        }),
      ],
    });
    renderPage([provider("claude", { displayName: "Claude" })], 200, proxyDaemon(status));

    const card = await screen.findByTestId("settings-page-providers-card-claude");
    await waitFor(() => expect(card).toHaveTextContent(summary));
    expect(screen.getByTestId("settings-page-providers-ready")).toHaveTextContent(ready);
    for (const [index, locale] of (["en", "pt-BR"] as const).entries()) {
      act(() => {
        setLocalePreference(locale);
      });
      expect(screen.getByTestId("settings-page-providers-card-claude-status")).toHaveTextContent(
        states[index] ?? ""
      );
    }
  });

  it("Should replace the sign-in with the route on a card, its detail and the counts", async () => {
    const user = userEvent.setup();
    const signedOut = provider("claude", { displayName: "Claude", authState: "needs_login" });
    const claude: SettingsProviderEntry = {
      ...signedOut,
      auth_status: { ...signedOut.auth_status!, mode: "native_cli" },
    };
    renderPage([claude], 200, proxyDaemon(connectedProxyStatus()));

    const card = await screen.findByTestId("settings-page-providers-card-claude");
    await waitFor(() =>
      expect(card).toHaveTextContent("Through the provider proxy · 3 of 5 accounts")
    );
    expect(screen.getByTestId("settings-page-providers-card-claude-status")).toHaveTextContent(
      "Ready"
    );
    expect(screen.getByTestId("settings-page-providers-ready")).toHaveTextContent("1 ready");
    await user.click(screen.getByTestId("settings-page-providers-card-claude-proxy"));
    expect(proxyPart("region")).toHaveFocus();

    await user.click(card);
    const summary = await screen.findByTestId("provider-detail-summary");
    expect(summary).toHaveTextContent("Through the provider proxy · 3 of 5 accounts");
    expect(within(summary).queryByTestId("provider-detail-summary-action")).toBeNull();
    expect(within(summary).queryByTestId("inspect-login-descriptor")).toBeNull();
    await user.click(within(summary).getByRole("button", { name: "Provider proxy settings" }));
    await waitFor(() => expect(screen.queryByTestId("provider-detail-dialog")).toBeNull());
    await waitFor(() => expect(proxyPart("region")).toHaveFocus());

    // Without the link, the detail gives focus back to its card.
    await user.click(card);
    await screen.findByTestId("provider-detail-summary");
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByTestId("provider-detail-dialog")).toBeNull());
    await waitFor(() => expect(card).toHaveFocus());
  });
});
