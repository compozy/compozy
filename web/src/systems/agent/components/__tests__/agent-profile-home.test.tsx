// Suite: the agent's home
// Invariant: an on-demand agent shows no Always-on sections (UT-074), no route behind activity
//   reads as unknown, never as no activity, and the Model row is the runtime selector itself.
//   The plan card is the Usage row of the agent's own provider, and only of that one. With a
//   provider proxy it is one row for each account of that provider.
//   The deliveries keep the daemon's groups, counts, filters and order (UT-037).
//   **Open** on a place shows its conversation, or its move when a move holds a copy without one.
// Boundary IN: `AgentProfileHome` from its view model, the places with the hook of **Open**, and the
//   deliveries page from its route.
//   Boundary OUT: the side panels and the cases link, which read their own daemon routes; the plan
//   card's usage read is stubbed.
import { setLocalePreference, getLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse, http } from "msw";
import { setupServer } from "msw/node";
import type { ReactNode } from "react";
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from "vitest";

import { TooltipProvider, UIProvider } from "@compozy/ui";

import { buildProviderUsageViewModel, type ProviderUsageViewModel } from "@/systems/provider-usage";
import {
  PROVIDER_USAGE_FIXTURE_NOW,
  defaultUsageEnvelope,
  pooledUsageEnvelope,
  statusTargets,
  usageEnvelope,
} from "@/systems/provider-usage/mocks";

import { AGENT_MOVE_NAME, AGENT_MOVE_PREPARED } from "@/systems/session/mocks/agent-move-fixtures";

import { useAgentPlaceOpen } from "../../hooks/use-agent-place-open";
import type { UseAgentProfile } from "../../hooks/use-agent-profile";
import type { UseAgentRuntimeEditorResult } from "../../hooks/use-agent-runtime-editor";
import { agentPlaceFromInstance, type AgentTeamPlace } from "../../lib/agent-team";
import {
  deliveriesResponse,
  deliveryFixture,
  deliveryHandlers,
} from "../../mocks/delivery-fixtures";
import { primaryAgentFixture } from "../../mocks/fixtures";
import { agentInstanceFixture } from "../../mocks/instance-fixtures";
import { activityFixture } from "../../mocks/team-fixtures";
import { AgentDeliveriesPage } from "../agent-deliveries/agent-deliveries-page";
import { AgentProfileHome } from "../agent-profile/agent-profile-home";
import { AgentWhereItWorks } from "../agent-profile/agent-where-it-works";

vi.mock("../agent-profile/agent-profile-panels", () => ({ AgentProfilePanels: () => null }));
vi.mock("../agent-deliveries/agent-deliveries-link", () => ({
  AgentDeliveriesLink: ({ agentName }: { agentName: string }) => (
    <span data-testid="agent-deliveries">{agentName}</span>
  ),
}));
const windowScope = vi.hoisted(() => ({
  current: { scope: { kind: "all" }, workspace: null as string | null, bindingSearch: {} },
}));
vi.mock("../../hooks/use-agent-window-scope", () => ({
  useAgentWindowScope: () => windowScope.current,
}));
const mockNavigate = vi.hoisted(() => vi.fn());
vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-router")>()),
  useNavigate: () => mockNavigate,
  Link: ({
    children,
    params,
    search,
    to,
  }: {
    children: ReactNode;
    params: Record<string, string>;
    search: Record<string, string>;
    to: string;
  }) => (
    <a
      href={`${to.replace(/\$(\w+)/g, (_match, key: string) => params[key] ?? "")}?${new URLSearchParams(search)}`}
    >
      {children}
    </a>
  ),
}));
vi.mock("@/systems/cases", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/cases")>()),
  AgentCasesLink: ({ agentName }: { agentName: string }) => (
    <span data-testid="agent-cases">{agentName}</span>
  ),
}));
vi.mock("@/systems/dashboard", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/dashboard")>()),
  HomePulseHeatmap: () => null,
}));
const usage = vi.hoisted(() => ({ viewModel: null as ProviderUsageViewModel | null }));
vi.mock("@/systems/provider-usage", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/provider-usage")>()),
  useProviderUsage: () => usage,
  useUsageClock: () => PROVIDER_USAGE_FIXTURE_NOW,
}));
// The hook, not the barrel: a barrel factory loads this page through its own imports, and a module
// that loads inside the factory keeps the real hook.
vi.mock("@/systems/profiles/hooks/use-profile-read-scope", () => ({
  useProfileReadScope: () => ({ destination: "default" }),
  useProfileReadScopeParams: () => ({ profile: "default" }),
}));

function modelFixture(
  overrides: Partial<UseAgentRuntimeEditorResult> = {}
): UseAgentRuntimeEditorResult {
  return {
    value: { provider: "claude", model: "opus", reasoning_effort: "" },
    speed: "normal",
    overridden: false,
    onChange: vi.fn(),
    onSpeedChange: vi.fn(),
    onUseDefault: vi.fn(),
    reserve: { routes: [], fixedByConfig: false, onChange: vi.fn() },
    providerOptions: [{ id: "claude", name: "Claude", runtime_provider: "claude" }],
    providersLoading: false,
    providerSourceError: null,
    onRetryProviderSource: vi.fn(),
    runtimeModels: [
      {
        id: "opus",
        provider: "claude",
        name: "Opus",
        efforts: [],
        availability: "live",
        curated: true,
      },
      {
        id: "sonnet",
        provider: "claude",
        name: "Sonnet",
        efforts: [],
        availability: "live",
        curated: true,
      },
    ],
    modelCatalogLoading: false,
    modelCatalogRefreshing: false,
    modelCatalogError: null,
    onRefreshCatalog: vi.fn(),
    onOpenProviderSettings: vi.fn(),
    isPending: false,
    error: null,
    conflictMessage: null,
    onReload: null,
    onDismissError: vi.fn(),
    ...overrides,
  };
}

function renderHome(page: UseAgentProfile) {
  return render(
    <UIProvider reducedMotion="never" skipAnimations>
      <TooltipProvider delay={0}>
        <AgentProfileHome page={page} />
      </TooltipProvider>
    </UIProvider>
  );
}

function pageFixture(overrides: Partial<UseAgentProfile> = {}): UseAgentProfile {
  return {
    identity: {
      name: "triage",
      label: "Triage Lead",
      description: "Watches issues",
      appearance: { avatar: "generated", seed: "triage" },
      provider: "claude",
      alwaysOn: true,
      readOnly: false,
    },
    places: [agentPlaceFromInstance(agentInstanceFixture(), new Map())],
    state: "idle",
    panel: null,
    setPanel: vi.fn(),
    activity: activityFixture(),
    findings: [],
    work: [],
    diagnostics: [],
    headline: "Resting in 1 project",
    fresh: false,
    capacity: { limit: 10, active: 2, reached: false },
    add: {
      capacity: { limit: 10, active: 2, reached: false },
      onAdd: vi.fn(),
      onSignIn: vi.fn(),
      places: [],
      signedOut: new Map(),
    },
    newSessionDisabled: false,
    model: modelFixture(),
    summaries: {
      behavior: "",
      checkIns: "Off",
      memory: "",
      tools: "",
      permissions: "Accept edits",
    },
    placeActions: {
      onArchive: vi.fn(),
      onOpen: vi.fn(),
      onToggle: vi.fn(),
      onSkillAutoApprove: vi.fn(),
      savingSkillAutoApprove: [],
    },
    onResumeAll: vi.fn(),
    onSaveIdentity: vi.fn(),
    onNewSession: vi.fn(),
    onOpenFinding: vi.fn(),
    onOpenSession: vi.fn(),
    onOpenWhere: vi.fn(),
    onOpenEditor: vi.fn(),
    ...overrides,
  };
}

/** The top-level setup rows; controls inside a row (the Model selector) carry their own IDs. */
function setupRows() {
  return screen
    .getAllByTestId(/^agent-setup-/)
    .filter(row => !row.parentElement?.closest('[data-testid^="agent-setup-"]'));
}

/** The setup rows in order, each by its visible title. */
function setupTitles() {
  return setupRows().map(row => row.querySelector(".truncate")?.textContent);
}

describe("AgentProfileHome", () => {
  afterEach(() => {
    usage.viewModel = null;
  });

  it("Should show what is left of the agent's own provider and open its limits", async () => {
    const user = userEvent.setup();
    usage.viewModel = buildProviderUsageViewModel(defaultUsageEnvelope());
    renderHome(pageFixture());
    const plan = screen.getByRole("button", { name: /Claude, Max 20x, Weekly 39% left/ });
    expect(screen.queryByRole("button", { name: /Codex, Pro/ })).not.toBeInTheDocument();
    await user.click(plan);
    expect(screen.getByRole("progressbar", { name: "Opus" })).toHaveAttribute(
      "aria-valuetext",
      "12% left"
    );
    // The profile page reads only: Usage owns the refresh and the pin.
    expect(screen.queryByRole("button", { name: /^Refresh/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Pin to menu bar" })).not.toBeInTheDocument();
  });

  it("Should show every proxy account of the agent's own provider, and no other", () => {
    usage.viewModel = buildProviderUsageViewModel(pooledUsageEnvelope());
    renderHome(pageFixture());
    for (const name of ["mira", "noor", "theo", "ines", "omar", "lena"]) {
      expect(
        screen.getByRole("button", { name: new RegExp(`^${name}@studio\\.example, Claude`) })
      ).toBeInTheDocument();
    }
    expect(screen.queryByRole("button", { name: /Codex/ })).not.toBeInTheDocument();
  });

  it("Should give the reason when the agent's provider can't be read", () => {
    usage.viewModel = buildProviderUsageViewModel(
      usageEnvelope([statusTargets().needsConsent], { keychain_supported: true })
    );
    renderHome(pageFixture());
    expect(screen.getByText("Needs access to its login in Keychain")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /^Allow/ })).not.toBeInTheDocument();
  });

  it("Should hide Where it's working when places.length <= 1, showing hero scope badge and Add to another project in Setup", () => {
    const userPlace = agentPlaceFromInstance(
      agentInstanceFixture({ workspace_id: "", scope: "@user" }),
      new Map()
    );
    render(<AgentProfileHome page={pageFixture({ places: [userPlace] })} />);
    expect(screen.queryByText("Where it's working")).not.toBeInTheDocument();
    expect(screen.getByTestId("profile-1to1-place-badge")).toHaveTextContent("Working in User");
    expect(screen.getByTestId("agent-add-another-project")).toHaveTextContent(
      "Add to another project"
    );
    expect(screen.getByText("Setup")).toBeVisible();
    expect(setupTitles()).toEqual([
      "Instructions",
      "Model",
      "Reserve models",
      "Heartbeat",
      "Memory",
      "Tools",
      "Permissions",
    ]);
  });

  it("Should show full AgentWorkingNow when places.length > 1 and hide the 1:1 scope badge", () => {
    const first = agentPlaceFromInstance(
      agentInstanceFixture({ id: "inst-1", workspace_id: "ws-compozy", scope: "compozy" }),
      new Map([["ws-compozy", "compozy"]])
    );
    const second = agentPlaceFromInstance(
      agentInstanceFixture({ id: "inst-2", workspace_id: "ws-advos", scope: "advos" }),
      new Map([["ws-advos", "advos"]])
    );
    render(<AgentProfileHome page={pageFixture({ places: [first, second] })} />);
    expect(screen.getByText("Where it's working")).toBeVisible();
    expect(screen.queryByTestId("profile-1to1-place-badge")).not.toBeInTheDocument();
    expect(screen.queryByTestId("agent-add-another-project")).not.toBeInTheDocument();
    expect(screen.getByTestId("agent-place-ws-compozy")).toBeVisible();
    expect(screen.getByTestId("agent-place-ws-advos")).toBeVisible();
  });

  it("Should keep the setup labels on a read-only agent and lock what it can't edit", () => {
    render(
      <AgentProfileHome
        page={pageFixture({ identity: { ...pageFixture().identity, readOnly: true } })}
      />
    );
    expect(setupTitles()).toEqual([
      "Instructions",
      "Model",
      "Reserve models",
      "Heartbeat",
      "Memory",
      "Tools",
      "Permissions",
    ]);
    const locked = setupRows()
      .filter(row => row.querySelector(".lucide-lock"))
      .map(row => row.dataset.testid);
    // Memory stays open: its notes are the agent's own, not the definition's. The Model row is
    // the runtime selector itself, so it locks by disabling the selector instead of a lock icon.
    expect(locked).toEqual([
      "agent-setup-behavior",
      "agent-setup-check-ins",
      "agent-setup-tools",
      "agent-setup-permissions",
    ]);
    expect(screen.getByTestId("agent-setup-model-select")).toHaveAttribute("aria-disabled", "true");
    expect(within(screen.getByTestId("agent-setup-memory")).getByText("Memory")).toBeVisible();
  });

  it("Should explain Heartbeat beside its setup row without opening the row", async () => {
    const user = userEvent.setup();
    const page = pageFixture();
    render(<AgentProfileHome page={page} />);
    const help = screen.getByRole("button", { name: "About Heartbeat" });
    expect(screen.getByTestId("agent-setup-check-ins")).not.toContainElement(help);

    await user.click(help);
    expect(
      (await screen.findAllByText(/^A heartbeat, also called a check-in, is one scheduled look/))
        .length
    ).toBeGreaterThan(0);
    expect(page.onOpenEditor).not.toHaveBeenCalled();
  });

  it("Should omit every Always-on section for an on-demand agent", () => {
    render(
      <AgentProfileHome
        page={pageFixture({
          identity: { ...pageFixture().identity, alwaysOn: false },
          places: [],
        })}
      />
    );
    expect(screen.queryByText("Where it's working")).not.toBeInTheDocument();
    expect(setupTitles()).toEqual([
      "Instructions",
      "Model",
      "Reserve models",
      "Tools",
      "Permissions",
    ]);
    expect(screen.getByTestId("agent-page-new-session")).toBeVisible();
    expect(screen.getByTestId("agent-profile-kind")).toHaveTextContent("On-demand");
  });

  it.each([
    ["the activity is still loading", { activity: undefined }],
    ["no route answers the activity", { activity: null }],
    ["it is the first day of the agent", { fresh: true }],
  ])("Should keep the cases link while %s", (_name, state) => {
    render(<AgentProfileHome page={pageFixture(state)} />);
    expect(screen.getByTestId("agent-cases")).toHaveTextContent("triage");
  });

  it("Should say activity is unavailable when no route answers", () => {
    render(<AgentProfileHome page={pageFixture({ activity: null })} />);
    expect(screen.getByText("Activity isn't available yet")).toBeVisible();
    expect(screen.queryByText("What it cost")).not.toBeInTheDocument();
  });

  it("Should read unpriced usage in tokens without claiming a plan [UT-080]", () => {
    const activity = activityFixture();
    render(
      <AgentProfileHome
        page={pageFixture({
          activity: {
            ...activity,
            cost_by_project: activity.cost_by_project.map(row => ({ ...row, usd_estimate: 0 })),
          },
        })}
      />
    );
    expect(screen.getByText("3.1M tokens")).toBeVisible();
    expect(screen.getByText("No price available")).toBeVisible();
    // A long project name truncates in the narrow label column and keeps its full name.
    expect(screen.getByTitle("compozy")).toHaveTextContent("compozy");
    expect(screen.getByText("2.1M")).toBeInTheDocument();
    expect(screen.queryByText(/\$0\.00|in your plan/)).not.toBeInTheDocument();
  });

  it("Should offer Resume, never Pause, for a paused place holding a failure report", async () => {
    const instance = agentInstanceFixture({
      id: "inst-paused",
      workspace_id: "ws-compozy",
      scope: "compozy",
      state: "paused",
      pause_reason: "fatigue",
      needs_attention: true,
    });
    const place = agentPlaceFromInstance(instance, new Map());
    const other = agentPlaceFromInstance(
      agentInstanceFixture({ id: "inst-other", workspace_id: "ws-advos", scope: "advos" }),
      new Map()
    );
    const onToggle = vi.fn();
    render(
      <AgentProfileHome
        page={pageFixture({
          places: [place, other],
          state: "needs-you",
          placeActions: {
            onArchive: vi.fn(),
            onOpen: vi.fn(),
            onToggle,
            onSkillAutoApprove: vi.fn(),
            savingSkillAutoApprove: [],
          },
        })}
      />
    );
    expect(place.state).toBe("needs-you");
    const card = screen.getByTestId(`agent-place-${place.scope}`);
    expect(within(card).queryByRole("button", { name: "Pause" })).not.toBeInTheDocument();
    await userEvent.setup().click(within(card).getByRole("button", { name: "Resume" }));
    expect(onToggle).toHaveBeenCalledWith(place);
  });

  it("Should turn on skill auto-approve for one place with only that field", async () => {
    const place = agentPlaceFromInstance(
      agentInstanceFixture({ id: "inst-1", workspace_id: "ws-compozy", scope: "compozy" }),
      new Map()
    );
    const other = agentPlaceFromInstance(
      agentInstanceFixture({ id: "inst-2", workspace_id: "ws-advos", scope: "advos" }),
      new Map()
    );
    const onSkillAutoApprove = vi.fn();
    renderHome(
      pageFixture({
        places: [place, other],
        placeActions: {
          onArchive: vi.fn(),
          onOpen: vi.fn(),
          onToggle: vi.fn(),
          onSkillAutoApprove,
          savingSkillAutoApprove: [],
        },
      })
    );
    const card = screen.getByTestId(`agent-place-${place.scope}`);
    const toggle = within(card).getByRole("switch", { name: "Auto-approve skills" });
    expect(toggle).not.toBeChecked();

    await userEvent.setup().click(toggle);

    expect(onSkillAutoApprove).toHaveBeenCalledWith(place, true);
  });

  it("Should show skill auto-approve on and hold the switch while it saves", () => {
    const place = agentPlaceFromInstance(
      agentInstanceFixture({
        id: "inst-1",
        workspace_id: "ws-compozy",
        scope: "compozy",
        skill_auto_approve: true,
      }),
      new Map()
    );
    const other = agentPlaceFromInstance(
      agentInstanceFixture({ id: "inst-2", workspace_id: "ws-advos", scope: "advos" }),
      new Map()
    );
    renderHome(
      pageFixture({
        places: [place, other],
        placeActions: {
          onArchive: vi.fn(),
          onOpen: vi.fn(),
          onToggle: vi.fn(),
          onSkillAutoApprove: vi.fn(),
          savingSkillAutoApprove: [place.instance.id],
        },
      })
    );
    const card = screen.getByTestId(`agent-place-${place.scope}`);
    const toggle = within(card).getByRole("switch", { name: "Auto-approve skills" });
    expect(toggle).toBeChecked();
    // The @compozy/ui Switch (base-ui) marks a disabled switch with aria-disabled, not `disabled`.
    expect(toggle).toHaveAttribute("aria-disabled", "true");
  });

  it("Should say it can't resume when a failure report holds a deleted definition's place", () => {
    const place = agentPlaceFromInstance(
      agentInstanceFixture({
        id: "inst-1",
        workspace_id: "ws-compozy",
        scope: "compozy",
        state: "paused",
        pause_reason: "definition_missing",
        needs_attention: true,
      }),
      new Map()
    );
    const other = agentPlaceFromInstance(
      agentInstanceFixture({ id: "inst-2", workspace_id: "ws-advos", scope: "advos" }),
      new Map()
    );
    render(<AgentProfileHome page={pageFixture({ places: [place, other], state: "needs-you" })} />);
    const card = screen.getByTestId(`agent-place-${place.scope}`);
    expect(within(card).getByText("Can't resume")).toBeVisible();
    expect(within(card).queryByRole("button", { name: "Pause" })).not.toBeInTheDocument();
  });

  it("Should explain a place that can't resume, and offer no Resume", () => {
    const stopped = agentPlaceFromInstance(
      agentInstanceFixture({ state: "paused", pause_reason: "definition_missing" }),
      new Map()
    );
    render(<AgentProfileHome page={pageFixture({ places: [stopped], state: "paused" })} />);
    expect(screen.getByTestId("agent-profile-stopped")).toHaveTextContent("It can't resume");
    expect(screen.queryByRole("button", { name: "Resume" })).not.toBeInTheDocument();
  });

  it.each([
    ["agent", "Another agent paused it"],
    ["daily_budget", "Daily budget needs review"],
  ] as const)("Should not blame failed heartbeats for a %s pause", (reason, title) => {
    const stopped = agentPlaceFromInstance(
      agentInstanceFixture({ state: "paused", pause_reason: reason }),
      new Map()
    );
    render(<AgentProfileHome page={pageFixture({ places: [stopped], state: "paused" })} />);
    const banner = screen.getByTestId("agent-profile-stopped");
    expect(banner).toHaveTextContent(title);
    expect(banner).not.toHaveTextContent("Heartbeats kept failing");
  });

  it("Should pick the model in the Model row and apply it with no panel or Save", async () => {
    const onChange = vi.fn();
    renderHome(pageFixture({ model: modelFixture({ onChange }) }));
    const row = screen.getByTestId("agent-setup-model");
    expect(row).toHaveTextContent("Uses your default");
    expect(within(row).queryByRole("button", { name: "Use default" })).not.toBeInTheDocument();

    const user = userEvent.setup();
    await user.click(within(row).getByTestId("agent-setup-model-select"));
    const popup = await screen.findByTestId("runtime-selector-popup");
    await waitFor(() => expect(popup).toBeVisible());
    const sonnet = popup.querySelector<HTMLElement>('[data-model="sonnet"]');
    if (!sonnet) throw new Error("Missing Sonnet row");
    await user.click(sonnet);

    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ provider: "claude", model: "sonnet" }),
      undefined
    );
    expect(screen.queryByRole("button", { name: "Save" })).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Command")).not.toBeInTheDocument();
  });

  it("Should go back to the default from an overridden model and show its error inline", async () => {
    const onUseDefault = vi.fn();
    renderHome(
      pageFixture({
        model: modelFixture({
          overridden: true,
          onUseDefault,
          error: "Couldn't update the model",
        }),
      })
    );
    const row = screen.getByTestId("agent-setup-model");
    expect(row).not.toHaveTextContent("Uses your default");
    expect(within(row).getByRole("alert")).toHaveTextContent("Couldn't update the model");
    await userEvent.setup().click(within(row).getByRole("button", { name: "Use default" }));
    expect(onUseDefault).toHaveBeenCalledOnce();
  });

  it("Should offer Retry for a failed provider load even beside a save message", async () => {
    const onRetryProviderSource = vi.fn();
    renderHome(
      pageFixture({
        model: modelFixture({
          providerOptions: [],
          providerSourceError: "Couldn't load providers",
          conflictMessage: "This agent changed somewhere else. Make your change again.",
          onRetryProviderSource,
        }),
      })
    );
    const row = screen.getByTestId("agent-setup-model");
    expect(within(row).getByTestId("agent-setup-model-error")).toHaveTextContent(
      "This agent changed somewhere else."
    );
    expect(within(row).getByTestId("agent-setup-model-provider-error")).toHaveTextContent(
      "Couldn't load providers"
    );
    await userEvent.setup().click(within(row).getByRole("button", { name: "Retry" }));
    expect(onRetryProviderSource).toHaveBeenCalledOnce();
  });

  it("Should keep a package-owned agent's model visible but unchangeable", () => {
    renderHome(
      pageFixture({
        identity: { ...pageFixture().identity, readOnly: true, owner: "Acme kit" },
        model: modelFixture({ overridden: true }),
      })
    );
    const row = screen.getByTestId("agent-setup-model");
    expect(within(row).getByTestId("agent-setup-model-select")).toHaveTextContent("Opus");
    expect(within(row).queryByRole("button", { name: "Use default" })).not.toBeInTheDocument();
    const reserve = screen.getByTestId("agent-setup-reserve");
    expect(reserve).toHaveTextContent("This agent comes from an extension");
    expect(within(reserve).queryByRole("button", { name: "Add a reserve model" })).toBeNull();
  });

  const reserveOf = (
    routes: UseAgentRuntimeEditorResult["reserve"]["routes"],
    onChange = vi.fn(),
    fixedByConfig = false
  ) => pageFixture({ model: modelFixture({ reserve: { routes, fixedByConfig, onChange } }) });

  it("Should add a reserve model when its model is picked, not before", async () => {
    const onChange = vi.fn();
    renderHome(reserveOf([], onChange));
    const section = screen.getByTestId("agent-setup-reserve");
    expect(section).toHaveTextContent(
      "No reserve models. The agent waits until the model returns."
    );

    const user = userEvent.setup();
    await user.click(within(section).getByRole("button", { name: "Add a reserve model" }));
    expect(onChange).not.toHaveBeenCalled();
    await user.click(within(section).getByTestId("agent-setup-reserve-select-1"));
    const popup = await screen.findByTestId("runtime-selector-popup");
    await waitFor(() => expect(popup).toBeVisible());
    const sonnet = popup.querySelector<HTMLElement>('[data-model="sonnet"]');
    if (!sonnet) throw new Error("Missing Sonnet row");
    await user.click(sonnet);
    expect(onChange).toHaveBeenCalledWith([{ provider: "claude", model: "sonnet" }]);
  });

  it("Should remove one reserve model and keep the focus in the list", async () => {
    const onChange = vi.fn();
    const sonnet = { provider: "claude", model: "sonnet" };
    renderHome(reserveOf([{ provider: "claude", model: "opus" }, sonnet], onChange));
    const section = screen.getByTestId("agent-setup-reserve");
    await userEvent
      .setup()
      .click(within(section).getByRole("button", { name: "Remove reserve model 1" }));
    expect(onChange).toHaveBeenCalledWith([sonnet]);
    expect(within(section).getByRole("button", { name: "Add a reserve model" })).toHaveFocus();
  });

  it("Should move a reserve model and keep the focus on it", async () => {
    const onChange = vi.fn();
    const opus = { provider: "claude", model: "opus" };
    const sonnet = { provider: "claude", model: "sonnet" };
    renderHome(reserveOf([opus, sonnet], onChange));
    const section = screen.getByTestId("agent-setup-reserve");
    const user = userEvent.setup();
    await user.click(within(section).getByRole("button", { name: "Move reserve model 2 up" }));
    expect(onChange).toHaveBeenLastCalledWith([sonnet, opus]);
    expect(within(section).getByRole("button", { name: "Move reserve model 1 up" })).toHaveFocus();
  });

  it("Should only show reserve models that the configuration file sets", () => {
    renderHome(reserveOf([{ provider: "claude", model: "sonnet" }], vi.fn(), true));
    const section = screen.getByTestId("agent-setup-reserve");
    expect(section).toHaveTextContent("Set in the configuration file.");
    expect(within(section).getByTestId("agent-setup-reserve-select-1")).toHaveTextContent("Sonnet");
    expect(within(section).queryByRole("button", { name: /Remove|Add/ })).toBeNull();
  });
});

describe("Open on a place of the agent", () => {
  function Places({ places }: { places: readonly AgentTeamPlace[] }) {
    const actions = useAgentPlaceOpen(places);
    return (
      <AgentWhereItWorks
        actions={{ ...pageFixture().placeActions, ...actions }}
        capacity={{ limit: 10, active: 2, reached: false }}
        places={places}
      />
    );
  }

  it("UT-043: Should show the move of a copy that a move holds and start the session of the others", async () => {
    const user = userEvent.setup();
    const held = agentInstanceFixture({
      id: AGENT_MOVE_PREPARED.instance_id,
      agent_name: "assistant",
      label: AGENT_MOVE_NAME,
      state: "paused",
      pause_reason: "arriving",
      move_id: AGENT_MOVE_PREPARED.move_id,
      main_session_id: "",
    });
    const active = agentInstanceFixture({
      id: "ainst-active",
      agent_name: "assistant",
      workspace_id: "ws-advos",
      scope: "advos",
      main_session_id: "",
    });
    const posts: string[] = [];
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const { pathname } = new URL(input instanceof Request ? input.url : String(input));
      if ((init?.method ?? (input instanceof Request ? input.method : "GET")) === "POST") {
        posts.push(pathname);
      }
      if (pathname === `/api/agent-instance-moves/${AGENT_MOVE_PREPARED.move_id}`) {
        return Response.json(AGENT_MOVE_PREPARED);
      }
      if (pathname === `/api/agent-instances/${active.id}/ensure-main`) {
        return Response.json({ instance: { ...active, main_session_id: "sess-started" } });
      }
      return Response.json({ code: "not_found", error: "Not in this test." }, { status: 404 });
    });
    try {
      const names = new Map([
        ["ws-compozy", "compozy"],
        ["ws-advos", "advos"],
      ]);
      render(
        <QueryClientProvider
          client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
        >
          <UIProvider reducedMotion="never" skipAnimations>
            <TooltipProvider delay={0}>
              <Places places={[held, active].map(row => agentPlaceFromInstance(row, names))} />
            </TooltipProvider>
          </UIProvider>
        </QueryClientProvider>
      );
      const open = (scope: string) =>
        user.click(screen.getByRole("button", { name: `Open the session in ${scope}` }));

      await open("compozy");
      // The dialog loads on demand, and a loaded runner can be slow to give it.
      const dialog = await screen.findByTestId("agent-move-restore", undefined, {
        timeout: 10_000,
      });
      expect(within(dialog).getByRole("button", { name: "Restore here" })).toBeEnabled();
      expect(posts).toEqual([]);
      await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
      await waitFor(() => expect(screen.queryByTestId("agent-move-restore")).toBeNull());

      await open("advos");
      await waitFor(() =>
        expect(mockNavigate).toHaveBeenCalledExactlyOnceWith({
          to: "/agents/$name/sessions/$id",
          params: { name: "assistant", id: "sess-started" },
          search: {},
        })
      );
      expect(posts).toEqual([`/api/agent-instances/${active.id}/ensure-main`]);
    } finally {
      fetchMock.mockRestore();
      mockNavigate.mockReset();
    }
  });
});

describe("Deliveries of an agent [UT-037]", () => {
  const reads: URL[] = [];
  const server = setupServer(...deliveryHandlers);

  beforeAll(() => {
    server.listen({ onUnhandledFrame: "error" });
    server.events.on("request:start", ({ request }) => reads.push(new URL(request.url)));
  });
  afterEach(() => {
    server.resetHandlers();
    reads.length = 0;
    windowScope.current = { scope: { kind: "all" }, workspace: null, bindingSearch: {} };
  });
  afterAll(() => server.close());

  function deliveriesPage(client: QueryClient) {
    return (
      <QueryClientProvider client={client}>
        <UIProvider reducedMotion="never" skipAnimations>
          <TooltipProvider delay={0}>
            <AgentDeliveriesPage agent={{ ...primaryAgentFixture, name: "triage" }} state="idle" />
          </TooltipProvider>
        </UIProvider>
      </QueryClientProvider>
    );
  }

  function renderDeliveries() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const view = render(deliveriesPage(client));
    return { ...view, again: () => view.rerender(deliveriesPage(client)) };
  }

  const group = (name: string) => screen.findByRole("list", { name });
  const lastReads = (count: number) => reads.slice(-count).map(url => url.searchParams);

  it("Should separate what the daemon confirmed from what the agent stated, with its counts", async () => {
    renderDeliveries();

    const confirmed = await group("Confirmed");
    expect(within(confirmed).getAllByTestId(/^agent-delivery-/)).toHaveLength(3);
    const stated = await group("Stated by the agent");
    expect(within(stated).getByText("Migration plan")).toBeVisible();
    expect(within(stated).getByText("Could not verify the file.")).toBeVisible();
    expect(screen.getByTestId("agent-deliveries-confirmed")).toHaveTextContent(
      "It does not mean that the work is correct."
    );
    expect(screen.getByText("Files are listed from November 4, 2026.")).toBeVisible();
    expect(
      reads.map(url => [url.searchParams.get("proof"), url.searchParams.get("profile")]).sort()
    ).toEqual([
      ["declared", "default"],
      ["proven", "default"],
    ]);
  });

  it("Should show one pull request once, with its state and a link to each session", async () => {
    renderDeliveries();

    const row = await screen.findByTestId("agent-delivery-pr:acme/app#42");
    expect(within(row).getByText("Merged")).toBeVisible();
    expect(within(row).getByText(/^Checked /)).toBeVisible();
    expect(within(row).getByRole("link", { name: /github\.com/ })).toHaveAttribute(
      "href",
      "https://github.com/acme/app/pull/42"
    );
    expect(within(row).getByRole("link", { name: "Answer the review" })).toHaveAttribute(
      "href",
      "/agents/triage/sessions/sess-review?workspace=ws-compozy"
    );
    await userEvent.setup().click(within(row).getByRole("button", { name: "1 more source" }));
    expect(await within(row).findByRole("link", { name: "Fix the upload" })).toHaveAttribute(
      "href",
      "/agents/triage/sessions/sess-upload?workspace=%40user"
    );
    expect(within(row).getByText("User")).toBeVisible();
  });

  it("Should keep a missing file and a deleted session in the list without a dead link", async () => {
    renderDeliveries();

    const row = await screen.findByTestId("agent-delivery-file:notes");
    expect(within(row).getByText("File missing")).toBeVisible();
    expect(within(row).getByText("Collect the notes (session deleted)")).toBeVisible();
    expect(within(row).queryByRole("link")).not.toBeInTheDocument();
  });

  it("Should send the type and the period to the daemon and show its counts", async () => {
    const user = userEvent.setup();
    renderDeliveries();
    await group("Confirmed");

    await user.click(screen.getByRole("button", { name: "Pull requests" }));
    await waitFor(() =>
      expect(lastReads(2).map(read => read.get("kind"))).toEqual(["pull_request", "pull_request"])
    );
    await waitFor(async () =>
      expect(within(await group("Confirmed")).getAllByTestId(/^agent-delivery-/)).toHaveLength(1)
    );
    expect(screen.getByTestId("agent-deliveries-stated")).toHaveTextContent(
      "Nothing in this group."
    );

    await user.click(screen.getByRole("button", { name: "All types" }));
    await user.click(screen.getByRole("button", { name: "7 days" }));
    await waitFor(() => expect(lastReads(2).map(read => read.get("since"))).toEqual(["7d", "7d"]));
    await waitFor(async () =>
      expect(within(await group("Confirmed")).getAllByTestId(/^agent-delivery-/)).toHaveLength(2)
    );
  });

  it("Should count the full group while only the first page is on screen", async () => {
    const many = Array.from({ length: 51 }, (_, index) =>
      deliveryFixture({ id: `file:${index}`, title: `Report ${index}` })
    );
    server.use(
      http.get("*/api/agents/:name/deliveries", ({ request }) =>
        HttpResponse.json(deliveriesResponse(new URL(request.url), many))
      )
    );
    renderDeliveries();

    const confirmed = await group("Confirmed");
    expect(within(confirmed).getAllByTestId(/^agent-delivery-/)).toHaveLength(50);
    expect(within(screen.getByTestId("agent-deliveries-confirmed")).getByText("51")).toBeVisible();
    await userEvent.setup().click(screen.getByRole("button", { name: "Show more: Confirmed" }));
    await waitFor(() =>
      expect(within(confirmed).getAllByTestId(/^agent-delivery-/)).toHaveLength(51)
    );
    expect(screen.queryByRole("button", { name: /^Show more/ })).not.toBeInTheDocument();
  });

  it("Should keep one group when the other fails, and read it again on request", async () => {
    server.use(
      http.get("*/api/agents/:name/deliveries", ({ request }) =>
        new URL(request.url).searchParams.get("proof") === "declared"
          ? HttpResponse.json({ error: "busy" }, { status: 500 })
          : undefined
      )
    );
    renderDeliveries();

    expect(await group("Confirmed")).toBeVisible();
    const retry = await screen.findByRole("button", { name: "Try again: Stated by the agent" });
    server.resetHandlers();
    await userEvent.setup().click(retry);
    expect(within(await group("Stated by the agent")).getByText("Migration plan")).toBeVisible();
  });

  it("Should say in one sentence that nothing was delivered, and clear filters that hide all", async () => {
    server.use(
      http.get("*/api/agents/:name/deliveries", ({ request }) =>
        HttpResponse.json(deliveriesResponse(new URL(request.url), []))
      )
    );
    const user = userEvent.setup();
    renderDeliveries();
    expect(await screen.findByText("This agent has delivered nothing yet.")).toBeVisible();

    await user.click(screen.getByRole("button", { name: "30 days" }));
    expect(await screen.findByText("No delivery matches these filters.")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Clear filters" }));
    expect(await screen.findByText("This agent has delivered nothing yet.")).toBeVisible();
  });

  it("Should drop the rows of one project as soon as the window shows another", async () => {
    windowScope.current = {
      scope: { kind: "project" },
      workspace: "ws-compozy",
      bindingSearch: { workspace: "ws-compozy" },
    };
    const { again } = renderDeliveries();
    await group("Confirmed");
    expect(reads.every(url => url.searchParams.get("workspace") === "ws-compozy")).toBe(true);

    windowScope.current = { ...windowScope.current, workspace: "ws-other" };
    again();
    expect(screen.queryByTestId("agent-delivery-file:notes")).not.toBeInTheDocument();
    await group("Confirmed");
    expect(lastReads(2).map(read => read.get("workspace"))).toEqual(["ws-other", "ws-other"]);
  });

  it("Should link the home to the page with the daemon's count, in each language", async () => {
    const { AgentDeliveriesLink } = await vi.importActual<
      typeof import("../agent-deliveries/agent-deliveries-link")
    >("../agent-deliveries/agent-deliveries-link");
    windowScope.current = {
      scope: { kind: "project" },
      workspace: "ws-compozy",
      bindingSearch: { workspace: "ws-compozy" },
    };
    const link = () => (
      <QueryClientProvider client={new QueryClient()}>
        <AgentDeliveriesLink agentName="triage" />
      </QueryClientProvider>
    );
    const previous = getLocalePreference();
    try {
      const view = render(link());
      expect(await screen.findByRole("link", { name: "4 deliveries" })).toHaveAttribute(
        "href",
        "/agents/triage/deliveries?workspace=ws-compozy"
      );
      view.unmount();
      setLocalePreference("pt-BR");
      render(link());
      expect(await screen.findByRole("link", { name: "4 entregas" })).toBeVisible();
    } finally {
      cleanup();
      setLocalePreference(previous);
    }
  });
});
