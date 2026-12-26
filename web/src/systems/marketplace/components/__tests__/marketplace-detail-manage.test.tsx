// Invariant: installed extension details preserve management, runtime evidence, and dev-overlay protection.
// Owner: Marketplace installed-detail composition; canonical suite: marketplace-detail-manage.test.tsx.
// HTTP, EventSource, and the profile-dialog navigation command are the mocked I/O boundaries.
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  createRootRoute,
  createRouter,
  createMemoryHistory,
  RouterProvider,
} from "@tanstack/react-router";
import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { handlers as workspaceHandlers } from "@/systems/workspace/mocks";
import { handlers as statusHandlers } from "@/systems/status/mocks";
import { extensionFixtures } from "@/systems/extensions/mocks";
import type {
  ExtensionEntry,
  ExtensionLogEventSource,
  ExtensionUnmetDependency,
} from "@/systems/extensions";
import { marketplaceCatalogFixture } from "../../mocks";
import type { MarketplaceCatalogEntryResponse } from "../../types";
import { MarketplaceDetailExtensionInstalled } from "../marketplace-detail-extension-installed";

function unmetDependency(
  fields: Pick<ExtensionUnmetDependency, "name" | "state"> & Partial<ExtensionUnmetDependency>
): ExtensionUnmetDependency {
  return {
    depth: 1,
    ref: fields.name,
    required_by: ["ops-extension"],
    source: "marketplace",
    ...fields,
  };
}

const mocks = vi.hoisted(() => ({
  extensionEnabled: true,
  extensionBoundEnvKeys: [] as string[],
  extensionConsecutiveFailures: 0,
  supervisorFailure: "",
  extensionDeclaredProfiles: [] as Array<{
    created_by_extension: boolean;
    exists: boolean;
    name: string;
    needs_setup: boolean;
  }>,
  extensionDev: false,
  extensionFormat: "compozy",
  extensionInventory: [] as Array<{ id: string; kind: string; live: boolean; name: string }>,
  extensionInventoryDiagnostics: [] as Array<{
    category: string;
    code: string;
    data_freshness: string;
    evidence?: Record<string, unknown>;
    id: string;
    message: string;
    severity: string;
    title: string;
  }>,
  extensionInputs: [] as Array<{
    active: boolean;
    id: string;
    set: boolean;
    state?: string;
    type: string;
  }>,
  extensionMissingInputs: [] as string[],
  extensionUnmetDependencies: [] as ExtensionUnmetDependency[],
  extensionLogs: [] as Array<{
    message: string;
    sequence: number;
    stream_epoch: string;
    timestamp: string;
  }>,
  extensionOriginPath: undefined as string | undefined,
  extensionInstalledFrom: "marketplace_registry",
  extensionRemoteVersion: undefined as string | undefined,
  extensionRestartBackoffMs: 0,
  extensionToggle: vi.fn(),
  extensionPlacements: [] as Array<{
    create_action?: string;
    dormant: boolean;
    kind: string;
    profile?: string;
    resource: string;
  }>,
  openProfileDialog: vi.fn(),
  extensionUpdateAvailable: false,
  extensionWorkspaceId: null as string | null,
  extensionError: null as Error | null,
}));

vi.mock("@/systems/profiles", async original => ({
  ...(await original<typeof import("@/systems/profiles")>()),
  openProfileDialog: mocks.openProfileDialog,
}));
function extensionPayload(): ExtensionEntry {
  return {
    ...extensionFixtures[0]!,
    trust: undefined,
    contents: { agents: 0, hooks: 0, loops: 0, mcp_servers: 0, skills: 0 },
    workspace_id: mocks.extensionWorkspaceId ?? undefined,
    bound_env_keys: mocks.extensionBoundEnvKeys,
    diagnostics: [
      {
        id: "healthy",
        category: "extension",
        code: "extension_healthy",
        data_freshness: "live",
        message: "Runtime handshake passed.",
        severity: "info",
        title: "Healthy",
      },
    ],
    inputs: mocks.extensionInputs,
    missing_inputs: mocks.extensionMissingInputs,
    unmet_dependencies: mocks.extensionUnmetDependencies,
    declared_profiles: mocks.extensionDeclaredProfiles,
    dormant_placements: mocks.extensionPlacements.filter(item => item.dormant),
    enabled: mocks.extensionEnabled,
    capabilities: ["tool.provider"],
    consecutive_failures: mocks.extensionConsecutiveFailures,
    failure_code: mocks.supervisorFailure ? "restart_limit_reached" : undefined,
    last_error: mocks.supervisorFailure || undefined,
    daemon_running: true,
    dev: mocks.extensionDev,
    digest_matched: false,
    format: mocks.extensionFormat,
    missing_env: ["PAGER_TOKEN"],
    daemon_env: ["REGION"],
    name: "ops-extension",
    health: "healthy",
    health_message: "Runtime handshake is healthy.",
    origin_path: mocks.extensionOriginPath,
    overrides_published: mocks.extensionDev,
    permissions: ["sessions/list"],
    placements: mocks.extensionPlacements,
    pid: 4242,
    provenance: {
      allow_unverified: false,
      installed_at: "2026-09-12T12:00:00Z",
      installed_by: "operator:test",
      checksum_sha256: "a".repeat(64),
      checksum_verified: true,
      digest_matched: false,
      installed_from: mocks.extensionInstalledFrom,
      registry_tier: "official",
      slug: "compozy/ops-extension",
    },
    remote_version: mocks.extensionRemoteVersion,
    requires_env: ["PAGER_TOKEN", "REGION", "OPTIONAL_TOKEN"],
    restart_backoff_ms: mocks.extensionRestartBackoffMs,
    source: "marketplace",
    state: "running",
    type: "backend",
    update_available: mocks.extensionUpdateAvailable,
    uptime_seconds: 3661,
    version: "0.5.2",
  };
}
const server = setupServer(
  ...profileHandlers,
  ...workspaceHandlers,
  ...statusHandlers,
  http.get("*/api/extensions", () =>
    mocks.extensionError
      ? HttpResponse.json({ error: mocks.extensionError.message }, { status: 400 })
      : HttpResponse.json({ extensions: [extensionPayload()] })
  ),
  http.get("*/api/extensions/:name/inventory", () =>
    HttpResponse.json({
      diagnostics: mocks.extensionInventoryDiagnostics,
      enabled: true,
      extension: "ops-extension",
      format: mocks.extensionFormat,
      items: mocks.extensionInventory,
    })
  ),
  http.get("*/api/extensions/:name/inputs", () =>
    HttpResponse.json({
      extension: "ops-extension",
      workspace_id: "",
      profile: "default",
      enabled: true,
      inputs: [
        {
          id: "pager_token",
          prompt: "Pager token",
          type: "secret",
          required: true,
          binding: { type: "env", name: "PAGER_TOKEN" },
          targets: ["subprocess"],
          state: "missing",
        },
      ],
      missing: ["pager_token"],
      invalid: [],
      daemon_env: [],
      missing_env: [],
      mcp_auth_servers: [],
    })
  ),
  http.get("*/api/extensions/:name/logs", () =>
    HttpResponse.json({ logs: mocks.extensionLogs, stream_epoch: "epoch-marketplace-test" })
  ),
  http.put("*/api/extensions/:name/enablement", async ({ request }) => {
    const body = (await request.json()) as { enabled: boolean; profile: string };
    mocks.extensionToggle(body.enabled);
    mocks.extensionEnabled = body.enabled;
    return HttpResponse.json(body);
  })
);
const clients: QueryClient[] = [];
beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
afterEach(() => {
  cleanup();
  clients.splice(0).forEach(client => client.clear());
  server.resetHandlers();
});
function eventSource(): ExtensionLogEventSource {
  const source: ExtensionLogEventSource = {
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
    close: vi.fn(),
    onopen: null,
    onerror: null,
  };
  queueMicrotask(() => source.onopen?.(new Event("open")));
  return source;
}
function mountDetail(data: MarketplaceCatalogEntryResponse) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  clients.push(client);
  const root = createRootRoute({
    component: () => (
      <MarketplaceDetailExtensionInstalled data={data} logEventSourceFactory={eventSource} />
    ),
  });
  const router = createRouter({
    routeTree: root,
    history: createMemoryHistory({ initialEntries: ["/"] }),
  });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  );
  return client;
}
async function renderDetail(data: MarketplaceCatalogEntryResponse) {
  const client = mountDetail(data);
  if (mocks.extensionError) await screen.findByTestId("marketplace-extension-manage-error");
  else {
    await screen.findByTestId("extension-environment-state");
    // Activity (the log panel) starts closed; the Manage status word marks a settled detail.
    await screen.findByTestId("marketplace-extension-status-word");
    if (mocks.extensionWorkspaceId === null)
      await waitFor(() => expect(client.isFetching()).toBe(0));
  }
}
function extensionDetailData(
  overrides: Partial<MarketplaceCatalogEntryResponse["entry"]> = {}
): MarketplaceCatalogEntryResponse {
  return {
    entry: {
      ...marketplaceCatalogFixture.items[0]!,
      description: "Operational automation kit.",
      entry_id: "ops-extension",
      installed: true,
      installed_name: "ops-extension",
      name: "ops-extension",
      update_available: false,
      ...overrides,
    },
  };
}
async function openRailCard(user: ReturnType<typeof userEvent.setup>, name: string) {
  const trigger = screen.getByRole("button", { name: new RegExp(`^${name}`) });
  await user.click(trigger);
  const panel = document.getElementById(trigger.getAttribute("aria-controls") ?? "");
  if (!panel) throw new Error(`The ${name} disclosure must reference its panel`);
  return panel;
}

describe("Marketplace installed-detail management", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mocks.extensionEnabled = true;
    mocks.extensionError = null;
    mocks.extensionConsecutiveFailures = 0;
    mocks.supervisorFailure = "";
    mocks.extensionDev = false;
    mocks.extensionLogs = [];
    mocks.extensionOriginPath = undefined;
    mocks.extensionInstalledFrom = "marketplace_registry";
    mocks.extensionRemoteVersion = undefined;
    mocks.extensionRestartBackoffMs = 0;
    mocks.extensionBoundEnvKeys = [];
    mocks.extensionDeclaredProfiles = [];
    mocks.extensionFormat = "compozy";
    mocks.extensionInventory = [];
    mocks.extensionInventoryDiagnostics = [];
    mocks.extensionInputs = [];
    mocks.extensionMissingInputs = [];
    mocks.extensionUnmetDependencies = [];
    mocks.extensionPlacements = [];
    mocks.extensionUpdateAvailable = false;
    mocks.extensionWorkspaceId = null;
  });

  it("Should preserve extension enablement, environment, diagnostics, and provenance", async () => {
    const user = userEvent.setup();
    mocks.extensionInventory = [
      { id: "agent:dep-reviewer", kind: "agent", live: true, name: "dep-reviewer" },
    ];
    await renderDetail(extensionDetailData());

    // Setup opens itself only because something is missing; problems surface without a click.
    expect(screen.getByText("PAGER_TOKEN")).toBeInTheDocument();
    expect(screen.getByText(/extension process does not receive it/i)).toBeInTheDocument();
    expect(screen.getByText("Missing")).toBeInTheDocument();
    expect(screen.getByText("Runtime handshake passed.")).toBeInTheDocument();
    expect(screen.getByTestId("marketplace-extension-status-word")).toHaveTextContent("Running");
    // Access and the operator facts stay reachable one step deeper.
    await openRailCard(user, "What it can do");
    expect(screen.getByText("tool.provider")).toBeInTheDocument();
    expect(screen.getByText("sessions/list")).toBeInTheDocument();
    const advanced = await openRailCard(user, "Advanced");
    expect(screen.queryByTestId("extension-format-badge")).not.toBeInTheDocument();
    expect(screen.queryByTestId("extension-skipped-components")).not.toBeInTheDocument();
    expect(within(advanced).getByText("Runtime handshake is healthy.")).toBeInTheDocument();
    expect(within(advanced).getByText("4242")).toBeInTheDocument();
    expect(within(advanced).getByText("1h 1m")).toBeInTheDocument();
    expect(within(advanced).getByText("official")).toBeInTheDocument();
    expect(screen.getByTestId("extension-checksum-verified-badge")).toBeInTheDocument();
    await user.click(screen.getByTestId("extension-enabled-switch"));
    await waitFor(() => expect(mocks.extensionToggle).toHaveBeenCalledOnce());
    expect(mocks.extensionToggle.mock.calls[0]?.[0]).toBe(false);
    await waitFor(() =>
      expect(screen.getByTestId("extension-enabled-switch")).toHaveAttribute(
        "aria-checked",
        "false"
      )
    );
  });

  it("Should present only the workspace kit inventory for a dev overlay", async () => {
    mocks.extensionWorkspaceId = "workspace-a";
    mocks.extensionDev = true;
    server.use(
      http.get("*/api/extensions/:name/inventory", ({ request }) => {
        const workspace = new URL(request.url).searchParams.get("workspace");
        const name = workspace === "workspace-a" ? "workspace-reviewer" : "global-reviewer";
        return HttpResponse.json({
          enabled: true,
          extension: "ops-extension",
          items: [{ id: `agent:${name}`, kind: "agent", live: true, name }],
        });
      })
    );

    await renderDetail(extensionDetailData());

    const inventory = await screen.findByTestId("extension-kit-inventory");
    expect(within(inventory).getByText("workspace-reviewer")).toBeInTheDocument();
    expect(within(inventory).queryByText("global-reviewer")).not.toBeInTheDocument();
  });

  // IT-015: the installed detail is where format and degradation have to agree — the badge comes
  // from the instance's own format and the Skipped rows from its recorded diagnostics.
  it("Should show the format badge and recorded skips for an ingested portable package", async () => {
    mocks.extensionFormat = "agent-plugin";
    mocks.extensionInventory = [
      { id: "acme.tools/deploy-check", kind: "skill", live: true, name: "deploy-check" },
    ];
    mocks.extensionInventoryDiagnostics = [
      {
        category: "extension",
        code: "extension_agent_plugin_component_skipped",
        data_freshness: "live",
        evidence: { component: "mcp_server", scope: "mcp:legacy-events" },
        id: "extension/acme.tools/agent-plugin/mcp:legacy-events",
        message: 'mcp server "legacy-events": unsupported transport "sse"',
        severity: "warn",
        title: "Component skipped",
      },
    ];

    const user = userEvent.setup();
    await renderDetail(extensionDetailData());

    await openRailCard(user, "Advanced");
    const badges = screen.getByTestId("extension-trust-badges");
    expect(within(badges).getByTestId("extension-format-badge")).toHaveTextContent("agent plugin");
    const skipped = screen.getByTestId("extension-skipped-components");
    expect(within(skipped).getByText("mcp: legacy-events")).toBeInTheDocument();
    expect(within(skipped).getByText('unsupported transport "sse"')).toBeInTheDocument();
  });

  it("opens Setup and translates the warning for a typed input available only to the daemon", async () => {
    const previous = getLocalePreference();
    const extension = {
      ...extensionPayload(),
      inputs: [{ id: "region", type: "string", active: true, set: true, state: "daemon_env" }],
      requires_env: ["REGION"],
      missing_env: [],
      daemon_env: ["REGION"],
    };
    server.use(http.get("*/api/extensions", () => HttpResponse.json({ extensions: [extension] })));
    try {
      await renderDetail(extensionDetailData());
      const setup = screen.getByTestId("marketplace-extension-environment");
      expect(within(setup).getByRole("button")).toHaveAttribute("aria-expanded", "true");
      expect(setup).toHaveTextContent("Still needs setup");
      expect(setup).toHaveTextContent("REGION");
      expect(setup).toHaveTextContent("the extension process does not receive it");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(setup).toHaveTextContent("Ainda requer configuração");
      expect(setup).toHaveTextContent("O processo da extensão não recebe esse valor.");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("Should mark a declared environment name as bound when the daemon reports a binding", async () => {
    mocks.extensionBoundEnvKeys = ["REGION", "LEGACY_TOKEN"];
    await renderDetail(extensionDetailData());

    const environment = screen.getByTestId("extension-environment-state");
    expect(within(environment).getByText("Set")).toBeInTheDocument();
    // A binding the manifest no longer declares is listed, never presented as in use.
    expect(within(environment).getByText("LEGACY_TOKEN")).toBeInTheDocument();
    expect(within(environment).getByText("Set · no longer used")).toBeInTheDocument();
  });

  it("Should show declared profile setup and dormant placement recovery", async () => {
    const user = userEvent.setup();
    mocks.extensionDeclaredProfiles = [
      { created_by_extension: true, exists: true, name: "operations", needs_setup: true },
      { created_by_extension: false, exists: false, name: "growth", needs_setup: false },
    ];
    mocks.extensionPlacements = [
      {
        create_action: "profile.create",
        dormant: true,
        kind: "skill",
        profile: "growth",
        resource: "weekly-audit",
      },
    ];
    await renderDetail(extensionDetailData());

    const profiles = screen.getByTestId("extension-declared-profiles");
    expect(within(profiles).getByText("operations")).toBeInTheDocument();
    expect(within(profiles).getByText("Needs setup")).toBeInTheDocument();
    expect(within(profiles).getByText("Dormant")).toBeInTheDocument();
    await user.click(within(profiles).getByRole("button", { name: "Create profile" }));
    expect(mocks.openProfileDialog).toHaveBeenCalledWith({ flow: "create", profile: "growth" });
  });

  it("Should translate an absent restart delay and retain the extension profile ID", async () => {
    const previous = getLocalePreference();
    try {
      const user = userEvent.setup();
      await renderDetail(extensionDetailData());
      const advanced = await openRailCard(user, "Advanced");
      expect(within(advanced).getByTestId("extension-restart-backoff")).toHaveTextContent("none");
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(within(advanced).getByTestId("extension-restart-backoff")).toHaveTextContent(
        "nenhuma"
      );
      expect(within(advanced).getByRole("region", { name: "Pacote" })).toHaveTextContent("default");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it.each([
    [0, "Off", "Desativada"],
    [1, "Disabled after 1 failure", "Desativada após 1 falha"],
    [2, "Disabled after 2 failures", "Desativada após 2 falhas"],
  ] as const)(
    "Should localize the automatic disable status for %i failures",
    async (count, english, portuguese) => {
      const previous = getLocalePreference();
      try {
        mocks.extensionEnabled = false;
        mocks.extensionConsecutiveFailures = count;
        mocks.supervisorFailure = "Process exited with code 2";
        await renderDetail(extensionDetailData());
        const status = () => screen.getByTestId("marketplace-extension-status-word").textContent;
        expect(status()).toBe(english);
        act(() => {
          setLocalePreference("pt-BR");
        });
        expect(status()).toBe(portuguese);
      } finally {
        act(() => {
          setLocalePreference(previous);
        });
      }
    }
  );

  it("Should explain an automatic disable and let the operator enable the extension", async () => {
    const user = userEvent.setup();
    mocks.extensionEnabled = false;
    mocks.extensionConsecutiveFailures = 5;
    mocks.supervisorFailure = "Process exited with code 2";
    await renderDetail(extensionDetailData());

    expect(screen.getByTestId("marketplace-extension-status-word")).toHaveTextContent(
      "Disabled after 5 failures"
    );
    expect(screen.getAllByText(mocks.supervisorFailure).length).toBeGreaterThan(0);
    await user.click(screen.getByTestId("extension-enabled-switch"));
    await waitFor(() => expect(mocks.extensionToggle).toHaveBeenCalledWith(true));
  });

  it("Should report crash-loop counters, integrity evidence, and the log stream state", async () => {
    const user = userEvent.setup();
    mocks.extensionConsecutiveFailures = 3;
    mocks.extensionRestartBackoffMs = 4000;
    mocks.extensionLogs = [
      {
        message: "listening on :7788",
        sequence: 12,
        stream_epoch: "epoch-marketplace-test",
        timestamp: "2026-07-20T10:00:00Z",
      },
    ];
    await renderDetail(extensionDetailData());

    expect(screen.getByTestId("marketplace-extension-status-word")).toHaveTextContent(
      "Having trouble · restarting"
    );
    await openRailCard(user, "Advanced");
    expect(screen.getByTestId("extension-consecutive-failures")).toHaveTextContent("3");
    expect(screen.getByTestId("extension-restart-backoff")).toHaveTextContent("4000 ms");
    expect(screen.getByTestId("extension-provenance-digest")).toHaveTextContent(
      "no digest recorded"
    );
    expect(screen.getByTestId("extension-checksum-verified-badge")).toBeInTheDocument();
    expect(screen.queryByTestId("extension-digest-matched-badge")).not.toBeInTheDocument();
    await openRailCard(user, "Activity");
    await waitFor(() =>
      expect(screen.getByTestId("extension-logs-status")).toHaveTextContent("Following live")
    );
    expect(screen.getByTestId("extension-logs-lines")).toHaveTextContent("listening on :7788");
    expect(screen.getByTestId("extension-logs-status")).toHaveTextContent("Following live");
  });

  it("Should reserve verified treatment for a curated pinned checksum", async () => {
    const user = userEvent.setup();
    mocks.extensionInstalledFrom = "local_path";

    await renderDetail(extensionDetailData());

    expect(screen.queryByTestId("extension-trust-word")).not.toBeInTheDocument();
    await openRailCard(user, "Advanced");
    expect(screen.queryByTestId("extension-checksum-verified-badge")).not.toBeInTheDocument();
    expect(screen.getByTestId("extension-provenance-checksum")).toHaveTextContent("not pinned");
    expect(screen.getByTestId("extension-source-badge")).toHaveTextContent("Local path");
  });

  it("Should keep update off the rail — the OS-head action owns it", async () => {
    mocks.extensionUpdateAvailable = true;
    mocks.extensionRemoteVersion = "v0.5.2";
    await renderDetail(extensionDetailData({ update_available: true, version: "0.6.0" }));

    expect(screen.queryByTestId("extension-update-action")).not.toBeInTheDocument();
    expect(screen.getByTestId("extension-enabled-switch")).toBeInTheDocument();
  });

  it("Should isolate published-row actions from a workspace dev overlay", async () => {
    const user = userEvent.setup();
    mocks.extensionDev = true;
    mocks.extensionUpdateAvailable = true;
    mocks.extensionOriginPath = "/Users/dev/src/ops-extension";
    mocks.extensionWorkspaceId = "ws_northstar";
    await renderDetail(extensionDetailData());

    expect(screen.getByTestId("extension-trust-word")).toHaveTextContent("Local development copy");
    await openRailCard(user, "Advanced");
    expect(screen.getByTestId("extension-dev-badge")).toHaveTextContent("dev");
    expect(screen.getByTestId("extension-overrides-published-badge")).toHaveTextContent(
      "overrides published"
    );
    expect(screen.getByTestId("extension-origin-path")).toHaveTextContent(
      "/Users/dev/src/ops-extension"
    );
    expect(screen.queryByTestId("extension-update-action")).not.toBeInTheDocument();
    expect(screen.getByTestId("extension-enabled-switch")).toHaveAttribute("aria-disabled", "true");

    await user.click(screen.getByRole("button", { name: "Actions for ops-extension" }));

    expect(await screen.findByRole("menuitem", { name: "Unlink local copy…" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Provenance" })).not.toBeInTheDocument();
  });

  // T-13: Setup… is offered only for an extension that declares inputs.
  it("Should hide Setup… when the extension declares no inputs", async () => {
    const user = userEvent.setup();
    await renderDetail(extensionDetailData());

    await user.click(screen.getByRole("button", { name: "Actions for ops-extension" }));

    expect(await screen.findByRole("menuitem", { name: "Provenance" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: "Setup…" })).not.toBeInTheDocument();
    expect(screen.queryByTestId("marketplace-extension-setup-notice")).not.toBeInTheDocument();
  });

  it("Should open the Setup dialog from Actions when the extension declares inputs", async () => {
    const user = userEvent.setup();
    mocks.extensionInputs = [
      { active: true, id: "pager_token", set: true, state: "set", type: "secret" },
    ];
    await renderDetail(extensionDetailData());

    await user.click(screen.getByRole("button", { name: "Actions for ops-extension" }));
    await user.click(await screen.findByRole("menuitem", { name: "Setup…" }));

    expect(await screen.findByTestId("extension-setup-dialog")).toBeInTheDocument();
    expect(screen.getByTestId("extension-environment-state")).toHaveTextContent("No binding");
    expect(screen.queryByTestId("marketplace-extension-setup-notice")).not.toBeInTheDocument();
  });

  it("Should open the Setup dialog from the missing-inputs notice", async () => {
    const user = userEvent.setup();
    mocks.extensionInputs = [
      { active: false, id: "pager_token", set: false, state: "missing", type: "secret" },
    ];
    mocks.extensionMissingInputs = ["pager_token"];
    await renderDetail(extensionDetailData());

    const notice = screen.getByTestId("marketplace-extension-setup-notice");
    expect(notice).toHaveTextContent("Needs setup: 1 required input");
    await user.click(within(notice).getByRole("button", { name: "Set up" }));

    const dialog = await screen.findByTestId("extension-setup-dialog");
    expect(await within(dialog).findByTestId("extension-input-pager_token")).toHaveFocus();
  });

  // T-20 [US-014.AC-3]: the rail names each unmet dependency with the action that resolves it.
  it("Should show an unmet-dependency notice per dependency on the installed rail", async () => {
    mocks.extensionUnmetDependencies = [
      unmetDependency({ name: "acme-core", min_version: "0.4.0", state: "missing" }),
      unmetDependency({ name: "acme-net", state: "disabled" }),
    ];
    await renderDetail(extensionDetailData());

    const missing = screen.getByTestId("marketplace-extension-dependency-notice-acme-core");
    expect(missing).toHaveTextContent("Missing dependency: acme-core");
    expect(within(missing).getByRole("button", { name: "Install" })).toBeInTheDocument();
    const disabled = screen.getByTestId("marketplace-extension-dependency-notice-acme-net");
    expect(within(disabled).getByRole("button", { name: "Turn on" })).toBeInTheDocument();
  });

  it("Should hold the sections of the page under one announcement while the record loads", async () => {
    let releaseRecord!: () => void;
    const record = new Promise<void>(resolve => (releaseRecord = resolve));
    server.use(
      http.get("*/api/extensions", async () => {
        await record;
        return HttpResponse.json({ extensions: [extensionPayload()] });
      })
    );
    mountDetail(extensionDetailData());

    const loading = await screen.findByTestId("marketplace-extension-manage-loading");
    expect(screen.getAllByRole("status")).toEqual([loading]);
    for (const title of ["What's inside", "Activity", "What it can do"]) {
      expect(screen.getByText(title)).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: title })).not.toBeInTheDocument();
    }

    releaseRecord();
    expect(await screen.findByRole("button", { name: /^What's inside/ })).toBeVisible();
    expect(screen.getByRole("button", { name: /^Activity/ })).toBeVisible();
    expect(screen.queryByTestId("marketplace-extension-manage-loading")).not.toBeInTheDocument();
  });

  it("Should show a recoverable state when installed extension management fails", async () => {
    mocks.extensionError = new Error("Extension detail failed");

    await renderDetail(extensionDetailData());

    expect(screen.getByTestId("marketplace-extension-manage-error")).toHaveTextContent(
      "Extension detail failed"
    );
    expect(screen.getByRole("button", { name: "Retry management" })).toBeInTheDocument();
    // Nothing loads after a failure, so no section keeps a placeholder.
    expect(screen.queryByText("What's inside")).not.toBeInTheDocument();
  });
});
