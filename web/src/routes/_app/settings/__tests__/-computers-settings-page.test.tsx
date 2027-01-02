// Suite: Settings → Computers route page composition (S8 / U1, U2, U7)
// Invariant: ComputersSettingsPage renders loading/error, cloud-unreachable + uninstall banners,
// This computer controls, Computers list, On your account, Add computer, rename dialogs, and Details panel.
import { QueryClient, QueryClientProvider, QueryObserver } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import type { PropsWithChildren } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const state = vi.hoisted(() => ({
  view: {} as Record<string, unknown>,
  topbarSpy: vi.fn(),
}));

vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useRouter: () => ({ state: { location: { href: "/settings/computers" } } }),
}));

vi.mock("@/systems/computers", async () => {
  const actual = await vi.importActual<typeof import("@/systems/computers")>("@/systems/computers");
  return {
    ...actual,
    useComputersSettingsPage: () => state.view,
  };
});

vi.mock("@/systems/settings", async () => {
  const actual = await vi.importActual<typeof import("@/systems/settings")>("@/systems/settings");
  return {
    ...actual,
    SettingsPageFrame: ({ children }: PropsWithChildren) => <main>{children}</main>,
    useSettingsTopbar: (opts: unknown) => state.topbarSpy(opts),
  };
});

import {
  ACCOUNT_DEVICES,
  ACCOUNT_PRESETS,
  ACCOUNT_UNADDED_COMPUTERS,
  ACCOUNT_UNADDED_FREE,
  COMPUTERS_DOWNGRADED,
  COMPUTERS_PRO,
  LOCAL_COMPUTER,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import {
  availableComputersOptions,
  computerRegistryKeys,
  isComputersCloudUnreachableError,
  migrationNoticesOptions,
} from "@/systems/computers";
import { useComputerScopeChanges } from "@/systems/computers/hooks/use-computer-scope-changes";
import { useLocalRemoteControls } from "@/systems/computers/hooks/use-local-remote-controls";
import { createDeferred } from "@/test/event-recorder";
import { ComputersSettingsPage } from "../-computers-settings-page";

function renderComputersPage() {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
  client.setQueryData(migrationNoticesOptions().queryKey, { notices: [] });
  return render(<ComputersSettingsPage />, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
}

function makeView(overrides: Record<string, unknown> = {}) {
  return {
    account: ACCOUNT_PRESETS.pro,
    isGraceMode: false,
    handleGoToSignIn: vi.fn(),
    local: LOCAL_COMPUTER,
    computers: COMPUTERS_PRO,
    unaddedComputers: ACCOUNT_UNADDED_COMPUTERS,
    localDevices: ACCOUNT_DEVICES,
    localPendingApprovals: [],
    currentDeviceIsAdmin: true,
    currentDeviceName: "MacBook Pro",
    cloudUnreachable: false,
    uninstallWarning: null,
    setUninstallWarning: vi.fn(),
    isLoading: false,
    error: null,
    addDialogOpen: false,
    setAddDialogOpen: vi.fn(),
    addComputer: {
      sshSuggestions: [],
      unaddedComputers: ACCOUNT_UNADDED_COMPUTERS,
      controller: {
        method: "ssh",
        setMethod: vi.fn(),
        draft: { host: "", user: "", port: "22", name: "" },
        setDraft: vi.fn(),
        sshStage: "picker",
        setupStatus: null,
        hostKeyPrompt: null,
        secretCountdownSeconds: 180,
        secretError: null,
        isAgentInitiated: false,
        linkedCommitReached: false,
        addedIds: [],
        detectedCommandComputer: null,
        onStartSsh: vi.fn(),
        onTrustHost: vi.fn(),
        onDeclineHost: vi.fn(),
        onSubmitSecret: vi.fn(),
        onConfirmCancel: vi.fn(),
        onRetrySetup: vi.fn(),
        onAddAccountComputer: vi.fn(),
        onBackToPicker: vi.fn(),
        onRemoveLinked: vi.fn(),
      },
    },
    selectedComputer: null,
    detailsTab: "status",
    openDetails: vi.fn(),
    closeDetails: vi.fn(),
    removeTarget: null,
    setRemoveTarget: vi.fn(),
    isRemoving: false,
    renameTarget: null,
    setRenameTarget: vi.fn(),
    renameError: null,
    clearRenameError: vi.fn(),
    isRenaming: false,
    localRename: {
      open: false,
      error: null,
      isPending: false,
      setOpen: vi.fn(),
      clearError: vi.fn(),
      rename: vi.fn(),
    },
    revokeTarget: null,
    setRevokeTarget: vi.fn(),
    revokeApprovalFailure: null,
    isRevoking: false,
    closeRevokeDialog: vi.fn(),
    disableAgentsOpen: false,
    setDisableAgentsOpen: vi.fn(),
    isUpdatingLocalSettings: false,
    loadBalancingEnabled: false,
    distributeSubagents: false,
    hostResources: new Map(),
    automaticLimits: new Map(),
    handleChangeAutomaticLimit: vi.fn(),
    isUpdatingLoadBalancing: false,
    addingAccountId: null,
    liveUpdateState: "idle",
    liveUpdateSteps: [],
    handleRequestToggleRunAgents: vi.fn(),
    handleConfirmDisableAgents: vi.fn(),
    handleToggleLoadBalancing: vi.fn(),
    handleToggleDistributeSubagents: vi.fn(),
    handleChangeLocalWeight: vi.fn(),
    handleChangeComputerWeight: vi.fn(),
    handleToggleRemoteEnabled: vi.fn(),
    handleToggleHostedRoute: vi.fn(),
    handleToggleRequireApproval: vi.fn(),
    handleOpenUpgrade: vi.fn(),
    handleOpenUpgradeFromAdd: vi.fn(),
    fallbackUpgradeSheet: null,
    handleToggleLocalDeviceScope: vi.fn(),
    handleApproveLocalPending: vi.fn(),
    handleDenyLocalPending: vi.fn(),
    handleConfirmRevokeDevice: vi.fn(),
    handleRetryEnableApproval: vi.fn(),
    handleToggleEnabled: vi.fn(),
    handleConfirmRename: vi.fn(),
    handleConfirmRemove: vi.fn(),
    handleRemoveRoute: vi.fn(),
    handleAddAccountComputer: vi.fn(),
    handleRetryConnection: vi.fn(),
    handleToggleComputerScope: vi.fn(),
    handleStartUpdate: vi.fn(),
    handleCheckVersion: vi.fn(),
    handleRetryCloud: vi.fn(),
    ...overrides,
  };
}

describe("ComputersSettingsPage", () => {
  beforeEach(() => {
    state.topbarSpy.mockReset();
    state.view = makeView();
  });

  it("renders This computer, Computers list, and On your account sections", () => {
    renderComputersPage();

    expect(screen.getByTestId("computers-this-computer")).toBeInTheDocument();
    expect(screen.getByTestId("computers-list")).toBeInTheDocument();
    expect(screen.getByTestId("computers-on-account")).toBeInTheDocument();
    expect(within(screen.getByTestId("computers-list")).getByText("devbox")).toBeInTheDocument();
    expect(state.topbarSpy).toHaveBeenCalled();
  });

  it("renders cloud unreachable and uninstall partial-failure banners with actions", () => {
    const retry = vi.fn();
    const dismiss = vi.fn();
    state.view = makeView({
      cloudUnreachable: true,
      uninstallWarning: "Run compozy uninstall on devbox.",
      handleRetryCloud: retry,
      setUninstallWarning: dismiss,
    });

    renderComputersPage();

    expect(screen.getByTestId("computers-cloud-unreachable")).toBeInTheDocument();
    expect(
      within(screen.getByTestId("computers-cloud-unreachable")).queryByRole("link")
    ).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Try again/i }));
    expect(retry).toHaveBeenCalledTimes(1);

    expect(screen.getByTestId("computers-uninstall-warning")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Dismiss" }));
    expect(dismiss).toHaveBeenCalledWith(null);
  });

  it("renders empty state when no remote computers are added and disables local execution switch", () => {
    const openAdd = vi.fn();
    state.view = makeView({
      computers: [],
      unaddedComputers: [],
      setAddDialogOpen: openAdd,
    });

    renderComputersPage();

    expect(screen.getByTestId("computers-empty")).toBeInTheDocument();
    expect(state.topbarSpy).toHaveBeenLastCalledWith({ actions: undefined });
    expect(screen.getByRole("switch", { name: "Run agents on this computer" })).toHaveAttribute(
      "aria-disabled",
      "true"
    );
    expect(screen.getByText(/Add a computer first/i)).toBeInTheDocument();
    expect(screen.queryByTestId("computers-load-balancing")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Add computer/i }));
    expect(openAdd).toHaveBeenCalledWith(true);
  });

  it("renames a computer through the shared rename dialog", () => {
    const handleConfirmRename = vi.fn();
    const target = COMPUTERS_PRO[0]!;
    state.view = makeView({ renameTarget: target, handleConfirmRename });

    renderComputersPage();

    const input = screen.getByLabelText("Display name");
    expect(input).toHaveValue(target.name);
    fireEvent.change(input, { target: { value: " Build box " } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(handleConfirmRename).toHaveBeenCalledWith(target, "Build box");
  });

  it("renames this computer on Cloud only once it is linked", () => {
    const setOpen = vi.fn();
    const rename = vi.fn();
    state.view = makeView({
      local: { ...LOCAL_COMPUTER, name: "Studio Mac", linked: true },
      localRename: {
        open: true,
        error: null,
        isPending: false,
        setOpen,
        clearError: vi.fn(),
        rename,
      },
    });

    renderComputersPage();

    fireEvent.click(screen.getByTestId("rename-this-computer"));
    expect(setOpen).toHaveBeenCalledWith(true);
    const dialog = screen.getByTestId("rename-this-computer-dialog");
    const input = within(dialog).getByLabelText("Computer name");
    expect(input).toHaveValue("Studio Mac");
    fireEvent.change(input, { target: { value: " Renan's MacBook " } });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));
    expect(rename).toHaveBeenCalledWith("Renan's MacBook");
  });

  it("hides the Computer name row while this computer is not linked", () => {
    state.view = makeView({ local: { ...LOCAL_COMPUTER, linked: false } });

    renderComputersPage();

    expect(screen.queryByTestId("rename-this-computer")).not.toBeInTheDocument();
  });

  it("renders Load balancing section and Stop running agents confirmation dialog", () => {
    const onConfirmDisable = vi.fn();
    state.view = makeView({
      loadBalancingEnabled: true,
      disableAgentsOpen: true,
      handleConfirmDisableAgents: onConfirmDisable,
    });

    renderComputersPage();

    expect(screen.getByTestId("computers-load-balancing")).toBeInTheDocument();
    expect(screen.getByText("Stop running agents on this computer?")).toBeInTheDocument();
    expect(screen.getByText(/2 sessions are running here/i)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Stop running agents" }));
    expect(onConfirmDisable).toHaveBeenCalledTimes(1);
  });

  it("wires every S12 paywall surface on Free/downgraded and Hosted route switch on Pro", () => {
    const openUpgrade = vi.fn();
    const openUpgradeFromAdd = vi.fn();
    const toggleHostedRoute = vi.fn();

    // Pro shows interactive Hosted route switch.
    state.view = makeView({
      account: ACCOUNT_PRESETS.pro,
      handleToggleHostedRoute: toggleHostedRoute,
    });
    const { rerender } = renderComputersPage();
    fireEvent.click(screen.getByRole("switch", { name: "Hosted route" }));
    expect(toggleHostedRoute).toHaveBeenCalledTimes(1);

    // Free / downgraded wires Hosted route paywall, Free slot meter, Needs Pro rows, and On your account paywall.
    state.view = makeView({
      account: ACCOUNT_PRESETS.downgraded,
      computers: COMPUTERS_DOWNGRADED,
      unaddedComputers: ACCOUNT_UNADDED_FREE,
      handleOpenUpgrade: openUpgrade,
      handleOpenUpgradeFromAdd: openUpgradeFromAdd,
      addDialogOpen: true,
      addComputer: {
        sshSuggestions: [],
        unaddedComputers: ACCOUNT_UNADDED_FREE,
        controller: {
          method: "ssh",
          setMethod: vi.fn(),
          draft: { host: "testhost2", user: "pedro", port: "22", name: "testhost2" },
          setDraft: vi.fn(),
          sshStage: "plan_limit",
          setupStatus: {
            setup_id: "stp_limit",
            computer_id: null,
            state: "failed",
            step: "admit",
            prompt: null,
            error: {
              code: "plan_limit_reached",
              error: "Free includes 1 remote computer. Upgrade to Pro for unlimited computers.",
            },
          },
          hostKeyPrompt: null,
          secretCountdownSeconds: 180,
          secretError: null,
          isAgentInitiated: false,
          linkedCommitReached: false,
          addedIds: [],
          detectedCommandComputer: null,
          onStartSsh: vi.fn(),
          onTrustHost: vi.fn(),
          onDeclineHost: vi.fn(),
          onSubmitSecret: vi.fn(),
          onConfirmCancel: vi.fn(),
          onRetrySetup: vi.fn(),
          onAddAccountComputer: vi.fn(),
          onBackToPicker: vi.fn(),
          onRemoveLinked: vi.fn(),
        },
      },
    });
    rerender(<ComputersSettingsPage />);

    expect(screen.getByText(/Hosted route is part of Pro/i)).toBeInTheDocument();
    expect(screen.getByText("1 active · 2 need Pro")).toBeInTheDocument();
    expect(
      screen.getByText("This computer can only be reached through the hosted route (Pro)")
    ).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Upgrade to Pro" }));
    expect(openUpgradeFromAdd).toHaveBeenCalledTimes(1);

    state.view = makeView({
      account: ACCOUNT_PRESETS.downgraded,
      computers: COMPUTERS_DOWNGRADED,
      unaddedComputers: ACCOUNT_UNADDED_FREE,
      handleOpenUpgrade: openUpgrade,
      handleOpenUpgradeFromAdd: openUpgradeFromAdd,
      addDialogOpen: false,
    });
    rerender(<ComputersSettingsPage />);

    const upgradeButtons = screen.getAllByRole("button", { name: /^Upgrade$/i });
    expect(upgradeButtons.length).toBeGreaterThanOrEqual(4);
    fireEvent.click(upgradeButtons[0]!);
    expect(openUpgrade).toHaveBeenCalledTimes(1);
  });

  it("UT-138: renders Sign in to use this prompt instead of computers list during grace mode", () => {
    const goToSignIn = vi.fn();
    state.view = makeView({
      account: ACCOUNT_PRESETS.signed_out,
      isGraceMode: true,
      handleGoToSignIn: goToSignIn,
    });

    render(<ComputersSettingsPage />);

    expect(screen.getByTestId("computers-grace-sign-in-prompt")).toHaveTextContent(
      "Sign in to use this."
    );
    expect(screen.queryByTestId("computers-list")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Sign in/i }));
    expect(goToSignIn).toHaveBeenCalledTimes(1);
  });
});

describe("Settings Computers availability", () => {
  it("retries one Cloud failure before reporting an outage and clears the error on recovery", async () => {
    const fail = () =>
      Response.json(
        { code: "account_cloud_unreachable", error: "Cloud unavailable" },
        { status: 503 }
      );
    const succeed = () => Response.json({ computers: [] });
    const fetch = vi
      .fn(async () => succeed())
      .mockResolvedValueOnce(fail())
      .mockResolvedValueOnce(succeed())
      .mockResolvedValueOnce(fail())
      .mockResolvedValueOnce(fail());
    vi.stubGlobal("fetch", fetch);

    const client = new QueryClient({ defaultOptions: { queries: { retryDelay: 0 } } });
    const observer = new QueryObserver(client, availableComputersOptions(false));
    const outage = vi.fn();
    const unsubscribe = observer.subscribe(result => {
      if (isComputersCloudUnreachableError(result.error)) outage();
    });
    try {
      expect((await observer.refetch()).data).toEqual({ computers: [] });
      expect(fetch).toHaveBeenCalledTimes(2);
      expect(outage).not.toHaveBeenCalled();

      const failure = await observer.refetch();
      expect(isComputersCloudUnreachableError(failure.error)).toBe(true);
      expect(fetch).toHaveBeenCalledTimes(4);
      expect(outage).toHaveBeenCalled();

      const recovered = await observer.refetch();
      expect(recovered.error).toBeNull();
      expect(recovered.data).toEqual({ computers: [] });
    } finally {
      unsubscribe();
      client.clear();
      vi.unstubAllGlobals();
    }
  });
});

describe("Settings Computers remote access", () => {
  // Invariant: a request replaces every permission of a device, so two quick switches both stay.
  it("keeps the first permission switch when the second one starts before a new read", async () => {
    const device = {
      id: "dev-phone",
      name: "Phone",
      kind: "mobile",
      admin: false,
      scopes: ["files:read"],
    };
    const saves: { scopes: string[]; answer: () => void }[] = [];
    let reads = 0;
    const fetch = vi.fn(async (request: Request) => {
      const path = new URL(request.url).pathname;
      if (path === "/api/remote") return Response.json({ enabled: true, computer_id: "cmp_local" });
      if (path === "/api/remote/devices") {
        reads += 1;
        // Only the first read answers, so each later value comes from the switches.
        return reads > 1
          ? new Promise<Response>(() => undefined)
          : Response.json({ devices: [device] });
      }
      if (path === "/api/remote/devices/dev-phone") {
        const { scopes } = (await request.json()) as { scopes: string[] };
        return new Promise<Response>(resolve => {
          saves.push({ scopes, answer: () => resolve(Response.json({ ...device, scopes })) });
        });
      }
      throw new Error("offline in this suite");
    });
    vi.stubGlobal("fetch", fetch);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result, unmount } = renderHook(
      () =>
        useLocalRemoteControls({ signedIn: true, streamsAllowed: false, currentDeviceId: null }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );
    const shown = () => [...(result.current.localDevices[0]?.scopesOnLocal ?? [])].sort();

    try {
      await waitFor(() => expect(shown()).toEqual(["files:read"]));
      act(() => {
        result.current.handleToggleLocalDeviceScope(device.id, "sessions:operate", true);
        result.current.handleToggleLocalDeviceScope(device.id, "terminal:operate", true);
      });
      // Both switches move at once, and the requests go one after the other.
      const both = ["files:read", "sessions:operate", "terminal:operate"];
      await waitFor(() => expect(shown()).toEqual(both));
      await waitFor(() => expect(saves).toHaveLength(1));
      expect([...saves[0]!.scopes].sort()).toEqual(["files:read", "sessions:operate"]);
      await act(async () => saves[0]!.answer());
      await waitFor(() => expect(saves).toHaveLength(2));
      expect([...saves[1]!.scopes].sort()).toEqual(both);
      await act(async () => saves[1]!.answer());
      await waitFor(() => expect(client.isMutating()).toBe(0));
      expect(shown()).toEqual(both);
    } finally {
      unmount();
      client.clear();
      vi.unstubAllGlobals();
    }
  });

  // Invariant: a queued switch saves for the device of the click, or the switch would show a change
  // that no request made.
  it("saves a queued computer permission after the account loses this device", async () => {
    const saves: { path: string; body: unknown; answer: () => void }[] = [];
    const fetch = vi.fn(async (request: Request) => {
      const { pathname: path } = new URL(request.url);
      const body: unknown = await request.json();
      return new Promise<Response>(resolve => {
        saves.push({ path, body, answer: () => resolve(Response.json({ id: "dev-web" })) });
      });
    });
    vi.stubGlobal("fetch", fetch);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result, rerender, unmount } = renderHook(
      ({ deviceId }: { deviceId: string | null }) => useComputerScopeChanges(deviceId),
      {
        initialProps: { deviceId: "dev-web" as string | null },
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );
    const computer = { id: "cmp-studio", name: "Studio", next: true, scopes: [] };
    client.setQueryData(computerRegistryKeys.list(), {
      ...DEFAULT_COMPUTERS_LIST,
      computers: [{ ...DEFAULT_COMPUTERS_LIST.computers[0]!, id: computer.id, scopes: [] }],
    });

    try {
      act(() => {
        result.current.changeScope({ ...computer, scope: "sessions:operate" });
        result.current.changeScope({ ...computer, scope: "terminal:operate" });
      });
      await waitFor(() => expect(saves).toHaveLength(1));
      rerender({ deviceId: null });
      await act(async () => saves[0]!.answer());
      await waitFor(() => expect(saves).toHaveLength(2));
      expect(saves[1]).toMatchObject({
        path: "/api/account/devices/dev-web",
        // The second save keeps the permission that the first one added.
        body: { scopes: { "cmp-studio": ["sessions:operate", "terminal:operate"] } },
      });
      await act(async () => saves[1]!.answer());
    } finally {
      unmount();
      client.clear();
      vi.unstubAllGlobals();
    }
  });

  it("waits for status and does not start the fallback after Settings closes", async () => {
    const status = createDeferred<Response>();
    const patch = createDeferred<Response>();
    const postLink = vi.fn(() => Response.json({ computer_id: "cmp_local", enabled: true }));
    const fetch = vi.fn(async (request: Request) => {
      const path = new URL(request.url).pathname;
      if (path === "/api/remote")
        return request.method === "PATCH" ? patch.promise : status.promise;
      if (path === "/api/remote/link") return postLink();
      throw new Error("offline in this suite");
    });
    vi.stubGlobal("fetch", fetch);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result, unmount } = renderHook(
      () => useLocalRemoteControls({ signedIn: true, currentDeviceId: null }),
      {
        wrapper: ({ children }) => (
          <QueryClientProvider client={client}>{children}</QueryClientProvider>
        ),
      }
    );

    try {
      expect(result.current.remoteToggleDisabled).toBe(true);
      act(() => result.current.handleToggleRemoteEnabled(true));
      await act(async () =>
        status.resolve(Response.json({ enabled: false, computer_id: "cmp_stale" }))
      );
      await waitFor(() => expect(result.current.remoteToggleDisabled).toBe(false));
      expect(fetch.mock.calls.map(([request]) => request.method)).toEqual(["GET"]);

      act(() => result.current.handleToggleRemoteEnabled(true));
      await waitFor(() =>
        expect(fetch.mock.calls.some(([request]) => request.method === "PATCH")).toBe(true)
      );
      unmount();
      patch.resolve(
        Response.json({ code: "remote_not_linked", error: "Fixture is unlinked" }, { status: 409 })
      );
      await waitFor(() => expect(client.isMutating()).toBe(0));
      expect(postLink).not.toHaveBeenCalled();
    } finally {
      unmount();
      client.clear();
      vi.unstubAllGlobals();
    }
  });
});
