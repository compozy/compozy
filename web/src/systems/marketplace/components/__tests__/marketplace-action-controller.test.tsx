import { useMarketplaceUpdateRecovery } from "../use-marketplace-update-recovery";
// Invariant: catalog and installed actions retain acquisition identity, consent, and pending ownership.
// Owner: Marketplace action controller; canonical suite: marketplace-action-controller.test.tsx.
// HTTP adapters, navigation, and notifications are the only mocked I/O boundaries.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { setupServer } from "msw/node";
import { http, HttpResponse } from "msw";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { handlers as profileHandlers } from "@/systems/profiles/mocks";
import { handlers as workspaceHandlers } from "@/systems/workspace/mocks";
import { handlers as statusHandlers } from "@/systems/status/mocks";
import { ExtensionsApiError } from "@/systems/extensions/adapters/extensions-api";
import {
  useExtensionInstanceScope,
  useToggleExtension,
  type InstalledExtensionView,
  type ExtensionInstanceScope,
} from "@/systems/extensions";
import { setActiveWorkspaceId } from "@/systems/workspace";
import { workspaceFixtures } from "@/systems/workspace/mocks";
import { resetProfileViews, setProfileView } from "@/systems/profiles/stores/profile-view-store";
import { extensionFixtures } from "@/systems/extensions/mocks";
import { marketplaceCatalogFixture, marketplaceCatalogDetailFixture } from "../../mocks";
import { MarketplaceApiError } from "../../adapters/marketplace-api-error";
import { marketplaceCatalogEntryOptions } from "../../lib/query-options";
import type { MarketplaceCatalogListing } from "../../types";
import { MarketplaceCatalogTrail, MarketplaceInstalledTrail } from "../marketplace-entry-trail";
import { marketplaceSetupState } from "../../lib/marketplace-setup-state";
import { useMarketplaceActionController } from "../use-marketplace-action-controller";

const io = vi.hoisted(() => ({
  install: vi.fn(),
  update: vi.fn(),
  preview: vi.fn(),
  toggle: vi.fn(),
  navigate: vi.fn(),
  success: vi.fn(),
  error: vi.fn(),
}));
vi.mock("../../adapters/marketplace-actions-api", async original => ({
  ...(await original<typeof import("../../adapters/marketplace-actions-api")>()),
  installMarketplaceExtension: io.install,
}));
vi.mock("@/systems/extensions/adapters/extensions-api", async original => ({
  ...(await original<typeof import("@/systems/extensions/adapters/extensions-api")>()),
  updateExtension: io.update,
  previewExtensionInstall: io.preview,
  setExtensionEnablement: io.toggle,
}));
vi.mock("sonner", () => ({ toast: { error: io.error, success: io.success } }));
vi.mock("@tanstack/react-router", async original => ({
  ...(await original<typeof import("@tanstack/react-router")>()),
  useNavigate: () => io.navigate,
}));
const server = setupServer(...profileHandlers, ...workspaceHandlers, ...statusHandlers);
const clients: QueryClient[] = [];
beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
afterAll(() => server.close());
afterEach(() => {
  cleanup();
  setActiveWorkspaceId(null);
  resetProfileViews();
  clients.splice(0).forEach(client => client.clear());
  server.resetHandlers();
});
beforeEach(() => {
  vi.resetAllMocks();
  io.install.mockResolvedValue({ extension: extensionFixtures[0] });
  io.update.mockResolvedValue(undefined);
  io.toggle.mockResolvedValue({});
  // A required input exercises install review. Inline Add uses a preview without inputs.
  io.preview.mockImplementation(async (request: { ref: string }) => ({
    inputs: [installRegion],
    declared_profiles: [{ create: false, credentials: [], name: "default" }],
    name: request.ref.split("/").pop(),
    placements: [],
  }));
});
const installRegion = {
  id: "install_region",
  prompt: "Install region",
  type: "identifier",
  required: true,
  binding: { type: "url_query", name: "region" },
};
const installRegionInput = { install_region: { value: "eu" } };

async function fillInstallRegion() {
  fireEvent.change(await screen.findByLabelText("Install region"), { target: { value: "eu" } });
}

const verified = marketplaceCatalogFixture.items[0]!;
const unverified = marketplaceCatalogFixture.items[1]!;
const blocked = marketplaceCatalogFixture.items[2]!;
function Harness({
  entries,
  item,
  scope,
}: {
  entries: MarketplaceCatalogListing[];
  item?: InstalledExtensionView;
  scope?: ExtensionInstanceScope;
}) {
  const actions = useMarketplaceActionController(scope);
  const destination = useExtensionInstanceScope();
  return (
    <>
      <output aria-label="Destination">
        {destination.workspaceId}:{destination.profileName}
      </output>
      {entries.map((entry, index) => (
        <div key={`${entry.source_ref}:${entry.entry_id}`}>
          <button
            type="button"
            onClick={() =>
              entry.update_available ? actions.update(entry) : actions.install(entry)
            }
          >
            Run {index}
          </button>
          <output aria-label={`Pending ${index}`}>
            {actions.isEntryPending(entry) ? "pending" : "idle"}
          </output>
          <output aria-label={`Flash ${index}`}>
            {actions.isEntryFlashing(entry) ? "flashing" : "idle"}
          </output>
          <button type="button" onClick={() => actions.endEntryFlash(entry)}>
            End flash {index}
          </button>
        </div>
      ))}
      {item ? (
        <MarketplaceInstalledTrail
          item={item}
          pending={actions.isItemPending(item)}
          onUpdate={actions.updateInstalled}
          onToggleEnabled={actions.toggleEnabled}
        />
      ) : null}
      {actions.dialogs}
    </>
  );
}
/** One catalog row trail driven by the controller, as Browse renders it (no detail link). */
function RowHarness({
  entry,
  item,
}: {
  entry: MarketplaceCatalogListing;
  item?: InstalledExtensionView;
}) {
  const actions = useMarketplaceActionController();
  const destination = useExtensionInstanceScope();
  const failure = actions.enableFailureFor(entry);
  const pending = actions.isEntryPending(entry);
  return (
    <>
      <output aria-label="Destination">
        {destination.workspaceId}:{destination.profileName}
      </output>
      <output aria-label="Announcement">{actions.announcement}</output>
      <MarketplaceCatalogTrail
        entry={entry}
        onInstall={actions.install}
        onUpdate={actions.update}
        pending={pending}
        setup={{
          state: marketplaceSetupState({
            entry,
            item: item ?? null,
            inventoryPending: false,
            pending,
            enableFailed: failure !== null,
          }),
          enableCause: failure?.cause.error,
          enabling: actions.isEntryEnabling(entry),
          onRetry: () => actions.retryEnable(entry),
          onTurnOn: () => undefined,
        }}
      />
      {actions.dialogs}
    </>
  );
}
function InstalledToggle({ name }: { name: string }) {
  const toggle = useToggleExtension();
  return (
    <button
      type="button"
      onClick={() =>
        toggle.mutate({ enabled: true, name, profileName: extensionFixtures[0]!.profile })
      }
    >
      Installed toggle
    </button>
  );
}
function renderRow(entry: MarketplaceCatalogListing, item?: InstalledExtensionView) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  clients.push(client);
  server.use(http.get("*/api/extensions", () => HttpResponse.json({ extensions: [] })));
  const view = render(
    <QueryClientProvider client={client}>
      <RowHarness entry={entry} item={item} />
    </QueryClientProvider>
  );
  return {
    ...view,
    /** Leave the page and open another one on the same cache, as Browse → View all does. */
    remountRow: (next: MarketplaceCatalogListing, nextItem?: InstalledExtensionView) => {
      view.unmount();
      return render(
        <QueryClientProvider client={client}>
          <RowHarness entry={next} item={nextItem} />
        </QueryClientProvider>
      );
    },
    /** The Installed page's own switch, on the same cache as the row. */
    renderInstalledToggle: (name: string) =>
      render(
        <QueryClientProvider client={client}>
          <InstalledToggle name={name} />
        </QueryClientProvider>
      ),
    rerenderRow: (next: MarketplaceCatalogListing, nextItem?: InstalledExtensionView) =>
      view.rerender(
        <QueryClientProvider client={client}>
          <RowHarness entry={next} item={nextItem} />
        </QueryClientProvider>
      ),
  };
}
const gateFree = (request: { ref: string }) =>
  Promise.resolve({
    inputs: [],
    declared_profiles: [{ create: false, credentials: [], name: "default" }],
    name: request.ref.split("/").pop(),
    placements: [],
  });
function setup(
  entries: MarketplaceCatalogListing[],
  item?: InstalledExtensionView,
  scope?: ExtensionInstanceScope
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  clients.push(client);
  server.use(
    http.get("*/api/extensions", () =>
      HttpResponse.json({
        extensions: item
          ? [item.extension]
          : entries
              .filter(entry => entry.installed_name)
              .map(entry => ({
                ...extensionFixtures[0]!,
                name: entry.installed_name,
                marketplace: entry,
              })),
      })
    )
  );
  return render(
    <QueryClientProvider client={client}>
      <Harness entries={entries} item={item} scope={scope} />
    </QueryClientProvider>
  );
}
function installed(entry: MarketplaceCatalogListing): InstalledExtensionView {
  return {
    extension: { ...extensionFixtures[0]!, name: "local-kit", enabled: false, marketplace: entry },
    listing: entry,
    updateAvailable: true,
  };
}

describe("useMarketplaceActionController", () => {
  // Invariant: the shared form validates declared fields and submits the approved catalog acquisition once.
  // Owner: Marketplace controller/form integration; canonical suite: marketplace-action-controller.test.tsx.
  it("Should collect typed inputs and submit the approved digest with Enter [UT-039]", async () => {
    io.preview.mockResolvedValueOnce({
      name: "kit",
      inputs: [
        {
          id: "token",
          prompt: "API key",
          type: "secret",
          required: true,
          binding: { type: "env", name: "TOKEN" },
        },
        {
          id: "region",
          prompt: "Region",
          type: "identifier",
          required: false,
          default: "eu",
          binding: { type: "url_query", name: "region" },
        },
        {
          id: "enabled",
          prompt: "Enabled",
          type: "boolean",
          required: true,
          default: false,
          binding: { type: "env", name: "ENABLED" },
        },
      ],
      declared_profiles: [],
      placements: [],
    });
    setup([verified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    const secret = await screen.findByLabelText("API key");
    expect(secret).toHaveAttribute("type", "password");
    expect(screen.getByLabelText("Region")).toHaveValue("eu");
    expect(screen.getByRole("switch", { name: "Enabled" })).not.toBeChecked();
    expect(screen.getByRole("button", { name: "Add" })).toBeDisabled();
    fireEvent.change(secret, { target: { value: "a".repeat(8193) } });
    expect(await screen.findByText("Too long (max 8 KB)")).toBeVisible();
    expect(secret).toHaveAttribute("aria-invalid", "true");
    expect(screen.getByRole("button", { name: "Add" })).toBeDisabled();
    fireEvent.change(secret, { target: { value: "literal-secret" } });
    await user.click(secret);
    await user.keyboard("{Enter}");
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    expect(io.install).toHaveBeenCalledWith(
      expect.objectContaining({
        source: "curated",
        expected_digest: verified.digest_sha256,
        inputs: {
          token: { value: "literal-secret" },
          region: { value: "eu" },
          enabled: { value: false },
        },
      })
    );
    expect(io.preview).toHaveBeenCalledOnce();
    expect(io.error).not.toHaveBeenCalled();
  });
  it("Should finish Add inline when every field is optional and leave them empty [UT-039]", async () => {
    io.preview.mockResolvedValueOnce({
      name: "kit",
      inputs: [
        {
          id: "token",
          prompt: "Optional API key",
          type: "secret",
          required: false,
          binding: { type: "env", name: "TOKEN" },
        },
        {
          id: "enabled",
          prompt: "Enabled",
          type: "boolean",
          required: false,
          binding: { type: "env", name: "ENABLED" },
        },
      ],
      declared_profiles: [],
      placements: [],
    });
    setup([verified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    // Optional inputs are no gate: nothing to decide, so no review dialog.
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(io.install.mock.calls[0]![0]).not.toHaveProperty("inputs");
  });
  it("Should open review when a required input's default is empty [UT-039]", async () => {
    io.preview.mockResolvedValueOnce({
      name: "kit",
      inputs: [
        {
          id: "workspace",
          prompt: "Workspace",
          type: "string",
          required: true,
          default: "",
          binding: { type: "env", name: "WORKSPACE" },
        },
      ],
      declared_profiles: [],
      placements: [],
    });
    setup([verified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    // An empty default is no value: Add stops at review instead of skipping the install.
    const field = await screen.findByLabelText("Workspace");
    expect(field).toHaveValue("");
    expect(io.install).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "Add" })).toBeDisabled();
    await user.type(field, "acme");
    await user.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    expect(io.install).toHaveBeenCalledWith(
      expect.objectContaining({ inputs: { workspace: { value: "acme" } } })
    );
  });
  it("Should open the shared input step after an update and preserve values on failure [UT-039]", async () => {
    const definition = {
      id: "region",
      prompt: "Region",
      type: "identifier",
      required: true,
      binding: { type: "url_query", name: "region" },
    };
    io.update
      .mockRejectedValueOnce(
        new ExtensionsApiError("Configure", 422, "daemon", {
          code: "extension_inputs_required",
          requiredInputs: ["region"],
          inputDefinitions: [definition],
        })
      )
      .mockRejectedValueOnce(new Error("publication failed"))
      .mockResolvedValue(undefined);
    setup([{ ...verified, installed: true, installed_name: "kit", update_available: true }]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    const field = await screen.findByLabelText("Region");
    expect(screen.getByRole("button", { name: "Update" })).toBeDisabled();
    await user.type(field, "eu");
    await user.keyboard("{Enter}");
    await waitFor(() =>
      expect(io.error).toHaveBeenCalledWith("publication failed", expect.anything())
    );
    expect(screen.getByLabelText("Region")).toHaveValue("eu");
    await user.click(screen.getByRole("button", { name: "Update" }));
    await waitFor(() => expect(io.update).toHaveBeenCalledTimes(3));
    expect(io.update).toHaveBeenLastCalledWith("kit", {
      profile: "default",
      scope: "global",
      allow_unverified: false,
      version: verified.version,
      inputs: { region: { value: "eu" } },
    });
    expect(io.preview).not.toHaveBeenCalled();
  });
  it("Should show configuration readiness from the installed extension", () => {
    const item = installed(verified);
    item.extension = { ...item.extension, missing_inputs: ["token"] };
    setup([], item);
    expect(screen.getByText("Needs configuration")).toBeVisible();
    expect(screen.getByRole("switch")).toBeInTheDocument();
  });

  it("Should block forbidden acquisitions before preview or consent", async () => {
    setup([blocked, { ...verified, entry_id: "disabled", installable: false }]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await user.click(screen.getByRole("button", { name: "Run 1" }));
    expect(io.preview).not.toHaveBeenCalled();
    expect(io.install).not.toHaveBeenCalled();
    expect(screen.queryByTestId("extension-trust-dialog")).not.toBeInTheDocument();
  });
  // Invariant: reviewed destination and secret draft cannot cross a workspace/profile switch.
  // Invariant: the displayed destination and confirmed request follow the same captured scope/profile.
  // Owner: acquisition controller; canonical suite here, real scope stores and mocked HTTP I/O.
  it("Should bind acquisition to its destination and discard inputs after a profile switch", async () => {
    const workspaceId = workspaceFixtures[0]!.id;
    setActiveWorkspaceId(workspaceId);
    setProfileView({ kind: "profile", profile: "marketing" });
    io.preview.mockResolvedValue({
      name: "scoped-kit",
      declared_profiles: [],
      placements: [],
      inputs: [
        {
          id: "token",
          prompt: "Access token",
          type: "secret",
          required: true,
          binding: { type: "env", name: "TOKEN" },
        },
      ],
    });
    setup([{ ...verified, name: "Scoped Kit" }]);
    await waitFor(() =>
      expect(screen.getByRole("status", { name: "Destination" })).toHaveTextContent(
        `${workspaceId}:marketing`
      )
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await screen.findByRole("heading", { name: "Add Scoped Kit" });
    expect(screen.getByTestId("extension-install-destination")).toHaveTextContent(
      "This project · marketing"
    );
    expect(io.preview).toHaveBeenLastCalledWith(
      expect.objectContaining({
        scope: "workspace",
        workspace_id: workspaceId,
        profile: "marketing",
      })
    );
    await user.type(screen.getByLabelText("Access token"), "discard-this-draft");
    void act(() => setProfileView({ kind: "profile", profile: "consulting" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await screen.findByRole("heading", { name: "Add Scoped Kit" });
    expect(screen.getByTestId("extension-install-destination")).toHaveTextContent(
      "This project · consulting"
    );
    expect(screen.getByLabelText("Access token")).toHaveValue("");
    await user.type(screen.getByLabelText("Access token"), "current-draft");
    await user.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() =>
      expect(io.install).toHaveBeenCalledWith(
        expect.objectContaining({
          scope: "workspace",
          workspace_id: workspaceId,
          profile: "consulting",
          inputs: { token: { value: "current-draft" } },
        })
      )
    );
  });

  it("Should discard a late preview after switching workspaces", async () => {
    const first = workspaceFixtures[0]!.id;
    const second = workspaceFixtures[1]!.id;
    setActiveWorkspaceId(first);
    const result = { name: "late-kit", inputs: [], declared_profiles: [], placements: [] };
    let resolvePreview!: (value: typeof result) => void;
    io.preview.mockReturnValueOnce(
      new Promise<typeof result>(resolve => {
        resolvePreview = resolve;
      })
    );
    setup([verified]);
    await waitFor(() =>
      expect(screen.getByRole("status", { name: "Destination" })).toHaveTextContent(first)
    );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await waitFor(() => expect(io.preview).toHaveBeenCalledOnce());
    act(() => setActiveWorkspaceId(second));
    await waitFor(() =>
      expect(screen.getByRole("status", { name: "Destination" })).toHaveTextContent(second)
    );
    await act(async () => {
      resolvePreview(result);
    });
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
    expect(io.install).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await screen.findByRole("dialog");
    expect(io.preview).toHaveBeenLastCalledWith(
      expect.objectContaining({ workspace_id: second, scope: "workspace" })
    );
  });

  // Invariant: install success reports authorization still required by the returned server status.
  // Owner: Marketplace action notifications; canonical suite: marketplace-action-controller.
  it("Should explain required authorization after a successful install [US-003.AC-4]", async () => {
    io.install.mockResolvedValueOnce({
      extension: {
        ...extensionFixtures[0]!,
        mcp_servers: [
          {
            name: "api",
            owner: "extension:otel-bridge",
            transport: "http",
            launch: "https://example.com",
            status: "needs_authorization",
          },
        ],
      },
    });
    setup([verified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await fillInstallRegion();
    await user.click(await screen.findByRole("button", { name: "Add" }));
    await waitFor(() =>
      expect(io.success).toHaveBeenCalledWith(
        "otel-bridge added",
        expect.objectContaining({
          description: "Needs authorization before it can run",
        })
      )
    );
  });

  it("Should pin preview and confirmed install to the listed digest and show the installed destination", async () => {
    io.preview.mockResolvedValueOnce({
      inputs: [installRegion],
      declared_profiles: [{ create: true, credentials: [], name: "observability" }],
      name: "otel-bridge",
      placements: [],
    });
    setup([verified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    expect(await screen.findByRole("heading", { name: "Add otel-bridge" })).toBeVisible();
    expect(screen.getByText("Creates profile observability")).toBeVisible();
    const request = {
      profile: "default",
      scope: "global",
      allow_unverified: false,
      enable: true,
      expected_digest: verified.digest_sha256,
      ref: verified.install_slug,
      replace: false,
      source: "curated",
      version: verified.version,
    };
    expect(io.preview).toHaveBeenCalledWith(request);
    expect(io.install).not.toHaveBeenCalled();
    await fillInstallRegion();
    await user.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() =>
      expect(io.install).toHaveBeenCalledWith({
        ...request,
        inputs: installRegionInput,
      })
    );
    await waitFor(() =>
      expect(screen.getByRole("status", { name: "Flash 0" })).toHaveTextContent("flashing")
    );
    const toast = io.success.mock.calls.find(call => call[0] === "otel-bridge added");
    expect(toast).toBeDefined();
    toast![1].action.onClick();
    expect(io.navigate).toHaveBeenCalledWith({ search: {}, to: "/marketplace/installed" });
    await user.click(screen.getByRole("button", { name: "End flash 0" }));
    expect(screen.getByRole("status", { name: "Flash 0" })).toHaveTextContent("idle");
  });
  it("Should refetch a changed acquisition and require confirmation of its new digest [UT-038]", async () => {
    const detail = marketplaceCatalogDetailFixture(verified.entry_id)!;
    const digest = "e".repeat(64);
    const current = {
      ...detail,
      entry: { ...detail.entry, digest_sha256: digest, version: "2.0.0" },
    };
    let reads = 0;
    server.use(
      http.get("*/api/marketplace/entries/:entryId", ({ params, request }) => {
        reads++;
        expect(params.entryId).toBe(verified.entry_id);
        expect(new URL(request.url).searchParams.get("source")).toBe(verified.source);
        return HttpResponse.json(current);
      })
    );
    io.install.mockRejectedValueOnce(
      new MarketplaceApiError("The acquired package changed", 409, "extension_source_changed")
    );
    setup([verified]);
    clients
      .at(-1)!
      .setQueryData(
        marketplaceCatalogEntryOptions({ entryId: verified.entry_id, source: verified.source })
          .queryKey,
        detail
      );
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await fillInstallRegion();
    await user.click(await screen.findByRole("button", { name: "Add" }));
    await waitFor(() => expect(io.preview).toHaveBeenCalledTimes(2));
    expect(reads).toBe(1);
    expect(io.install).toHaveBeenCalledTimes(1);
    expect(io.preview).toHaveBeenLastCalledWith(
      expect.objectContaining({ expected_digest: digest, version: "2.0.0" })
    );
    expect(io.error).toHaveBeenCalledWith(
      "The acquired package changed",
      expect.objectContaining({
        description: "extension_source_changed",
      })
    );
    await fillInstallRegion();
    await waitFor(() => expect(screen.getByRole("button", { name: "Add" })).toBeEnabled());
    await user.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(io.install).toHaveBeenCalledTimes(2));
    expect(io.install).toHaveBeenLastCalledWith(
      expect.objectContaining({ expected_digest: digest, version: "2.0.0" })
    );
  });

  it("Should refresh a stale listing rejected during preview before any install", async () => {
    const detail = marketplaceCatalogDetailFixture(verified.entry_id)!;
    const digest = "e".repeat(64);
    let reads = 0;
    server.use(
      http.get("*/api/marketplace/entries/:entryId", () => {
        reads++;
        return HttpResponse.json({ ...detail, entry: { ...detail.entry, digest_sha256: digest } });
      })
    );
    io.preview.mockRejectedValueOnce(
      new ExtensionsApiError("The listing changed", 409, "daemon", {
        code: "extension_source_changed",
      })
    );
    setup([verified]);
    await userEvent.click(screen.getByRole("button", { name: "Run 0" }));
    expect(await screen.findByRole("button", { name: "Add" })).toBeVisible();
    expect(reads).toBe(1);
    expect(io.preview).toHaveBeenCalledTimes(2);
    expect(io.preview).toHaveBeenLastCalledWith(
      expect.objectContaining({ expected_digest: digest })
    );
    expect(io.install).not.toHaveBeenCalled();
    expect(io.error).toHaveBeenCalledWith(
      "The listing changed",
      expect.objectContaining({
        description: "extension_source_changed",
      })
    );
  });

  it.each(["blocked", "another origin"])(
    "Should refuse a refreshed acquisition that is %s",
    async reason => {
      const detail = marketplaceCatalogDetailFixture(verified.entry_id)!;
      const entry =
        reason === "blocked"
          ? { ...detail.entry, installable: false, install_blocker: "Publisher blocked by policy" }
          : { ...detail.entry, source_ref: "https://example.com/replaced-catalog" };
      server.use(
        http.get("*/api/marketplace/entries/:entryId", () =>
          HttpResponse.json({ ...detail, entry })
        )
      );
      io.install.mockRejectedValueOnce(
        new MarketplaceApiError("Changed", 409, "extension_source_changed")
      );
      setup([verified]);
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Run 0" }));
      await fillInstallRegion();
      await user.click(await screen.findByRole("button", { name: "Add" }));
      await waitFor(() =>
        expect(io.error).toHaveBeenLastCalledWith(
          reason === "blocked"
            ? "Publisher blocked by policy"
            : "The catalog entry now belongs to another origin. Review it before installing.",
          expect.anything()
        )
      );
      expect(screen.queryByRole("button", { name: "Add" })).not.toBeInTheDocument();
      expect(io.install).toHaveBeenCalledTimes(1);
      expect(io.preview).toHaveBeenCalledTimes(1);
    }
  );

  it("Should reject duplicate preview and confirmation presses before a render [UT-038]", async () => {
    let finish!: (value: unknown) => void;
    io.install.mockImplementationOnce(
      () =>
        new Promise(resolve => {
          finish = resolve;
        })
    );
    setup([verified]);
    const start = screen.getByRole("button", { name: "Run 0" });
    act(() => {
      start.click();
      start.click();
    });
    await fillInstallRegion();
    const confirm = await screen.findByRole("button", { name: "Add" });
    expect(io.preview).toHaveBeenCalledTimes(1);
    act(() => {
      confirm.click();
      confirm.click();
    });
    await waitFor(() => expect(io.install).toHaveBeenCalledTimes(1));
    await act(async () => finish({ extension: extensionFixtures[0] }));
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Add" })).not.toBeInTheDocument()
    );
    expect(io.success).toHaveBeenCalledTimes(1);
  });

  it("Should close a failed install review and retain its error code [UT-038]", async () => {
    io.install.mockRejectedValueOnce(
      new MarketplaceApiError("The source is unreachable", 503, "source_unreachable")
    );
    setup([verified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await fillInstallRegion();
    await user.click(await screen.findByRole("button", { name: "Add" }));
    await waitFor(() =>
      expect(io.error).toHaveBeenCalledWith(
        "The source is unreachable",
        expect.objectContaining({
          description: "source_unreachable",
        })
      )
    );
    expect(screen.queryByRole("button", { name: "Add" })).not.toBeInTheDocument();
    expect(screen.getByRole("status", { name: "Pending 0" })).toHaveTextContent("idle");
    expect(io.install).toHaveBeenCalledTimes(1);
    expect(io.preview).toHaveBeenCalledTimes(1);
  });

  it("Should require new trust consent when a refreshed acquisition becomes unverified", async () => {
    const detail = marketplaceCatalogDetailFixture(verified.entry_id)!;
    const entry = { ...detail.entry, digest_sha256: "e".repeat(64), trust: unverified.trust };
    server.use(
      http.get("*/api/marketplace/entries/:entryId", () => HttpResponse.json({ ...detail, entry }))
    );
    io.install.mockRejectedValueOnce(
      new MarketplaceApiError("Changed", 409, "extension_source_changed")
    );
    setup([verified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await fillInstallRegion();
    await user.click(await screen.findByRole("button", { name: "Add" }));
    expect(await screen.findByTestId("extension-trust-dialog")).toBeVisible();
    expect(io.install).toHaveBeenCalledTimes(1);
    expect(io.preview).toHaveBeenCalledTimes(1);
  });

  it("Should require unverified consent and preserve a failed preview for retry", async () => {
    setup([unverified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    expect(await screen.findByTestId("extension-trust-dialog")).toBeVisible();
    expect(io.preview).not.toHaveBeenCalled();
    io.preview.mockRejectedValueOnce(new Error("policy changed"));
    await user.click(screen.getByTestId("extension-trust-confirm"));
    expect(await screen.findByRole("alert")).toHaveTextContent("policy changed");
    expect(io.install).not.toHaveBeenCalled();
    await user.click(screen.getByTestId("extension-trust-confirm"));
    expect(
      await screen.findByRole("heading", {
        name: `Add ${unverified.install_slug!.split("/").pop()}`,
      })
    ).toBeVisible();
    await fillInstallRegion();
    await user.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() =>
      expect(io.install).toHaveBeenCalledWith({
        profile: "default",
        scope: "global",
        allow_unverified: true,
        inputs: installRegionInput,
        enable: true,
        expected_digest: unverified.digest_sha256,
        ref: unverified.install_slug,
        replace: false,
        source: "curated",
        version: unverified.version,
      })
    );
  });
  it.each([undefined, "ws_selected"])(
    "Should update the resolved installation scope %s from a workspace view",
    async workspaceId => {
      setActiveWorkspaceId(workspaceFixtures[0]!.id);
      const entry = {
        ...verified,
        installed: true,
        installed_name: "local-kit",
        update_available: true,
      };
      const item = installed(entry);
      item.extension = { ...item.extension, workspace_id: workspaceId, profile: "marketing" };
      const scope = { profileName: "marketing", workspaceId: workspaceId ?? null };
      setup([entry], item, scope);
      server.use(
        http.get("*/api/extensions", ({ request }) => {
          const url = new URL(request.url);
          return HttpResponse.json({
            extensions:
              url.searchParams.get("profile") === "marketing" &&
              url.searchParams.get("workspace") === (workspaceId ?? null)
                ? [item.extension]
                : [],
          });
        })
      );
      await userEvent.click(screen.getByRole("button", { name: "Run 0" }));
      await waitFor(() =>
        expect(io.update).toHaveBeenCalledWith("local-kit", {
          profile: "marketing",
          scope: workspaceId ? "workspace" : "global",
          ...(workspaceId ? { workspace_id: workspaceId } : {}),
          allow_unverified: false,
          version: entry.version,
        })
      );
    }
  );

  it("Should update the installed name and gate an unverified update before granting consent", async () => {
    setup([
      { ...verified, installed: true, installed_name: "manifest-otel", update_available: true },
      { ...unverified, installed: true, installed_name: "manifest-slack", update_available: true },
    ]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await waitFor(() =>
      expect(io.update).toHaveBeenCalledWith("manifest-otel", {
        profile: "default",
        scope: "global",
        allow_unverified: false,
        version: verified.version,
      })
    );
    await user.click(screen.getByRole("button", { name: "Run 1" }));
    expect(await screen.findByTestId("extension-trust-dialog")).toBeVisible();
    expect(io.update).toHaveBeenCalledTimes(1);
    await user.click(screen.getByRole("button", { name: "Update anyway" }));
    await waitFor(() =>
      expect(io.update).toHaveBeenLastCalledWith("manifest-slack", {
        profile: "default",
        scope: "global",
        allow_unverified: true,
        version: unverified.version,
      })
    );
    expect(io.install).not.toHaveBeenCalled();
  });
  it.each(["default", "captured"])(
    "Should keep pending actions and toggle on the installed profile %s",
    async profile => {
      let finish!: () => void;
      io.update.mockReturnValueOnce(
        new Promise<void>(resolve => {
          finish = resolve;
        })
      );
      const item = installed(verified);
      item.extension = { ...item.extension, profile };
      setup([], item);
      const user = userEvent.setup();
      const update = screen.getByRole("button", { name: `Update ${verified.name}` });
      const toggle = screen.getByRole("switch", { name: `Enable ${verified.name}` });
      await user.click(update);
      await waitFor(() => expect(update).toBeDisabled());
      expect(toggle).toHaveAttribute("aria-disabled", "true");
      await user.click(toggle);
      expect(io.toggle).not.toHaveBeenCalled();
      await user.click(update);
      expect(io.update).toHaveBeenCalledTimes(1);
      expect(io.update).toHaveBeenCalledWith("local-kit", {
        profile,
        scope: "global",
        allow_unverified: false,
        version: verified.version,
      });
      await act(async () => finish());
      await waitFor(() => expect(toggle).not.toHaveAttribute("aria-disabled", "true"));
      await user.click(toggle);
      await waitFor(() => expect(io.toggle).toHaveBeenCalledWith("local-kit", profile, true));
    }
  );
  it("Should use the listing title during update recovery and send the installed ID", async () => {
    io.update
      .mockRejectedValueOnce(
        new ExtensionsApiError("Configure", 422, "daemon", {
          code: "extension_inputs_required",
          requiredInputs: ["region"],
          inputDefinitions: [
            {
              id: "region",
              prompt: "Region",
              type: "identifier",
              required: true,
              binding: { type: "url_query", name: "region" },
            },
          ],
        })
      )
      .mockResolvedValueOnce(undefined);
    setup([], installed(verified));
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: `Update ${verified.name}` }));
    expect(await screen.findByRole("heading", { name: `Update ${verified.name}` })).toBeVisible();
    await user.type(screen.getByLabelText("Region"), "eu");
    await user.click(screen.getByRole("button", { name: "Update" }));
    await waitFor(() =>
      expect(io.success).toHaveBeenCalledWith(
        `${verified.name} updated to v${verified.version.replace(/^[vV]+/, "")}`
      )
    );
    expect(io.update).toHaveBeenLastCalledWith(
      "local-kit",
      expect.objectContaining({
        inputs: { region: { value: "eu" } },
      })
    );
  });

  it("Should require fresh consent for an unverified installed-row update", async () => {
    const item = installed(unverified);
    item.extension = { ...extensionFixtures[1]!, name: "local-kit", marketplace: unverified };
    setup([], item);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: `Update ${unverified.name}` }));
    expect(io.update).not.toHaveBeenCalled();
    expect(
      await screen.findByRole("heading", { name: `Update ${unverified.name}?` })
    ).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Update anyway" }));
    await waitFor(() =>
      expect(io.update).toHaveBeenCalledWith("local-kit", {
        profile: "default",
        scope: "global",
        allow_unverified: true,
        version: unverified.version,
      })
    );
    await waitFor(() =>
      expect(screen.queryByTestId("extension-trust-dialog")).not.toBeInTheDocument()
    );
  });

  it("Should release pending state after acquisition failure", async () => {
    io.preview.mockRejectedValueOnce(new Error("registry unavailable"));
    setup([verified]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    await waitFor(() =>
      expect(io.error).toHaveBeenCalledWith("registry unavailable", expect.anything())
    );
    expect(screen.getByRole("status", { name: "Pending 0" })).toHaveTextContent("idle");
  });
  it("Should isolate pending actions with the same entry id in different origins", async () => {
    let first!: (value: unknown) => void;
    let second!: (value: unknown) => void;
    io.preview
      .mockReturnValueOnce(
        new Promise(resolve => {
          first = resolve;
        })
      )
      .mockReturnValueOnce(
        new Promise(resolve => {
          second = resolve;
        })
      );
    setup([verified, { ...verified, source: "team", source_ref: "git:team" }]);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: "Run 0" }));
    expect(screen.getByRole("status", { name: "Pending 0" })).toHaveTextContent("pending");
    expect(screen.getByRole("status", { name: "Pending 1" })).toHaveTextContent("idle");
    await user.click(screen.getByRole("button", { name: "Run 1" }));
    const preview = { name: "kit", inputs: [], declared_profiles: [], placements: [] };
    await act(async () => first(preview));
    await waitFor(() =>
      expect(screen.getByRole("status", { name: "Pending 0", hidden: true })).toHaveTextContent(
        "idle"
      )
    );
    expect(screen.getByRole("status", { name: "Pending 1", hidden: true })).toHaveTextContent(
      "pending"
    );
    await act(async () => second(preview));
  });
  it.each(["curated", "marketplace"] as const)(
    "Should retain portable-package consent and the approved acquisition for %s",
    async source => {
      const fixture = marketplaceCatalogFixture.items.find(
        entry => entry.format === "agent-plugin"
      )!;
      const portable =
        source === "curated"
          ? fixture
          : {
              ...fixture,
              source: "team",
              source_ref: "github:team/plugins",
              install_slug: `team/${fixture.entry_id}`,
            };
      setup([portable]);
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: "Run 0" }));
      const dialog = await screen.findByTestId("extension-trust-dialog");
      expect(dialog).toHaveTextContent("Unsigned package");
      expect(dialog).not.toHaveTextContent(/permission|grant/i);
      expect(io.install).not.toHaveBeenCalled();
      await user.click(screen.getByTestId("extension-trust-confirm"));
      await screen.findByRole("heading", { name: `Add ${portable.name}` });
      await fillInstallRegion();
      await user.click(screen.getByRole("button", { name: "Add" }));
      await waitFor(() =>
        expect(io.install).toHaveBeenCalledWith({
          profile: "default",
          scope: "global",
          allow_unverified: true,
          inputs: installRegionInput,
          enable: true,
          expected_digest: portable.digest_sha256,
          ref: portable.install_slug,
          replace: false,
          source,
          version: portable.version,
        })
      );
    }
  );
});

// Invariant: input recovery retries the same scoped update without losing prior fields or consent.
// Owner: Marketplace update controller; canonical suite: marketplace-action-controller.test.tsx.
// Invariant: Add installs and enables in one call, opening review only when a gate decides, and an
// enable failure stays on the row with Retry (US-005, ADR-003).
// Owner: Marketplace action controller; canonical suite: marketplace-action-controller.test.tsx.
describe("Add", () => {
  // UT-027 [US-005.AC-1]: nothing to decide → no dialog, one install with enable:true.
  it("Should add a verified entry with no gate inline with enable:true [UT-027]", async () => {
    io.preview.mockImplementation(gateFree);
    renderRow(verified);
    await userEvent.click(screen.getByRole("button", { name: `Add ${verified.name}` }));
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(io.install.mock.calls[0]![0]).toMatchObject({
      enable: true,
      expected_digest: verified.digest_sha256,
      ref: verified.install_slug,
    });
    expect(io.install.mock.calls[0]![0]).not.toHaveProperty("inputs");
    expect(await screen.findByRole("status", { name: "Announcement" })).toHaveTextContent(
      `${verified.name} added · Ready`
    );
  });

  // UT-028 [US-005.AC-2]: a required input opens review; its confirm still enables.
  it("Should open review for a required input and confirm with enable:true and the input [UT-028]", async () => {
    io.preview.mockResolvedValueOnce({
      name: "kit",
      inputs: [
        {
          id: "LINEAR_API_KEY",
          prompt: "Linear API key",
          type: "secret",
          required: true,
          binding: { type: "env", name: "LINEAR_API_KEY" },
        },
      ],
      declared_profiles: [],
      placements: [],
    });
    renderRow(verified);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: `Add ${verified.name}` }));
    const field = await screen.findByLabelText("Linear API key");
    expect(io.install).not.toHaveBeenCalled();
    fireEvent.change(field, { target: { value: "lin_123" } });
    await user.click(screen.getByRole("button", { name: "Add" }));
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    expect(io.install.mock.calls[0]![0]).toMatchObject({
      enable: true,
      inputs: { LINEAR_API_KEY: { value: "lin_123" } },
    });
  });

  // UT-029 [US-005.EC-1]: installed but not enabled → Couldn't turn on + Retry, Retry enables.
  it("Should keep an enable failure on the row and retry the enable [UT-029]", async () => {
    io.preview.mockImplementation(gateFree);
    io.install.mockResolvedValueOnce({
      extension: { ...extensionFixtures[0]!, name: "otel-local", enabled: false },
      enable_error: { code: "extension_start_failed", error: "binary missing" },
    });
    const view = renderRow(verified);
    await userEvent.click(screen.getByRole("button", { name: `Add ${verified.name}` }));
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    // The daemon now lists it installed; the inventory reports it off.
    const added = { ...verified, installed: true, installed_name: "otel-local" };
    const off: InstalledExtensionView = {
      extension: { ...extensionFixtures[0]!, name: "otel-local", enabled: false },
      listing: added,
      updateAvailable: false,
    };
    view.rerenderRow(added, off);
    const word = await screen.findByTestId(`marketplace-enable-failed-${verified.entry_id}`);
    expect(word).toHaveTextContent("Couldn't turn on");
    // The failure needs the user to act, so its toast outlives the default few seconds.
    expect(io.error).toHaveBeenCalledWith(`Added ${verified.name} but couldn't turn it on`, {
      description: "binary missing",
      duration: 10_000,
    });
    expect(screen.getByRole("status", { name: "Announcement" })).toHaveTextContent(
      `Added ${verified.name} but couldn't turn it on: binary missing`
    );
    // Leaving Browse for the category page keeps the failure and its cause on the same row.
    view.remountRow(added, off);
    expect(
      await screen.findByRole("button", { name: `Retry turning on ${verified.name}` })
    ).toHaveAccessibleDescription("Added but couldn't turn on: binary missing");
    // A Retry the daemon rejects with {error, code} keeps the row and describes it with that answer.
    const invalid =
      "extension.mcp_server.env.DEMO_API_KEY must move secret-like values to secret_env";
    io.toggle.mockRejectedValueOnce(
      new ExtensionsApiError(invalid, 422, "daemon", { code: "extension_invalid" })
    );
    await userEvent.click(
      screen.getByRole("button", { name: `Retry turning on ${verified.name}` })
    );
    await waitFor(() =>
      expect(
        screen.getByRole("button", { name: `Retry turning on ${verified.name}` })
      ).toHaveAccessibleDescription(`Added but couldn't turn on: ${invalid}`)
    );
    // One Retry, one toast: the row's own, keyed so a later Retry replaces it.
    const retryToasts = io.error.mock.calls.filter(call => call[0] === invalid);
    expect(retryToasts).toEqual([
      [
        invalid,
        expect.objectContaining({ description: "extension_invalid", id: expect.any(String) }),
      ],
    ]);
    expect(screen.getByRole("status", { name: "Announcement" })).toHaveTextContent(invalid);
    await userEvent.click(
      screen.getByRole("button", { name: `Retry turning on ${verified.name}` })
    );
    await waitFor(() => expect(io.toggle).toHaveBeenCalledTimes(2));
    expect(io.toggle).toHaveBeenLastCalledWith("otel-local", extensionFixtures[0]!.profile, true);
    await waitFor(() =>
      expect(screen.queryByTestId(`marketplace-enable-failed-${verified.entry_id}`)).toBeNull()
    );
    expect(screen.getByRole("status", { name: "Announcement" })).toHaveTextContent(
      `${verified.name} turned on`
    );
  });

  // Invariant: one enable in flight per row; a second Retry before the first answers is a no-op,
  // and the row's key clears once the enable settles.
  it("Should run one enable per row while it is in flight", async () => {
    io.preview.mockImplementation(gateFree);
    io.install.mockResolvedValueOnce({
      extension: { ...extensionFixtures[0]!, name: "otel-local", enabled: false },
      enable_error: { code: "extension_start_failed", error: "binary missing" },
    });
    const view = renderRow(verified);
    await userEvent.click(screen.getByRole("button", { name: `Add ${verified.name}` }));
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    const added = { ...verified, installed: true, installed_name: "otel-local" };
    view.rerenderRow(added, {
      extension: { ...extensionFixtures[0]!, name: "otel-local", enabled: false },
      listing: added,
      updateAvailable: false,
    });
    let finish!: () => void;
    io.toggle.mockImplementationOnce(
      () =>
        new Promise(resolve => {
          finish = () => resolve({});
        })
    );
    const retry = await screen.findByRole("button", { name: `Retry turning on ${verified.name}` });
    fireEvent.click(retry);
    fireEvent.click(retry);
    await waitFor(() => expect(retry).toBeDisabled());
    expect(io.toggle).toHaveBeenCalledTimes(1);
    await act(async () => finish());
    await waitFor(() =>
      expect(screen.getByRole("status", { name: "Announcement" })).toHaveTextContent(
        `${verified.name} turned on`
      )
    );
  });

  // Invariant: a recorded enable failure ends when its instance turns on from any surface, so a
  // later turn-off shows Turn on again instead of the stale "Couldn't turn on".
  it("Should clear an enable failure once the Installed toggle turns the instance on", async () => {
    io.preview.mockImplementation(gateFree);
    io.install.mockResolvedValueOnce({
      extension: { ...extensionFixtures[0]!, name: "otel-local", enabled: false },
      enable_error: { code: "extension_start_failed", error: "binary missing" },
    });
    const view = renderRow(verified);
    await userEvent.click(screen.getByRole("button", { name: `Add ${verified.name}` }));
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    const added = { ...verified, installed: true, installed_name: "otel-local" };
    const withEnabled = (enabled: boolean): InstalledExtensionView => ({
      extension: { ...extensionFixtures[0]!, name: "otel-local", enabled },
      listing: added,
      updateAvailable: false,
    });
    view.rerenderRow(added, withEnabled(false));
    expect(
      await screen.findByTestId(`marketplace-enable-failed-${verified.entry_id}`)
    ).toBeVisible();
    // The Installed page turns the same instance on with its own toggle, not the row's Retry.
    view.renderInstalledToggle("otel-local");
    await userEvent.click(screen.getByRole("button", { name: "Installed toggle" }));
    await waitFor(() =>
      expect(io.toggle).toHaveBeenCalledWith("otel-local", extensionFixtures[0]!.profile, true)
    );
    // Turned off again later: the row offers Turn on, not the old failure.
    view.rerenderRow(added, withEnabled(false));
    expect(await screen.findByTestId(`marketplace-turn-on-${verified.entry_id}`)).toBeVisible();
    expect(screen.queryByTestId(`marketplace-enable-failed-${verified.entry_id}`)).toBeNull();
  });

  // Invariant [astra F2]: an enable failure belongs to the destination its Add named; a late
  // answer never paints, nor retries, the same origin in another profile.
  it("Should keep a late enable failure in the destination its Add started in", async () => {
    setProfileView({ kind: "profile", profile: "marketing" });
    io.preview.mockImplementation(gateFree);
    let finishInstall!: () => void;
    io.install.mockImplementationOnce(
      (request: { profile: string }) =>
        new Promise(resolve => {
          finishInstall = () =>
            resolve({
              extension: {
                ...extensionFixtures[0]!,
                name: "otel-local",
                profile: request.profile,
                enabled: false,
              },
              enable_error: { code: "extension_start_failed", error: "binary missing" },
            });
        })
    );
    const view = renderRow(verified);
    await waitFor(() =>
      expect(screen.getByRole("status", { name: "Destination" })).toHaveTextContent(":marketing")
    );
    await userEvent.click(screen.getByRole("button", { name: `Add ${verified.name}` }));
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    expect(io.install.mock.calls[0]![0]).toMatchObject({ profile: "marketing" });
    void act(() => setProfileView({ kind: "profile", profile: "consulting" }));
    await waitFor(() =>
      expect(screen.getByRole("status", { name: "Destination" })).toHaveTextContent(":consulting")
    );
    await act(async () => finishInstall());
    // The same origin, installed and off in consulting: it offers Turn on, not marketing's Retry.
    const added = { ...verified, installed: true, installed_name: "otel-local" };
    const offIn = (profile: string): InstalledExtensionView => ({
      extension: { ...extensionFixtures[0]!, name: "otel-local", profile, enabled: false },
      listing: added,
      updateAvailable: false,
    });
    view.rerenderRow(added, offIn("consulting"));
    expect(await screen.findByTestId(`marketplace-turn-on-${verified.entry_id}`)).toBeVisible();
    expect(screen.queryByTestId(`marketplace-enable-failed-${verified.entry_id}`)).toBeNull();
    void act(() => setProfileView({ kind: "profile", profile: "marketing" }));
    view.rerenderRow(added, offIn("marketing"));
    await userEvent.click(
      await screen.findByRole("button", { name: `Retry turning on ${verified.name}` })
    );
    await waitFor(() => expect(io.toggle).toHaveBeenCalledWith("otel-local", "marketing", true));
  });

  // UT-030 [US-005.AC-4, EC-4]: a second press while the first is in flight sends nothing.
  it("Should send one install for two quick Add presses [UT-030]", async () => {
    let releasePreview!: () => void;
    const previewGate = new Promise<void>(resolve => (releasePreview = resolve));
    io.preview.mockImplementation(async (request: { ref: string }) => {
      await previewGate;
      return gateFree(request);
    });
    renderRow(verified);
    const add = screen.getByRole("button", { name: `Add ${verified.name}` });
    fireEvent.click(add);
    fireEvent.click(add);
    expect(await screen.findByRole("button", { name: `Adding ${verified.name}` })).toBeDisabled();
    releasePreview();
    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    expect(io.preview).toHaveBeenCalledOnce();
  });
});

// T-20 [US-014]: Add previews dependencies, gates each one in order, and installs them jointly.
// Invariant: no dependency is installed without its own consent; a cancel or too-old dependency sends nothing.
describe("Add with dependencies", () => {
  const CORE_DIGEST = "a".repeat(64);
  const UTIL_DIGEST = "e".repeat(64);
  const LOG_DIGEST = "c".repeat(64);
  const blockedCore = {
    missing: {},
    version_unmet: {
      installed_version: "0.3.0",
      retry_command: "compozy extension update acme-core --scope global",
    },
    // An installed dependency no update reaches: the daemon names no command (G-7).
    not_updatable: { state: "version_unmet", installed_version: "0.3.0" },
    // A missing dependency whose source only offers a version below min_version (G-4).
    source_too_old: { state: "version_unmet", version: "0.3.5" },
    // A different copy another profile uses; dependency installs never replace it (G-3).
    installed_elsewhere: {
      installed_version: "0.3.0",
      retry_command: "compozy extension update acme-core --scope global --profile other",
    },
    // Another cell's copy no command can bring to min_version.
    elsewhere_no_command: { state: "installed_elsewhere", installed_version: "0.3.0" },
  } as const;
  const dependencyPreview = (
    state:
      | "missing"
      | "version_unmet"
      | "not_updatable"
      | "source_too_old"
      | "installed_elsewhere"
      | "elsewhere_no_command" = "missing"
  ) => ({
    name: "kit",
    inputs: [],
    declared_profiles: [],
    placements: [],
    dependencies: [
      {
        name: "acme-core",
        source: "github",
        ref: "acme/core",
        min_version: "0.4.0",
        required_by: ["acme-net", "kit"],
        depth: 2,
        state,
        version: "0.5.1",
        digest_sha256: CORE_DIGEST,
        consent_required: true,
        ...blockedCore[state],
      },
      {
        name: "acme-net",
        source: "curated",
        ref: "acme/net",
        required_by: ["kit"],
        depth: 1,
        state: "disabled",
        installed_version: "1.0.0",
        registry_tier: "unverified",
      },
      {
        name: "acme-util",
        source: "github",
        ref: "acme/util",
        required_by: ["kit"],
        depth: 1,
        state: "missing",
        version: "1.0.0",
        digest_sha256: UTIL_DIGEST,
        consent_required: true,
      },
      {
        name: "acme-log",
        source: "curated",
        ref: "acme/log",
        required_by: ["kit"],
        depth: 1,
        state: "missing",
        version: "2.0.0",
        digest_sha256: LOG_DIGEST,
        registry_tier: "community",
      },
      {
        name: "acme-met",
        source: "curated",
        ref: "acme/met",
        required_by: ["kit"],
        depth: 1,
        state: "met",
      },
    ],
  });

  it("Should list Also installs, confirm each dependency gate in order, and send per-dependency consent", async () => {
    io.preview.mockResolvedValueOnce(dependencyPreview());
    io.install.mockResolvedValueOnce({
      dependencies_installed: ["acme-core", "acme-net"],
      extension: extensionFixtures[0],
    });
    renderRow(verified);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: `Add ${verified.name}` }));

    const section = await screen.findByRole("region", { name: "Also installs" });
    expect(within(section).getByTestId("extension-install-dependency-acme-core")).toHaveTextContent(
      "Not verified"
    );
    const net = within(section).getByTestId("extension-install-dependency-acme-net");
    expect(net).toHaveTextContent("Turns on");
    // A disabled unverified dependency keeps its tier and shows its installed version (B-7).
    expect(net).toHaveTextContent("Not verified");
    expect(net).toHaveTextContent("1.0.0");
    expect(within(section).getByTestId("extension-install-dependency-acme-log")).toHaveTextContent(
      "Checked by CompozyOS"
    );
    expect(within(section).queryByTestId("extension-install-dependency-acme-met")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Add" }));

    expect(await screen.findByTestId("extension-trust-dialog")).toHaveTextContent(
      "Install acme-core?"
    );
    expect(screen.queryByTestId("extension-install-summary-dialog")).toBeNull();
    await user.click(screen.getByTestId("extension-trust-confirm"));
    expect(await screen.findByTestId("extension-trust-dialog")).toHaveTextContent(
      "Install acme-util?"
    );
    expect(io.install).not.toHaveBeenCalled();
    await user.click(screen.getByTestId("extension-trust-confirm"));

    await waitFor(() => expect(io.install).toHaveBeenCalledOnce());
    const request = io.install.mock.calls[0]![0];
    expect(request).toMatchObject({
      enable: true,
      expected_digest: verified.digest_sha256,
      with_dependencies: true,
      dependencies: {
        "acme-core": { expected_digest: CORE_DIGEST, allow_unverified: true },
        "acme-util": { expected_digest: UTIL_DIGEST, allow_unverified: true },
        "acme-log": { expected_digest: LOG_DIGEST },
      },
    });
    // No blanket consent: the dependent's own request keeps allow_unverified off.
    expect(request.allow_unverified).toBe(false);
    expect(request.dependencies).not.toHaveProperty("acme-met");
    await waitFor(() =>
      expect(io.success).toHaveBeenCalledWith(
        `${verified.name} added with acme-core, acme-net`,
        expect.anything()
      )
    );
  });

  it("Should name the dependencies a failed Add already installed", async () => {
    io.preview.mockResolvedValueOnce(dependencyPreview());
    io.install.mockRejectedValueOnce(
      new MarketplaceApiError(
        "acme-log failed to install",
        422,
        "extension_inputs_required",
        false,
        {
          dependenciesInstalled: ["acme-core", "acme-net"],
        }
      )
    );
    renderRow(verified);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: `Add ${verified.name}` }));
    await screen.findByRole("region", { name: "Also installs" });
    await user.click(screen.getByRole("button", { name: "Add" }));
    await user.click(await screen.findByTestId("extension-trust-confirm"));
    await user.click(await screen.findByTestId("extension-trust-confirm"));

    await waitFor(() =>
      expect(io.error).toHaveBeenCalledWith(
        "acme-log failed to install",
        expect.objectContaining({
          description: "Installed first: acme-core, acme-net · extension_inputs_required",
        })
      )
    );
    expect(io.success).not.toHaveBeenCalled();
  });

  it("Should abort the whole Add when a dependency gate is canceled", async () => {
    io.preview.mockResolvedValueOnce(dependencyPreview());
    renderRow(verified);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: `Add ${verified.name}` }));
    await screen.findByRole("region", { name: "Also installs" });
    await user.click(screen.getByRole("button", { name: "Add" }));

    const gate = await screen.findByTestId("extension-trust-dialog");
    expect(gate).toHaveTextContent("Install acme-core?");
    await user.click(within(gate).getByRole("button", { name: "Cancel" }));

    await waitFor(() => expect(screen.queryByTestId("extension-trust-dialog")).toBeNull());
    expect(screen.queryByTestId("extension-install-summary-dialog")).toBeNull();
    expect(io.install).not.toHaveBeenCalled();
  });

  it("Should block Add with update guidance when a dependency is too old", async () => {
    io.preview.mockResolvedValueOnce(dependencyPreview("version_unmet"));
    renderRow(verified);
    const user = userEvent.setup();
    await user.click(screen.getByRole("button", { name: `Add ${verified.name}` }));

    const row = await screen.findByTestId("extension-install-dependency-acme-core");
    expect(row).toHaveTextContent(
      "Update acme-core to 0.4.0 or later first: run compozy extension update acme-core --scope global"
    );
    const add = screen.getByRole("button", { name: "Add" });
    expect(add).toBeDisabled();
    await user.click(add);
    expect(screen.queryByTestId("extension-trust-dialog")).toBeNull();
    expect(io.install).not.toHaveBeenCalled();
  });

  it.each([
    ["source_too_old", "Its source has no version of acme-core at 0.4.0 or later"],
    [
      "not_updatable",
      "No update of acme-core reaches 0.4.0. Reinstall it from a source with 0.4.0 or later first",
    ],
    [
      "elsewhere_no_command",
      "Another profile or project uses a different copy of acme-core. Reinstall it there from a source with 0.4.0 or later first",
    ],
    [
      "installed_elsewhere",
      "Another profile or project uses a different copy of acme-core. Run compozy extension update acme-core --scope global --profile other first",
    ],
  ] as const)(
    "Should block Add without update or consent prompts when acme-core is %s",
    async (state, guidance) => {
      io.preview.mockResolvedValueOnce(dependencyPreview(state));
      renderRow(verified);
      const user = userEvent.setup();
      await user.click(screen.getByRole("button", { name: `Add ${verified.name}` }));

      const row = await screen.findByTestId("extension-install-dependency-acme-core");
      expect(row).toHaveTextContent(guidance);
      expect(row).not.toHaveTextContent("Update acme-core to");
      const add = screen.getByRole("button", { name: "Add" });
      expect(add).toBeDisabled();
      await user.click(add);
      expect(screen.queryByTestId("extension-trust-dialog")).toBeNull();
      expect(io.install).not.toHaveBeenCalled();
    }
  );
});

describe("Marketplace update recovery", () => {
  const definitions = [
    {
      id: "region",
      prompt: "Region",
      type: "identifier",
      required: true,
      binding: { type: "url_query", name: "region" },
    },
  ];
  it("Should preserve scope and prior inputs across input confirmation", async () => {
    const mutate = vi
      .fn()
      .mockRejectedValueOnce(
        new ExtensionsApiError("Configure", 422, "daemon", {
          code: "extension_inputs_required",
          requiredInputs: ["region"],
          inputDefinitions: definitions,
        })
      )
      .mockResolvedValue(undefined);
    const notify = vi.fn();
    const { result } = renderHook(() => useMarketplaceUpdateRecovery(mutate, notify));
    const request = {
      name: "kit",
      body: {
        scope: "workspace" as const,
        workspace_id: "ws-one",
        profile: "growth",
        allow_unverified: true,
        inputs: { token: { vault_ref: "vault:extensions/kit/TOKEN" } },
      },
    };
    await act(async () => {
      await result.current.runUpdate("Kit", request, action => action());
    });
    expect(result.current.recovery?.definitions).toEqual(definitions);
    act(() => result.current.confirm({}));
    expect(mutate).toHaveBeenCalledTimes(1);
    await act(async () => {
      result.current.confirm({ region: "eu" });
      result.current.confirm({ region: "eu" });
    });
    expect(mutate).toHaveBeenCalledTimes(2);
    expect(mutate).toHaveBeenLastCalledWith({
      ...request,
      body: {
        ...request.body,
        inputs: { ...request.body.inputs, region: { value: "eu" } },
      },
    });
    expect(result.current.recovery).toBeNull();
    expect(notify).toHaveBeenCalledOnce();
  });
  it("Should preserve entered inputs when another required field appears", async () => {
    const missing = (id: string) =>
      new MarketplaceApiError("Configure", 422, "extension_inputs_required", false, {
        requiredInputs: [id],
        inputDefinitions: [{ ...definitions[0]!, id }],
      });
    const mutate = vi
      .fn()
      .mockRejectedValueOnce(missing("region"))
      .mockRejectedValueOnce(missing("project"))
      .mockResolvedValue(undefined);
    const { result } = renderHook(() => useMarketplaceUpdateRecovery(mutate, vi.fn()));
    await act(async () => {
      await result.current.runUpdate("Kit", { name: "kit", body: {} }, action => action());
    });
    await act(async () => {
      result.current.confirm({ region: "eu" });
    });
    await act(async () => {
      result.current.confirm({ project: "app" });
    });
    expect(mutate).toHaveBeenLastCalledWith({
      name: "kit",
      body: { inputs: { region: { value: "eu" }, project: { value: "app" } } },
    });
  });
  it("Should keep a refused update editable and prevent dismissal while submitting", async () => {
    let rejectUpdate!: (error: Error) => void;
    const mutate = vi
      .fn()
      .mockRejectedValueOnce(
        new ExtensionsApiError("Configure", 422, "daemon", {
          code: "extension_inputs_required",
          requiredInputs: ["region"],
          inputDefinitions: definitions,
        })
      )
      .mockImplementationOnce(
        () =>
          new Promise((_resolve, reject) => {
            rejectUpdate = reject;
          })
      );
    const { result } = renderHook(() => useMarketplaceUpdateRecovery(mutate, vi.fn()));
    await act(async () => {
      await result.current.runUpdate("Kit", { name: "kit", body: {} }, action => action());
    });
    act(() => {
      result.current.confirm({ region: "eu" });
      result.current.dismiss();
    });
    expect(result.current.pending).toBe(true);
    expect(result.current.recovery?.definitions).toEqual(definitions);
    await act(async () => {
      rejectUpdate(new Error("publication failed"));
    });
    expect(result.current.pending).toBe(false);
    expect(result.current.recovery?.definitions).toEqual(definitions);
    act(() => result.current.dismiss());
    expect(result.current.recovery).toBeNull();
  });
});
