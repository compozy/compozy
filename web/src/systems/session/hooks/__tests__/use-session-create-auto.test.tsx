// Suite: Session create Auto placement and local execution off (US-014, US-015, UT-106)
// Invariant: Selecting Auto previews placement via POST /api/computers/placement, displays
//            "Auto → <computer>" with the reason and the candidates of the daemon, posts
//            computer="auto" with the fields of the preview and navigates to the server-placed
//            computer_id; when local execution is off and no computer is eligible, the draft
//            enters no_eligible_computer and Send is disabled; This computer is omitted when
//            local_run_agents is false. A candidate without the project offers Add project when
//            this device can change that computer and the project has an origin.
// Boundary IN: SessionCreateDialogHost, useSessionCreateDialogViewModel, useComputerPlacement.
// Boundary OUT: Backend placement scoring and daemon session creation (Go UT-100..UT-104, IT-090..IT-091).

import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider } from "@compozy/ui";
import type { AgentPayload } from "@/systems/agent";
import { agentFixtures } from "@/systems/agent/mocks";
import * as computerProjectsApi from "@/systems/computers/adapters/computer-projects-api";
import * as computersApi from "@/systems/computers/adapters/computers-api";
import type { ComputerPayload } from "@/systems/computers";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import * as workspaceApi from "@/systems/workspace/adapters/workspace-api";
import type { WorkspacePayload } from "@/systems/workspace";

import { SessionCreateDialogHost } from "../../components/session-create-dialog-host";
import { createSessionCreateStore } from "../../stores/session-create-store";

const { mockMutateAsync, mockNavigate, mockUseAgents, mockActive } = vi.hoisted(() => ({
  mockMutateAsync: vi.fn(),
  mockNavigate: vi.fn(),
  mockUseAgents: vi.fn(),
  mockActive: {
    current: {
      breadthMode: "focused" as "focused" | "all",
      pending: false,
      projectWorkspaces: [] as WorkspacePayload[],
      dataScope: { kind: "project", workspaceId: "ws_local_api" } as {
        kind: "project";
        workspaceId: string;
      },
    },
  },
}));

vi.mock("@tanstack/react-router", () => ({ useNavigate: () => mockNavigate }));

vi.mock("@/systems/agent/hooks/use-agents", () => ({
  useAgents: (workspaceId: string, options?: unknown) => mockUseAgents(workspaceId, options),
}));

vi.mock("@/systems/workspace", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/workspace")>();
  return {
    ...actual,
    useActiveWorkspace: () => mockActive.current,
    useUserHomeDir: () => "/Users/pedro",
  };
});

vi.mock("@/systems/workspace/hooks/use-worktrees", () => ({
  useWorktrees: () => ({
    data: {
      repo: { git_backed: true },
      worktrees: [{ id: "wt_ready", name: "feat/api", state: "ready" }],
    },
  }),
}));

vi.mock("@/systems/workspace/hooks/use-worktree-materialization", () => ({
  useWorktreeMaterialization: () => ({
    status: "idle",
    worktree: undefined,
    cancel: vi.fn(),
    recover: vi.fn(),
    reset: vi.fn(),
    retry: vi.fn(),
    start: vi.fn(),
  }),
}));

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => ({ aggregate: false, destination: "default" }),
    useProfiles: () => ({ data: [] }),
  };
});

vi.mock("../use-session-actions", () => ({
  useCreateSession: () => ({ mutateAsync: mockMutateAsync, isPending: false }),
}));

const WORKSPACE_API: WorkspacePayload = {
  id: "ws_local_api",
  name: "api",
  root_dir: "/Users/pedro/Dev/api",
  add_dirs: [],
  default_agent: "general",
  created_at: "2026-11-01T00:00:00Z",
  updated_at: "2026-11-01T00:00:00Z",
};

const GENERAL_AGENT: AgentPayload = {
  ...agentFixtures[0]!,
  name: "general",
  label: "General",
};

const STUDIO_COMPUTER: ComputerPayload = {
  id: "cmp_studio",
  account_id: "acc_1",
  name: "studio",
  enabled: true,
  status: "connected",
  plan_state: "ok",
  version: "0.8.0",
  platform: "darwin_arm64",
  route_in_use: { id: "rt_1", kind: "direct", label: "via LAN" },
  routes: [],
  scopes: ["sessions:operate"],
  diagnosis: null,
  protocol: { min: 1, max: 1 },
  load_balancing_weight: 100,
  added_at: "2026-11-01T00:00:00Z",
  last_connected_at: "2026-11-24T12:00:00Z",
};

function createWrapper(queryClient: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>{children}</TooltipProvider>
    </QueryClientProvider>
  );
}

describe("SessionCreateDialog Auto placement & local execution off (US-014, US-015, UT-106)", () => {
  beforeEach(() => {
    mockMutateAsync.mockReset();
    mockNavigate.mockReset();
    mockUseAgents.mockReturnValue({ data: [GENERAL_AGENT] });
    vi.spyOn(workspaceApi, "fetchWorkspaces").mockResolvedValue([WORKSPACE_API]);
    mockActive.current = {
      breadthMode: "focused",
      pending: false,
      projectWorkspaces: [WORKSPACE_API],
      dataScope: { kind: "project", workspaceId: WORKSPACE_API.id },
    };
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("US-015: resolves Auto → studio from placement preview, submits computer='auto', and navigates to placed computer_id", async () => {
    const user = userEvent.setup();
    vi.spyOn(computersApi, "fetchComputers").mockResolvedValue({
      local: {
        run_agents: true,
        load_balancing: true,
        distribute_subagents: false,
        load_balancing_weight: 50,
      },
      computers: [STUDIO_COMPUTER],
    });
    vi.spyOn(computersApi, "fetchHostResources").mockResolvedValue({
      cpu_count: 12,
      agents: { occupied: 0, limit: 6, limit_source: "calculated" },
      on_battery: null,
      disk_available: null,
      cpu_util: 0.2,
      mem_total: 32_000_000_000,
      mem_available: 20_000_000_000,
      sampled_at: new Date().toISOString(),
    });
    const previewSpy = vi.spyOn(computersApi, "previewComputerPlacement").mockResolvedValue({
      computer_id: "cmp_studio",
      name: "studio",
      workspace_id: "ws_studio_api",
      reason: "local_full",
      message: "This computer is at its automatic limit (4 of 4 agents).",
      candidates: [
        {
          computer_id: "cmp_studio",
          name: "studio",
          preference: 50,
          agents: { occupied: 0, limit: 6 },
          state: "selected",
        },
        {
          computer_id: "local",
          name: "macbook",
          preference: 100,
          agents: { occupied: 4, limit: 4 },
          state: "automatic_limit_reached",
        },
      ],
    });
    mockMutateAsync.mockRejectedValueOnce(new Error("The connection closed."));
    mockMutateAsync.mockResolvedValue({
      ...primarySessionFixture,
      id: "sess-auto-1",
      agent_name: "general",
      workspace_id: "ws_studio_api",
      computer_id: "cmp_studio",
    });

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = createSessionCreateStore();
    store.trigger.dialogOpened({
      agentName: "general",
      workspaceId: WORKSPACE_API.id,
      folderId: "sf-releases",
      environment: { kind: "worktree", worktreeId: "wt_ready" },
    });

    render(
      <SessionCreateDialogHost
        activeWorkspace={WORKSPACE_API}
        agents={[GENERAL_AGENT]}
        dataScope={{ kind: "project", workspaceId: WORKSPACE_API.id }}
        projectWorkspaceId={WORKSPACE_API.id}
        store={store}
      />,
      { wrapper: createWrapper(queryClient) }
    );

    const picker = await screen.findByTestId("session-create-run-on");
    await user.click(picker);
    await user.click(screen.getByTestId("session-create-run-on-item-auto"));

    // The preview and the create send the same fields.
    const placementFields = {
      workspace: WORKSPACE_API.id,
      agent_name: "general",
      worktree: "wt_ready",
      folder_id: "sf-releases",
    };
    await waitFor(() => {
      expect(previewSpy).toHaveBeenLastCalledWith(
        placementFields,
        "default",
        expect.any(AbortSignal)
      );
      expect(screen.getByTestId("session-create-run-on")).toHaveTextContent("Auto");
      expect(screen.getByTestId("session-create-run-on")).toHaveTextContent("→ studio");
      expect(screen.getByTestId("auto-resolution-reason")).toHaveTextContent(
        "This computer is at its automatic limit (4 of 4 agents)."
      );
    });
    // The rows keep the order of the daemon, although this computer has the higher preference.
    expect(
      within(screen.getByTestId("auto-resolution-panel"))
        .getAllByRole("listitem")
        .map(row => row.textContent)
    ).toEqual(["studioChosen0 of 6 agents", "This computerFull · 4 of 4 agents"]);

    await user.click(screen.getByTestId("session-create-submit"));
    await waitFor(() => expect(mockMutateAsync).toHaveBeenCalledTimes(1));
    expect(mockMutateAsync).toHaveBeenLastCalledWith({
      ...placementFields,
      computer: "auto",
      profile: "default",
      idempotency_key: expect.any(String),
    });

    // The same request again has the same key, so the daemon does not start a second session.
    await waitFor(() => expect(screen.getByTestId("session-create-submit")).toBeEnabled());
    await user.click(screen.getByTestId("session-create-submit"));
    await waitFor(() => {
      expect(mockMutateAsync).toHaveBeenCalledTimes(2);
      expect(mockMutateAsync.mock.calls[1]).toEqual(mockMutateAsync.mock.calls[0]);
      expect(mockNavigate).toHaveBeenCalledWith(
        expect.objectContaining({
          to: "/agents/$name/sessions/$id",
          params: { name: "general", id: "sess-auto-1" },
          search: expect.objectContaining({ computer: "cmp_studio" }),
        })
      );
    });
  });

  it("UT-106: with local execution off and every connected computer Manual only or missing repo, enters no_eligible_computer and disables Send", async () => {
    const user = userEvent.setup();
    vi.spyOn(computersApi, "fetchComputers").mockResolvedValue({
      local: {
        run_agents: false,
        load_balancing: true,
        distribute_subagents: false,
        load_balancing_weight: 50,
      },
      computers: [{ ...STUDIO_COMPUTER, load_balancing_weight: 0 }],
    });
    vi.spyOn(computersApi, "fetchHostResources").mockResolvedValue({
      cpu_count: 12,
      agents: { occupied: 0, limit: 6, limit_source: "calculated" },
      on_battery: null,
      disk_available: null,
      cpu_util: 0.2,
      mem_total: 32_000_000_000,
      mem_available: 20_000_000_000,
      sampled_at: new Date().toISOString(),
    });
    vi.spyOn(computersApi, "previewComputerPlacement").mockRejectedValue(
      new computersApi.ComputersApiError(
        "No computer can run this project.",
        409,
        "no_eligible_computer",
        {
          local: "local_execution_disabled",
          cmp_studio: "manual_only",
        }
      )
    );

    const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const store = createSessionCreateStore();
    store.trigger.dialogOpened({ agentName: "general", workspaceId: WORKSPACE_API.id });

    render(
      <SessionCreateDialogHost
        activeWorkspace={WORKSPACE_API}
        agents={[GENERAL_AGENT]}
        dataScope={{ kind: "project", workspaceId: WORKSPACE_API.id }}
        projectWorkspaceId={WORKSPACE_API.id}
        store={store}
      />,
      { wrapper: createWrapper(queryClient) }
    );

    const picker = await screen.findByTestId("session-create-run-on");
    await user.click(picker);

    // US-014 AC-1: This computer is absent when local execution is off.
    expect(screen.queryByTestId("session-create-run-on-item-local")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("session-create-run-on-item-auto"));

    await waitFor(() => {
      expect(screen.getByTestId("auto-no-eligible-alert")).toHaveTextContent(
        "No computer can run this project."
      );
    });
    expect(screen.getByTestId("auto-candidate-local")).toHaveTextContent("Running agents is off");
    expect(screen.getByTestId("auto-candidate-cmp_studio")).toHaveTextContent("Manual only");
    expect(screen.getByTestId("session-create-submit")).toBeDisabled();
  });

  const STUDIO_PROJECT = {
    computer_id: "cmp_studio",
    name: "studio",
    workspace_id: "ws_studio_api",
    path: "/Users/dev/Code/api",
    created: true,
    preference: 100,
    missing: [],
  };
  const STUDIO_SELECTED = {
    computer_id: "cmp_studio",
    name: "studio",
    workspace_id: "ws_studio_api",
    reason: "local_execution_disabled",
    message: "Running agents on this computer is off.",
    candidates: [
      {
        computer_id: "cmp_studio",
        name: "studio",
        preference: 100,
        agents: { occupied: 0, limit: 6 },
        state: "selected",
      },
    ],
  };

  /** Opens New session on Auto while the only other computer does not have the project. */
  async function openAutoWithoutProject({
    user,
    scopes = ["sessions:operate", "settings:write", "files:write"],
    repositoryKey,
    locale = "en",
  }: {
    user: ReturnType<typeof userEvent.setup>;
    scopes?: string[];
    repositoryKey?: string;
    locale?: "en" | "pt-BR";
  }) {
    vi.mocked(workspaceApi.fetchWorkspaces).mockResolvedValue([
      { ...WORKSPACE_API, repository_key: repositoryKey },
    ]);
    vi.spyOn(computersApi, "fetchComputers").mockResolvedValue({
      local: {
        run_agents: false,
        load_balancing: true,
        distribute_subagents: false,
        load_balancing_weight: 50,
      },
      computers: [{ ...STUDIO_COMPUTER, scopes }],
    });
    vi.spyOn(computersApi, "fetchHostResources").mockRejectedValue(new Error("No answer"));
    const previewSpy = vi
      .spyOn(computersApi, "previewComputerPlacement")
      .mockRejectedValue(
        new computersApi.ComputersApiError(
          "No computer can run this project.",
          409,
          "no_eligible_computer",
          { local: "local_execution_disabled", cmp_studio: "project_not_found" }
        )
      );
    const store = createSessionCreateStore();
    store.trigger.dialogOpened({ agentName: "general", workspaceId: WORKSPACE_API.id });
    render(
      <LocaleProvider locale={locale}>
        <SessionCreateDialogHost
          activeWorkspace={WORKSPACE_API}
          agents={[GENERAL_AGENT]}
          dataScope={{ kind: "project", workspaceId: WORKSPACE_API.id }}
          projectWorkspaceId={WORKSPACE_API.id}
          store={store}
        />
      </LocaleProvider>,
      {
        wrapper: createWrapper(new QueryClient({ defaultOptions: { queries: { retry: false } } })),
      }
    );
    await user.click(await screen.findByTestId("session-create-run-on"));
    await user.click(screen.getByTestId("session-create-run-on-item-auto"));
    return previewSpy;
  }

  // US-024: a computer without the project gets it from here, and the preview reads again.
  it.each([
    ["offers Add project", ["sessions:operate", "settings:write", "files:write"], "acme/api", true],
    ["hides Add project without permission", ["sessions:operate"], "acme/api", false],
    [
      "hides Add project without an origin",
      ["sessions:operate", "settings:write", "files:write"],
      undefined,
      false,
    ],
  ])("%s on a candidate without the project", async (_case, scopes, repositoryKey, offered) => {
    const user = userEvent.setup();
    const addSpy = vi
      .spyOn(computerProjectsApi, "addComputerProject")
      .mockRejectedValueOnce(new Error("studio could not clone api: Permission denied."))
      .mockResolvedValue(STUDIO_PROJECT);

    const previewSpy = await openAutoWithoutProject({ user, scopes, repositoryKey });

    const row = await screen.findByTestId("auto-candidate-cmp_studio");
    expect(row).toHaveTextContent("Project not found");
    if (!offered) {
      await waitFor(() => expect(previewSpy).toHaveBeenCalled());
      expect(within(row).queryByRole("button")).not.toBeInTheDocument();
      return;
    }

    await user.click(await within(row).findByRole("button", { name: /^Add project/ }));
    expect(await within(row).findByRole("alert")).toHaveTextContent(
      "studio could not clone api: Permission denied."
    );

    previewSpy.mockResolvedValue(STUDIO_SELECTED);
    await user.click(within(row).getByRole("button", { name: /^Try again/ }));
    await waitFor(() =>
      expect(screen.getByTestId("auto-candidate-cmp_studio")).toHaveTextContent(
        "studioChosen0 of 6 agents"
      )
    );
    expect(addSpy).toHaveBeenLastCalledWith("cmp_studio", WORKSPACE_API.id);
    expect(screen.getByTestId("session-create-submit")).toBeEnabled();
  });

  // The clone worked and the daemon could not read what is missing: the new preview has the project.
  it.each([
    {
      locale: "en" as const,
      message: "The project exists. Try again to see what is missing.",
      add: /^Add project/,
      retry: /^Try again/,
      selected: ["Chosen", "0 of 6 agents"],
    },
    {
      locale: "pt-BR" as const,
      message: "O projeto já existe. Tente novamente para ver o que falta.",
      add: /^Adicionar projeto/,
      retry: /^Tentar de novo/,
      selected: ["Selecionado", "Agentes: 0 de 6"],
    },
  ])(
    "keeps the failed Add project on a candidate that now has the project ($locale)",
    async ({ locale, message, add, retry, selected }) => {
      const user = userEvent.setup();
      const previewSpy = await openAutoWithoutProject({
        user,
        repositoryKey: "acme/api",
        locale,
      });
      const addSpy = vi
        .spyOn(computerProjectsApi, "addComputerProject")
        .mockImplementationOnce(async () => {
          previewSpy.mockResolvedValue(STUDIO_SELECTED);
          throw new computersApi.ComputersApiError(message, 502, "computer_request_failed");
        })
        .mockResolvedValue({ ...STUDIO_PROJECT, created: false });
      const row = () => screen.getByTestId("auto-candidate-cmp_studio");

      await screen.findByTestId("auto-candidate-cmp_studio");
      await user.click(await within(row()).findByRole("button", { name: add }));
      await waitFor(() => expect(within(row()).getByRole("alert")).toHaveTextContent(message));
      for (const text of selected) expect(row()).toHaveTextContent(text);

      await user.click(within(row()).getByRole("button", { name: retry }));
      await waitFor(() => {
        expect(addSpy).toHaveBeenCalledTimes(2);
        for (const text of selected) expect(row()).toHaveTextContent(text);
        expect(within(row()).queryByRole("alert")).not.toBeInTheDocument();
        expect(within(row()).queryByRole("button")).not.toBeInTheDocument();
      });
    }
  );
});
