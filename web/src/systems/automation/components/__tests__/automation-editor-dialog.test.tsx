import { getLocalePreference, setLocalePreference } from "@compozy/i18n";

// Suite: Automation editor (S3)
// Invariant: one dialog builds any automation; the draft, sentence bar, readiness and
// displayed request agree, and edit mode locks what the daemon can't change.
// Boundary IN: AutomationEditorDialog + AutomationForm + useAutomationForm over a controlled draft.
// Boundary OUT: save mutations and navigation (use-automation-editor suite).
import { agentFixtures } from "@/systems/agent/mocks";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render as renderTestingLibrary,
  screen,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState, type ReactElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/systems/loops/hooks/use-loops", async () => {
  const { loopCatalogFixtures } = await import("@/systems/loops/mocks/fixtures");
  return {
    useLoops: () => ({
      error: null,
      fetchNextPage: vi.fn(),
      hasNextPage: false,
      isError: false,
      isFetchingNextPage: false,
      isLoading: false,
      loops: loopCatalogFixtures,
    }),
  };
});

const alwaysOnInstances = vi.hoisted(() => ({
  read: (async () => []) as () => Promise<unknown[]>,
}));
vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: async () => ({ instances: await alwaysOnInstances.read(), capacity: {} }),
}));

const checkScripts = vi.hoisted(() => ({
  value: [] as Array<{ name: string; sha256: string }>,
}));
const heartbeat = vi.hoisted(() => ({
  read: (async () => ({
    actions: [],
    authority: { digest: "", status: "none", check_ins: {}, actions: [] },
  })) as () => Promise<unknown>,
}));
vi.mock("@/systems/agent/adapters/agent-heartbeat-api", async importOriginal => ({
  ...(await importOriginal<object>()),
  fetchAgentHeartbeat: () => heartbeat.read(),
  fetchAgentHeartbeatSources: async (agent: string) => {
    const { heartbeatSourceCatalogFixture } = await import("@/systems/agent/mocks/fixtures");
    return { ...heartbeatSourceCatalogFixture(agent), scripts: checkScripts.value };
  },
}));

const extensions = vi.hoisted(() => ({
  value: { isSuccess: false, data: [] as unknown[] },
}));
vi.mock("@/systems/extensions/hooks/use-extensions", async importOriginal => ({
  ...(await importOriginal<object>()),
  useExtensionInventory: () => extensions.value,
}));
vi.mock("@tanstack/react-router", async importOriginal => ({
  ...(await importOriginal<object>()),
  Link: ({ children }: { children?: ReactNode }) => <a href="/marketplace">{children}</a>,
}));

const aggregateDestination = vi.hoisted(() => ({ value: null as string | null }));
const automationTimeZone = vi.hoisted(() => ({ value: undefined as string | undefined }));
vi.mock("@/systems/settings/hooks/use-settings-sections", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/settings/hooks/use-settings-sections")>()),
  useSettingsAutomation: () => ({
    data: automationTimeZone.value ? { config: { timezone: automationTimeZone.value } } : undefined,
  }),
}));
vi.mock("@/systems/profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles")>()),
  useAggregateDestination: () => aggregateDestination.value,
}));

import { AutomationApiError } from "../../adapters/automation-api-error";
import * as checksApi from "../../adapters/automation-checks-api";
import { checkTestFixture, removedPricesTrigger } from "../../mocks/check-fixtures";
import { heartbeatActionsFixture, linkedActionJob } from "../../mocks/linked-action-fixtures";
import * as computersApi from "@/systems/computers/adapters/computers-api";
import { AutomationEditorDialog } from "../automation-editor-dialog";
import {
  automationCondition,
  automationJobToFormDraft,
  automationTriggerToFormDraft,
  buildAutomationFormRequest,
  createAutomationFormDraft,
  type AutomationEditorSection,
  type AutomationFormDraft,
} from "../../lib/automation-form-draft";
import { humanizeAgentSlug } from "@/systems/agent";
import { agentInstanceFixture } from "@/systems/agent/mocks";

const WORKSPACES = [
  { id: "ws_test", name: "checkout-api" },
  { id: "ws_beta", name: "beta-workspace" },
];
const AGENT = agentFixtures[0].name;

function render(ui: ReactElement) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderTestingLibrary(ui, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  });
}

interface HarnessProps {
  id?: string;
  draft?: AutomationFormDraft;
  mode?: "create" | "edit";
  lockedLoop?: string;
  section?: AutomationEditorSection;
  agents?: typeof agentFixtures;
  agentsLoading?: boolean;
  isPending?: boolean;
  submitError?: string | null;
  submitErrorField?: "name" | null;
  onSubmit?: (draft: AutomationFormDraft) => void;
}

function EditorHarness({
  id,
  draft: initial,
  mode = "create",
  lockedLoop,
  section,
  agents = agentFixtures,
  agentsLoading,
  isPending = false,
  submitError = null,
  submitErrorField = null,
  onSubmit = vi.fn(),
}: HarnessProps) {
  const [draft, setDraft] = useState<AutomationFormDraft>(
    () => initial ?? createAutomationFormDraft("ws_test")
  );
  return (
    <AutomationEditorDialog
      activeWorkspaceId="ws_test"
      agents={agents}
      agentsLoading={agentsLoading}
      editor={{
        id,
        draft,
        isPending,
        lockedLoop,
        mode,
        onCancel: vi.fn(),
        onChange: setDraft,
        onSubmit: () => onSubmit(draft),
        section,
        submitError,
        submitErrorField,
      }}
      workspaces={WORKSPACES}
    />
  );
}

function readyDraft(overrides: Partial<AutomationFormDraft> = {}): AutomationFormDraft {
  return {
    ...createAutomationFormDraft("ws_test"),
    name: "morning-digest",
    agent_name: AGENT,
    prompt: "Summarize yesterday's sessions.",
    ...overrides,
  };
}

const sentence = () => screen.getByTestId("automation-editor-sentence");
const status = () => screen.getByTestId("automation-editor-status");
const submit = () => screen.getByTestId("automation-form-submit");
const readout = () => screen.getByTestId("automation-schedule-readout");

function sectionTitles(): string[] {
  return screen
    .getAllByRole("heading", { level: 3 })
    .map(heading => heading.textContent ?? "")
    .filter(text => /^\d{2}/.test(text));
}

function pickAgent(name = AGENT) {
  fireEvent.click(screen.getByTestId("automation-agent-input"));
  fireEvent.click(screen.getByTestId(`agent-command-item-${name}`));
}

function togglePreview() {
  fireEvent.click(screen.getByTestId("automation-preview-toggle"));
}

beforeEach(() => {
  aggregateDestination.value = null;
  automationTimeZone.value = undefined;
  vi.useFakeTimers({ toFake: ["Date"] });
  vi.setSystemTime(new Date("2026-10-07T19:00:00Z"));
});

afterEach(() => {
  vi.useRealTimers();
});

describe("AutomationEditorDialog", () => {
  it("UT-090 shows Name, Starts, Check first, Does and Options, and an event start has Only if instead", () => {
    render(<EditorHarness />);

    const header = screen
      .getByTestId("automation-editor-dialog")
      .querySelector('[data-slot="dialog-header"]') as HTMLElement;
    expect(within(header).getByText("Automation")).toBeInTheDocument();
    expect(within(header).getByText("New automation")).toBeInTheDocument();
    expect(header).toHaveTextContent(
      "Choose when it starts and what it does. You can turn it off any time."
    );
    expect(sectionTitles()).toEqual(["01Name", "02Starts", "03Check first", "04Does"]);
    expect(screen.getByTestId("automation-form-options")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("automation-start-event"));

    expect(sectionTitles()).toEqual(["01Name", "02Starts", "03Only if", "04Does"]);
  });

  it("Should count the steps once when a schedule can run on more than one computer", async () => {
    const computers = vi.spyOn(computersApi, "fetchComputers").mockResolvedValue({
      local: { run_agents: true, load_balancing: false, load_balancing_weight: 50 },
      computers: [
        {
          account_id: "acct_1",
          id: "cmp_7f3k2q9x",
          name: "devbox",
          platform: "linux_x86_64",
          version: "0.8.0",
          protocol: { min: 1, max: 1 },
          status: "connected",
          enabled: true,
          plan_state: "ok",
          route_in_use: null,
          routes: [],
          scopes: ["sessions:operate"],
          load_balancing_weight: 50,
          diagnosis: null,
          added_at: "2026-04-01T00:00:00Z",
          last_connected_at: "2026-04-10T00:00:00Z",
        },
      ],
    });
    try {
      render(<EditorHarness />);
      await screen.findByTestId("automation-run-on-picker");

      expect(sectionTitles()).toEqual([
        "01Name",
        "02Where it runs",
        "03Starts",
        "04Check first",
        "05Does",
      ]);

      fireEvent.click(screen.getByTestId("automation-start-event"));

      expect(sectionTitles()).toEqual(["01Name", "02Starts", "03Only if", "04Does"]);
    } finally {
      computers.mockRestore();
    }
  });

  it("UT-091 rewrites the sentence on each change and gates Create on Ready", () => {
    const onSubmit = vi.fn();
    render(<EditorHarness onSubmit={onSubmit} />);

    expect(sentence()).toHaveAttribute("aria-live", "polite");
    expect(sentence()).toHaveTextContent("Every day at 09:00 UTC, ask an agent.");
    expect(status()).toHaveTextContent("Needs a fix");
    expect(submit()).toBeDisabled();
    expect(submit()).toHaveTextContent("Create automation");

    fireEvent.change(screen.getByTestId("automation-name-input"), {
      target: { value: "morning-digest" },
    });
    pickAgent();
    fireEvent.change(screen.getByTestId("automation-prompt-input"), {
      target: { value: "Summarize yesterday." },
    });

    expect(sentence()).toHaveTextContent(
      `Every day at 09:00 UTC, ask ${humanizeAgentSlug(AGENT)} to summarize yesterday.`
    );
    expect(status()).toHaveTextContent("Ready");
    expect(submit()).toBeEnabled();

    fireEvent.click(submit());
    expect(onSubmit).toHaveBeenCalledWith(
      expect.objectContaining({ name: "morning-digest", agent_name: AGENT, start: "schedule" })
    );
  });

  it("UT-092 states where the automation lands: the project, or Global for links", () => {
    render(<EditorHarness />);

    expect(screen.getByTestId("automation-destination")).toHaveTextContent(
      "Creates in checkout-api."
    );

    fireEvent.click(screen.getByTestId("automation-start-webhook"));

    expect(screen.getByTestId("automation-destination")).toHaveTextContent("Creates in User.");
  });

  it("Should show the aggregate destination for a new automation", () => {
    aggregateDestination.value = "default";
    render(<EditorHarness />);

    expect(screen.getByTestId("profile-destination-chip")).toHaveTextContent("default");
  });

  it("UT-093 puts a name conflict on the Name field and any other save error in the dialog", () => {
    const message = "An automation named morning-digest already exists.";
    const { unmount } = render(
      <EditorHarness draft={readyDraft()} submitError={message} submitErrorField="name" />
    );

    const nameField = screen.getByTestId("automation-name-input").closest('[data-slot="field"]');
    expect(nameField).toHaveTextContent(message);
    expect(screen.queryByTestId("automation-form-error")).not.toBeInTheDocument();
    unmount();

    render(
      <EditorHarness draft={readyDraft()} mode="edit" submitError="automation: job was changed" />
    );
    expect(screen.getByTestId("automation-form-error")).toHaveTextContent(
      "automation: job was changed"
    );
    expect(screen.getByTestId("automation-name-input")).toHaveValue("morning-digest");
  });

  it("UT-094 builds a schedule from quick picks and days, and an empty day set needs a fix", () => {
    render(<EditorHarness draft={readyDraft()} />);

    fireEvent.click(screen.getByRole("button", { name: "Weekdays 9am" }));
    expect(readout()).toHaveTextContent("Every weekday at 09:00 UTC · next in 14h · 0 9 * * 1-5");
    expect(screen.getByRole("button", { name: "Weekdays 9am" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );

    fireEvent.click(screen.getByRole("button", { name: "Mondays 8am" }));
    fireEvent.click(screen.getByRole("button", { name: "Monday" }));

    expect(sentence()).toHaveTextContent("on some days");
    expect(readout()).toHaveTextContent("Pick at least one day.");
    expect(status()).toHaveTextContent("Needs a fix");

    fireEvent.click(screen.getByRole("button", { name: "Friday" }));
    expect(readout()).toHaveTextContent("Every Friday at 08:00 UTC · next in 1d 13h · 0 8 * * 5");
    expect(status()).toHaveTextContent("Ready");
  });

  it("Should read the sentence bar and readout in the global automation time zone", () => {
    automationTimeZone.value = "America/Sao_Paulo";
    render(<EditorHarness draft={readyDraft()} />);

    expect(sentence()).toHaveTextContent(
      `Every day at 09:00 America/Sao_Paulo, ask ${humanizeAgentSlug(AGENT)} to summarize yesterday's sessions.`
    );
    fireEvent.click(screen.getByRole("button", { name: "Weekdays 9am" }));
    expect(readout()).toHaveTextContent("Every weekday at 09:00 America/Sao_Paulo");
    expect(sentence()).not.toHaveTextContent("UTC");
  });

  it.each([
    {
      zone: "the automation time zone",
      schedule: { mode: "cron" as const, expr: "0 9 * * *" },
      timeZone: "America/Sao_Paulo",
      relative: "in 17h",
    },
    {
      zone: "the time zone of the job",
      schedule: { mode: "cron" as const, expr: "0 9 * * *", timezone: "Asia/Tokyo" },
      timeZone: "Asia/Tokyo",
      relative: "in 5h",
    },
  ])("Should show the runs at their real times in $zone", ({ schedule, timeZone, relative }) => {
    automationTimeZone.value = "America/Sao_Paulo";
    render(<EditorHarness draft={readyDraft({ schedule })} />);
    expect(readout()).toHaveTextContent(`Every day at 09:00 ${timeZone} · next ${relative}`);

    togglePreview();
    expect(screen.getByTestId("automation-preview")).toHaveTextContent(timeZone);
    const [first] = within(screen.getByTestId("automation-next-runs")).getAllByRole("listitem");
    expect(first).toHaveTextContent(relative);
    expect(first).toHaveTextContent("Thu Oct 8, 09:00");
  });

  it("UT-095 reads out Every… and Once in plain words and uses zero native time inputs", () => {
    const { container } = render(<EditorHarness draft={readyDraft()} />);
    expect(container.querySelectorAll('input[type="time"]')).toHaveLength(0);

    fireEvent.click(screen.getByTestId("automation-schedule-mode-every"));
    fireEvent.click(screen.getByRole("button", { name: "30m" }));
    expect(readout()).toHaveTextContent("Runs every 30 minutes, starting right after you save.");

    fireEvent.click(screen.getByTestId("automation-schedule-mode-at"));
    const onceTrigger = screen
      .getByTestId("automation-once-at-picker")
      .querySelector<HTMLButtonElement>('[data-slot="date-time-picker-trigger"]');
    expect(onceTrigger).not.toBeNull();
    fireEvent.click(onceTrigger!);
    fireEvent.click(screen.getByRole("button", { name: "In 1 hour" }));
    expect(readout()).toHaveTextContent("Runs once, in 1h (Wed Oct 7, 20:00 UTC), then stops.");
    expect(sentence()).toHaveTextContent("Once on Wed Oct 7 at 20:00 UTC,");
  });

  it("UT-096 flags a past time and a malformed expression, and offers a per-job IANA time zone picker", () => {
    const { unmount } = render(<EditorHarness draft={readyDraft()} />);

    fireEvent.click(screen.getByRole("button", { name: "Edit expression" }));
    fireEvent.change(screen.getByLabelText("Cron expression"), { target: { value: "0 9 * *" } });
    expect(screen.getByLabelText("Cron expression")).toHaveAttribute("aria-invalid", "true");
    expect(readout()).toHaveTextContent("Needs 5 parts: min · hour · day · month · weekday.");
    expect(status()).toHaveTextContent("Needs a fix");
    expect(screen.getByTestId("automation-schedule-timezone-select")).toBeInTheDocument();
    unmount();

    render(
      <EditorHarness
        draft={readyDraft({ schedule: { mode: "at", time: "2026-10-01T09:00:00Z" } })}
      />
    );
    expect(readout()).toHaveTextContent("That time is in the past. It would never run.");
    expect(status()).toHaveTextContent("Needs a fix");
  });

  it("UT-097 offers exactly four events, and a hook start needs its name", () => {
    render(<EditorHarness draft={readyDraft()} />);
    fireEvent.click(screen.getByTestId("automation-start-event"));

    const events = within(screen.getByRole("radiogroup", { name: "What happens" }))
      .getAllByRole("radio")
      .map(card => card.textContent);
    expect(events).toEqual([
      expect.stringContaining("A session starts"),
      expect.stringContaining("A session stops"),
      expect.stringContaining("A hook finishes"),
      expect.stringContaining("An extension sends an event"),
    ]);
    expect(screen.queryByText(/memory/i)).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("automation-event-hook.completed"));

    expect(screen.getByLabelText("Hook name")).toBeInTheDocument();
    expect(screen.getByText(/fires\./)).toHaveTextContent("Runs when hook.<name>.completed fires.");
    expect(sentence()).toHaveTextContent("When a hook completes");
    expect(status()).toHaveTextContent("Needs a fix");

    fireEvent.change(screen.getByLabelText("Hook name"), { target: { value: "transform" } });
    expect(sentence()).toHaveTextContent("When the transform hook completes in checkout-api");
    expect(status()).toHaveTextContent("Ready");
  });

  it("UT-098 shows the link fields with a write-only secret the request redacts", () => {
    render(<EditorHarness draft={readyDraft()} />);
    fireEvent.click(screen.getByTestId("automation-start-webhook"));

    expect(screen.getByTestId("automation-webhook-global-note")).toHaveTextContent(
      "Link automations always live in User. They aren't tied to one project."
    );
    fireEvent.change(screen.getByLabelText("Link name"), { target: { value: "deploy" } });
    fireEvent.change(screen.getByLabelText("Webhook ID"), { target: { value: "wbh_abc123" } });
    const secret = screen.getByLabelText(/Signing secret/);
    expect(secret).toHaveAttribute("type", "password");
    expect(screen.getByText(/CompozyOS never shows it again\./)).toBeInTheDocument();
    fireEvent.change(secret, { target: { value: "whsec_demo" } });

    expect(sentence()).toHaveTextContent("When another app calls the deploy link,");
    expect(status()).toHaveTextContent("Ready");

    togglePreview();
    const request = screen.getByTestId("automation-request-payload");
    expect(request).toHaveTextContent("POST /api/automation/triggers");
    expect(request).toHaveTextContent('"scope": "global"');
    expect(request).toHaveTextContent("[redacted]");
    expect(request).not.toHaveTextContent("whsec_demo");
  });

  it("UT-099 keeps conditions to events and links, names fields plainly, and flags empty values", () => {
    render(<EditorHarness draft={readyDraft()} />);
    expect(screen.queryByTestId("automation-form-only-if")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("automation-start-event"));
    const onlyIf = screen.getByTestId("automation-form-only-if");
    expect(onlyIf).toHaveTextContent("Optional. Every condition must match.");

    fireEvent.click(screen.getByTestId("automation-rule-add"));
    const field = screen.getByTestId("automation-rule-field-0");
    expect(
      within(field).getByRole("option", { name: "Stop reason (data.stop_reason)" })
    ).toBeInTheDocument();
    fireEvent.change(field, { target: { value: "data.stop_reason" } });

    expect(onlyIf).toHaveTextContent("Add a value or remove this condition.");
    expect(status()).toHaveTextContent("Needs a fix");

    fireEvent.change(screen.getByTestId("automation-rule-value-0"), {
      target: { value: "timeout" },
    });
    expect(sentence()).toHaveTextContent("with stop reason timeout");
    expect(status()).toHaveTextContent("Ready");

    fireEvent.click(screen.getByTestId("automation-event-session.created"));
    expect(screen.queryByTestId("automation-rule-field-0")).not.toBeInTheDocument();
  });

  it("Should insert the project template unchanged from a localized event chip", () => {
    const previous = getLocalePreference();
    try {
      render(<EditorHarness draft={readyDraft()} />);
      fireEvent.click(screen.getByTestId("automation-start-event"));
      act(() => {
        setLocalePreference("pt-BR");
      });
      const prompt = screen.getByTestId("automation-prompt-input") as HTMLTextAreaElement;
      prompt.setSelectionRange(prompt.value.length, prompt.value.length);
      fireEvent.click(screen.getByRole("button", { name: "Inserir projeto" }));
      expect(prompt).toHaveValue("Summarize yesterday's sessions.{{ .WorkspaceID }}");
    } finally {
      act(() => {
        setLocalePreference(previous);
      });
    }
  });

  it("UT-100 shows the agent message hint per start and the Loop inputs with event mapping", () => {
    render(<EditorHarness draft={readyDraft()} />);
    expect(screen.getByText("Sent as written.")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("automation-start-event"));
    const details = screen.getByRole("group", { name: "Event details" });
    expect(
      within(details)
        .getAllByRole("button")
        .map(chip => chip.textContent)
    ).toEqual(["session_id", "agent_name", "stop_reason", "project"]);
    const prompt = screen.getByTestId("automation-prompt-input") as HTMLTextAreaElement;
    prompt.setSelectionRange(prompt.value.length, prompt.value.length);
    fireEvent.click(within(details).getByRole("button", { name: "Insert stop_reason" }));
    expect(screen.getByTestId("automation-prompt-input")).toHaveValue(
      "Summarize yesterday's sessions.{{ .Data.stop_reason }}"
    );

    fireEvent.click(screen.getByTestId("automation-does-loop"));
    fireEvent.click(screen.getByTestId("loop-target-select"));
    fireEvent.click(screen.getByText("review-and-fix", { selector: "[cmdk-item] *" }));
    expect(screen.getByTestId("loop-target-fields")).toBeInTheDocument();
    expect(screen.getByTestId("loop-input-mapping")).toBeInTheDocument();
    expect(sentence()).toHaveTextContent("start the Loop review-and-fix.");
  });

  it("UT-101 offers agent, always-on, and Loop targets without Create a task, and preserves always-on across Trigger <-> Schedule switches [IT-008]", async () => {
    alwaysOnInstances.read = async () => [
      agentInstanceFixture({
        id: "ainst-project",
        agent_name: "triage",
        label: "Triage Lead",
        workspace_id: "ws_test",
        scope: "checkout-api",
      }),
    ];
    render(
      <EditorHarness
        draft={readyDraft({
          schedule: { mode: "cron", expr: "0 8 * * 1-5", timezone: "America/Sao_Paulo" },
        })}
      />
    );

    expect(screen.queryByTestId("automation-does-task")).not.toBeInTheDocument();
    expect(screen.getByTestId("automation-does-always-on")).toBeEnabled();

    fireEvent.click(screen.getByTestId("automation-does-always-on"));
    expect(screen.getByTestId("automation-does-always-on")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("automation-always-on-schedule-fields")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("automation-delivery-report-always"));
    fireEvent.click(screen.getByTestId("automation-respect-quiet-switch"));
    fireEvent.click(screen.getByTestId("automation-required-read-add"));
    fireEvent.change(screen.getByLabelText("Read ID"), { target: { value: "ana-thread" } });
    fireEvent.change(screen.getByLabelText("Read tool"), {
      target: { value: "mcp__gmail__get_thread" },
    });

    fireEvent.click(screen.getByTestId("automation-start-event"));
    expect(screen.getByTestId("automation-does-always-on")).toHaveAttribute("aria-checked", "true");

    fireEvent.click(screen.getByTestId("automation-start-schedule"));
    expect(screen.getByTestId("automation-does-always-on")).toHaveAttribute("aria-checked", "true");
    expect(screen.getByTestId("automation-schedule-timezone")).toHaveTextContent(
      "· America/Sao_Paulo"
    );
    expect(screen.getByTestId("automation-delivery-report-always")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.getByTestId("automation-respect-quiet-switch")).toHaveAttribute(
      "aria-checked",
      "false"
    );
    expect(screen.getByLabelText("Read ID")).toHaveValue("ana-thread");
    expect(screen.getByLabelText("Read tool")).toHaveValue("mcp__gmail__get_thread");
  });

  it("UT-102 needs a fix when the Loop can't start this way or no agent exists", () => {
    const { unmount } = render(
      <EditorHarness
        draft={{
          ...createAutomationFormDraft("ws_test", { start: "event", loop: "implement-tasks" }),
          name: "release-on-stop",
        }}
        lockedLoop="implement-tasks"
      />
    );

    expect(within(screen.getByTestId("loop-target-fields")).getByRole("alert")).toHaveTextContent(
      "implement-tasks can't be started by an event. Choose a Loop that allows event starts, or start it on a schedule."
    );
    expect(status()).toHaveTextContent("Needs a fix");
    expect(screen.getByTestId("automation-does-agent")).toBeDisabled();
    // m-13: the lock says why — the Loop page chose the target.
    expect(screen.getByTestId("automation-form-does")).toHaveTextContent(
      "Chosen from the Loop page."
    );
    expect(screen.getByTestId("automation-does-agent")).toHaveTextContent(
      "Chosen from the Loop page"
    );
    unmount();

    render(<EditorHarness agents={[]} draft={readyDraft({ agent_name: "" })} />);
    expect(screen.getByTestId("automation-agent-input")).toBeInTheDocument();
    expect(status()).toHaveTextContent("Needs a fix");
    expect(submit()).toBeDisabled();
  });

  it("UT-103 folds Options behind a summary and opens it when editing, retrying or off", () => {
    const { unmount } = render(<EditorHarness draft={readyDraft()} />);

    expect(screen.getByTestId("automation-options-summary")).toHaveTextContent(
      "No retries · up to 12/hour · skip missed · on"
    );
    expect(screen.queryByTestId("automation-enabled-toggle")).not.toBeInTheDocument();

    fireEvent.click(screen.getByTestId("automation-options-toggle"));
    expect(screen.getByTestId("automation-missed-runs")).toBeInTheDocument();
    const failureLimit = screen.getByLabelText("Failed runs in a row");
    expect(failureLimit).toHaveValue(5);
    fireEvent.change(failureLimit, { target: { value: "" } });
    expect(failureLimit).toHaveValue(0);
    fireEvent.click(screen.getByTestId("automation-retry-backoff"));
    expect(screen.getByTestId("automation-options-summary")).toHaveTextContent(
      "Up to 3 retries · up to 12/hour · skip missed · on"
    );

    fireEvent.click(screen.getByTestId("automation-start-event"));
    expect(screen.queryByTestId("automation-missed-runs")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Failed runs in a row")).not.toBeInTheDocument();
    unmount();

    const { unmount: unmountOff } = render(
      <EditorHarness draft={readyDraft({ enabled: false })} />
    );
    expect(screen.getByTestId("automation-enabled-toggle")).toBeInTheDocument();
    unmountOff();

    render(<EditorHarness draft={readyDraft()} mode="edit" />);
    expect(screen.getByTestId("automation-enabled-toggle")).toBeInTheDocument();
  });

  it("Should open at Options when the editor is asked for that section", () => {
    render(<EditorHarness draft={readyDraft()} section="options" />);

    expect(screen.getByTestId("automation-retry-backoff")).toBeInTheDocument();
  });

  it("UT-104 swaps the body for the preview, keeping values, per start kind", () => {
    render(
      <EditorHarness
        draft={readyDraft({
          conditions: [automationCondition("data.stop_reason", "completed")],
          event: "session.stopped",
        })}
      />
    );

    togglePreview();
    expect(screen.queryByTestId("automation-name-input")).not.toBeInTheDocument();
    expect(screen.getByTestId("automation-preview-toggle")).toHaveTextContent("Back to form");
    const preview = screen.getByTestId("automation-preview");
    expect(preview).toHaveTextContent("Thu Oct 8, 09:00");
    expect(preview).toHaveTextContent("Sun Oct 11, 09:00");
    expect(preview).not.toHaveTextContent("Mon Oct 12, 09:00");
    expect(preview).toHaveTextContent("POST /api/automation/jobs");

    togglePreview();
    expect(screen.getByTestId("automation-name-input")).toHaveValue("morning-digest");

    fireEvent.click(screen.getByTestId("automation-start-event"));
    togglePreview();
    expect(screen.getByTestId("automation-preview")).toHaveTextContent(
      "won't start on this sample"
    );
    expect(screen.getByTestId("automation-preview")).toHaveTextContent(
      "Stop reason must be completed."
    );
    expect(screen.getByTestId("automation-preview")).toHaveTextContent(
      "POST /api/automation/triggers"
    );
  });

  it("UT-105 locks the start and target kind in edit mode and says why", () => {
    render(<EditorHarness draft={readyDraft()} mode="edit" />);

    const header = screen
      .getByTestId("automation-editor-dialog")
      .querySelector('[data-slot="dialog-header"]') as HTMLElement;
    expect(within(header).getByText("Edit automation")).toBeInTheDocument();
    expect(header).toHaveTextContent("Changes apply from the next run.");
    expect(submit()).toHaveTextContent("Save changes");
    expect(screen.getByTestId("automation-destination")).toHaveTextContent(
      "Saves to checkout-api."
    );

    const starts = screen.getByTestId("automation-form-starts");
    expect(starts).toHaveTextContent("Can't change after creating. Make a new automation instead.");
    expect(screen.getByTestId("automation-start-schedule")).toHaveTextContent(
      "Every day at 09:00 UTC"
    );
    expect(screen.getByTestId("automation-start-event")).toBeDisabled();
    expect(screen.getByTestId("automation-start-event")).toHaveTextContent("Locked");
    expect(screen.getByTestId("automation-start-webhook")).toBeDisabled();

    expect(screen.getByTestId("automation-form-does")).toHaveTextContent(
      "The agent and the kind of target stay. The message can change."
    );
    expect(screen.getByTestId("automation-does-agent")).toHaveTextContent(AGENT);
    expect(screen.getByTestId("automation-does-always-on")).toBeDisabled();
    expect(screen.getByTestId("automation-does-loop")).toBeDisabled();
    expect(screen.queryByTestId("automation-does-task")).not.toBeInTheDocument();
    expect(screen.getByTestId("automation-agent-input")).toBeDisabled();
    expect(screen.getByTestId("automation-prompt-input")).toBeEnabled();
  });

  it("Should preserve the agent catalog loading state through the agent selector", () => {
    render(<EditorHarness agents={[]} agentsLoading />);

    const selector = screen.getByTestId("automation-agent-input");
    expect(selector).toBeDisabled();
    expect(selector).toHaveAttribute("aria-busy", "true");
  });

  it("m-14 keeps exact conditions as rows: one field twice needs a fix", () => {
    render(
      <EditorHarness
        draft={readyDraft({
          start: "event",
          conditions: [automationCondition("data.stop_reason"), automationCondition("data.state")],
        })}
      />
    );

    fireEvent.change(screen.getByTestId("automation-condition-field-1"), {
      target: { value: "data.stop_reason" },
    });
    fireEvent.change(screen.getByTestId("automation-condition-value-0"), {
      target: { value: "error" },
    });
    fireEvent.change(screen.getByTestId("automation-condition-value-1"), {
      target: { value: "timeout" },
    });

    expect(screen.getByTestId("automation-form-only-if")).toHaveTextContent(
      "This field already has a condition. Remove one of them."
    );
    expect(status()).toHaveTextContent("Needs a fix");

    fireEvent.click(screen.getByTestId("automation-condition-remove-1"));
    expect(screen.queryByTestId("automation-condition-field-1")).not.toBeInTheDocument();
    expect(status()).toHaveTextContent("Ready");
  });

  it("m-15 disables the days and the clock when the schedule isn't a days-and-time shape", () => {
    render(<EditorHarness draft={readyDraft()} />);

    fireEvent.click(screen.getByRole("button", { name: "Every hour" }));

    expect(screen.getByRole("button", { name: "Monday" })).toBeDisabled();
    expect(screen.getByLabelText("Time")).toBeDisabled();
    expect(readout()).toHaveTextContent("0 * * * *");

    fireEvent.click(screen.getByRole("button", { name: "Weekdays 9am" }));
    expect(screen.getByRole("button", { name: "Monday" })).toBeEnabled();
  });

  it("m-16 saves an edit that keeps a one-shot time already past, and needs a fix when cleared", () => {
    render(
      <EditorHarness
        draft={readyDraft({ schedule: { mode: "at", time: "2026-10-01T09:00:00Z" } })}
        mode="edit"
      />
    );

    expect(status()).toHaveTextContent("Ready");
    expect(submit()).toBeEnabled();

    fireEvent.click(screen.getByRole("button", { name: "Clear date and time" }));
    expect(status()).toHaveTextContent("Needs a fix");
  });

  it("Should open and save a schedule that an agent wrote with weekday names", () => {
    render(
      <EditorHarness
        draft={readyDraft({ schedule: { mode: "cron", expr: "0 9 * * MON-FRI" } })}
        mode="edit"
      />
    );

    expect(readout()).toHaveTextContent("Every weekday at 09:00 UTC");
    expect(screen.getByRole("button", { name: "Friday" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Sunday" })).toHaveAttribute("aria-pressed", "false");
    expect(submit()).toBeEnabled();
  });

  it("Should save an edit that keeps a schedule which the form cannot read", () => {
    render(
      <EditorHarness
        draft={readyDraft({ schedule: { mode: "cron", expr: "CRON_TZ=Asia/Tokyo 0 9 * * *" } })}
        mode="edit"
      />
    );
    expect(submit()).toBeEnabled();

    fireEvent.change(screen.getByLabelText("Cron expression"), {
      target: { value: "CRON_TZ=Asia/Tokyo 0 25 * * *" },
    });
    expect(submit()).toBeDisabled();
  });

  it("Should need a fix when all days of a saved schedule are cleared", () => {
    render(
      <EditorHarness
        draft={readyDraft({ schedule: { mode: "cron", expr: "0 8 * * 1" } })}
        mode="edit"
      />
    );
    expect(submit()).toBeEnabled();

    fireEvent.click(screen.getByRole("button", { name: "Monday" }));
    expect(submit()).toBeDisabled();
  });

  it("m-19 never submits while a save is pending", () => {
    const onSubmit = vi.fn();
    render(<EditorHarness draft={readyDraft()} isPending onSubmit={onSubmit} />);

    expect(submit()).toBeDisabled();
    expect(submit()).toHaveTextContent("Saving…");
    fireEvent.submit(screen.getByTestId("automation-form"));
    expect(onSubmit).not.toHaveBeenCalled();
  });

  it("m-19 keeps a save error visible across the preview swap", () => {
    render(<EditorHarness draft={readyDraft()} mode="edit" submitError="automation: changed" />);

    togglePreview();
    expect(screen.getByTestId("automation-form-error")).toHaveTextContent("automation: changed");
    togglePreview();
    expect(screen.getByTestId("automation-form-error")).toHaveTextContent("automation: changed");
  });

  it("m-19 carries missed-run settings across Repeats, Once and back", () => {
    render(
      <EditorHarness
        draft={readyDraft({
          schedule: {
            mode: "cron",
            expr: "0 9 * * *",
            catch_up_policy: "replay",
            misfire_grace_seconds: 30,
          },
        })}
      />
    );

    fireEvent.click(screen.getByTestId("automation-schedule-mode-at"));
    fireEvent.click(screen.getByTestId("automation-schedule-mode-every"));
    fireEvent.click(screen.getByTestId("automation-schedule-mode-cron"));

    togglePreview();
    const request = screen.getByTestId("automation-request-payload");
    expect(request).toHaveTextContent('"catch_up_policy": "replay"');
    expect(request).toHaveTextContent('"misfire_grace_seconds": 30');
  });

  it("m-19 refreshes the relative readout at the next minute boundary", () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date("2026-10-08T08:58:30Z"));
    render(<EditorHarness draft={readyDraft({ schedule: { mode: "cron", expr: "0 9 * * *" } })} />);
    expect(readout()).toHaveTextContent("next in 2 min");

    act(() => {
      vi.advanceTimersByTime(30_000);
    });
    expect(readout()).toHaveTextContent("next in 1 min");
  });

  it("Should keep the dialog open through a nested picker interaction", async () => {
    const user = userEvent.setup({ advanceTimers: () => undefined });
    render(<EditorHarness />);

    await user.click(screen.getByTestId("automation-start-event"));
    await user.click(screen.getByTestId("automation-event-ext"));

    expect(screen.getByTestId("automation-editor-dialog")).toBeInTheDocument();
    expect(screen.getByLabelText("Extension")).toBeInTheDocument();
    expect(sentence()).toHaveTextContent("When an extension event fires");
  });

  it("Should not render the dialog content when editor is null", () => {
    render(<AutomationEditorDialog editor={null} />);

    expect(screen.queryByTestId("automation-editor-dialog")).not.toBeInTheDocument();
  });

  describe("Check first (US-012)", () => {
    const http = (url: string) => ({ kind: "http", with: { url } });

    it("Should need a complete public address, and come back to it from another kind", () => {
      render(<EditorHarness draft={readyDraft()} />);
      expect(status()).toHaveTextContent("Ready");

      fireEvent.click(screen.getByTestId("automation-check-http"));
      expect(status()).toHaveTextContent("Needs a fix");

      const address = screen.getByLabelText("Address");
      fireEvent.change(address, { target: { value: "http://status.example.com" } });
      expect(address).toHaveAttribute("aria-invalid", "true");
      expect(status()).toHaveTextContent("Needs a fix");

      fireEvent.change(address, { target: { value: "https://status.example.com/orders" } });
      expect(status()).toHaveTextContent("Ready");
      expect(screen.getByTestId("automation-check-test")).toBeDisabled();
      expect(screen.getByTestId("automation-check-test-result")).toHaveTextContent(
        "You can test the check after you create the automation."
      );

      fireEvent.click(screen.getByTestId("automation-check-none"));
      fireEvent.click(screen.getByTestId("automation-check-http"));
      expect(screen.getByLabelText("Address")).toHaveValue("https://status.example.com/orders");
    });

    it("Should test only the saved check and drop the result when a person changes it", async () => {
      const test = vi
        .spyOn(checksApi, "testAutomationPrecheck")
        .mockResolvedValue(checkTestFixture);
      const url = "https://status.example.com/orders";
      try {
        render(
          <EditorHarness draft={readyDraft({ precheck: http(url) })} id="late-orders" mode="edit" />
        );
        fireEvent.click(screen.getByTestId("automation-check-test"));
        expect(await screen.findByText("2 changes. A run would start.")).toBeInTheDocument();
        expect(test.mock.calls.map(([tested]) => tested)).toEqual(["late-orders"]);

        fireEvent.change(screen.getByLabelText("Address"), { target: { value: `${url}/late` } });
        expect(screen.getByTestId("automation-check-test-result")).toHaveTextContent(
          "Save the change to test this check."
        );
        expect(screen.getByTestId("automation-check-test")).toBeDisabled();
      } finally {
        test.mockRestore();
      }
    });

    it("Should ask for a new approval when the script changed after it", async () => {
      const now = `sha256:${"b".repeat(64)}`;
      checkScripts.value = [{ name: "orders.sh", sha256: now }];
      const onSubmit = vi.fn();
      const precheck = {
        kind: "script",
        with: { script: "orders.sh", approved_digest: `sha256:${"a".repeat(64)}` },
      };
      try {
        render(
          <EditorHarness
            draft={readyDraft({ precheck })}
            id="orders"
            mode="edit"
            onSubmit={onSubmit}
          />
        );
        expect(
          await screen.findByText("This script changed after its approval")
        ).toBeInTheDocument();

        fireEvent.click(screen.getByTestId("automation-check-script-approve"));

        expect(screen.queryByTestId("automation-check-script-approval")).not.toBeInTheDocument();
        fireEvent.click(submit());
        expect(onSubmit).toHaveBeenCalledWith(
          expect.objectContaining({
            precheck: { kind: "script", with: { script: "orders.sh", approved_digest: now } },
          })
        );
      } finally {
        checkScripts.value = [];
      }
    });

    it("Should confirm a script and a file only in a project", () => {
      render(<EditorHarness draft={readyDraft({ scope: "global", workspace_id: undefined })} />);
      expect(screen.getByTestId("automation-check-script")).toBeDisabled();
      expect(screen.getByTestId("automation-check-file")).toBeDisabled();
      expect(screen.getByTestId("automation-check-http")).toBeEnabled();
    });

    it("Should keep the editor of before for an older CompozyOS", async () => {
      const templates = vi
        .spyOn(checksApi, "listAutomationTriggerTemplates")
        .mockRejectedValue(new AutomationApiError("not found", 404));
      try {
        render(<EditorHarness draft={readyDraft()} />);
        await vi.waitFor(() => expect(sectionTitles()).toEqual(["01Name", "02Starts", "03Does"]));
        fireEvent.click(screen.getByTestId("automation-start-event"));
        expect(
          screen.queryByTestId("automation-ready-trigger-file.changed")
        ).not.toBeInTheDocument();

        // That CompozyOS ignores a typed rule, so each new condition is an exact one.
        fireEvent.click(screen.getByTestId("automation-condition-add"));
        expect(
          within(screen.getByTestId("automation-condition-operator-0")).getAllByRole("option")
        ).toHaveLength(1);
        expect(screen.getByTestId("automation-filter-sample")).toBeInTheDocument();
      } finally {
        templates.mockRestore();
      }
    });
  });

  describe("Ready triggers and their rules (US-013)", () => {
    it("Should start on a changed file, and show when a rule stops the sample", () => {
      const onSubmit = vi.fn();
      render(<EditorHarness draft={readyDraft()} onSubmit={onSubmit} />);
      fireEvent.click(screen.getByTestId("automation-start-event"));
      fireEvent.click(screen.getByTestId("automation-ready-trigger-file.changed"));
      expect(status()).toHaveTextContent("Needs a fix");

      fireEvent.change(screen.getByLabelText("Files"), { target: { value: "prices/*.csv" } });
      expect(status()).toHaveTextContent("Ready");
      expect(sentence()).toHaveTextContent("When a file changes");
      const result = screen.getByTestId("automation-filter-sample-result");
      expect(result).toHaveTextContent("Would start");

      fireEvent.click(screen.getByTestId("automation-rule-add"));
      fireEvent.change(screen.getByTestId("automation-rule-field-0"), {
        target: { value: "change" },
      });
      fireEvent.change(screen.getByTestId("automation-rule-operator-0"), {
        target: { value: "equals" },
      });
      expect(status()).toHaveTextContent("Needs a fix");
      fireEvent.change(screen.getByTestId("automation-rule-value-0"), {
        target: { value: "deleted" },
      });

      expect(result).toHaveTextContent("Would not start");
      fireEvent.click(submit());
      expect(onSubmit).toHaveBeenCalledWith(
        expect.objectContaining({
          event: "source.changed",
          template_id: "file.changed",
          template_config: { path: "prices/*.csv", every: "1m" },
          rules: [expect.objectContaining({ field: "change", op: "equals", text: "deleted" })],
        })
      );
    });

    it("Should open a saved trigger with its source, interval and rules", () => {
      render(
        <EditorHarness draft={automationTriggerToFormDraft(removedPricesTrigger)} mode="edit" />
      );
      expect(screen.getByLabelText("Files")).toHaveValue("prices/*.csv");
      expect(screen.getByLabelText("Look every")).toHaveDisplayValue("5 minutes");
      expect(screen.getByTestId("automation-rule-value-0")).toHaveDisplayValue("Removed");
      expect(screen.queryByTestId("automation-condition-add")).not.toBeInTheDocument();
    });

    describe("Conditions of an ordinary event", () => {
      const savedTrigger = {
        ...removedPricesTrigger,
        event: "session.stopped",
        template_id: undefined,
        template_config: undefined,
        filter: { "data.stop_reason": "completed" },
        filter_rules: [{ field: "state", op: "equals", value: ["STOPPED"] }],
      };
      const sample = () => within(screen.getByTestId("automation-filter-sample"));
      const result = () => screen.getByTestId("automation-filter-sample-result");
      const change = (testId: string, value: string) =>
        fireEvent.change(screen.getByTestId(testId), { target: { value } });
      const requestOf = (onSubmit: ReturnType<typeof vi.fn>) => {
        fireEvent.click(submit());
        return buildAutomationFormRequest(onSubmit.mock.lastCall?.[0]);
      };

      it("Should compare the sample with the saved exact conditions and with the rules", () => {
        const onSubmit = vi.fn();
        render(
          <EditorHarness
            draft={automationTriggerToFormDraft(savedTrigger)}
            mode="edit"
            onSubmit={onSubmit}
          />
        );

        // The rule matches, because it does not compare the case. The exact condition does not.
        expect(result()).toHaveTextContent("Would not start");
        expect(sample().getByText("Does not match").parentElement).toHaveTextContent(/^error/);
        expect(screen.getByTestId("automation-condition-operator-0")).toHaveDisplayValue(
          "is exactly"
        );
        expect(screen.getByTestId("automation-rule-field-0")).toHaveDisplayValue(
          "State (data.state)"
        );

        change("automation-condition-value-0", "Error");
        expect(result()).toHaveTextContent("Would not start");
        change("automation-condition-value-0", "error");
        expect(result()).toHaveTextContent("Would start");
        expect(requestOf(onSubmit).update).toMatchObject({
          filter: { "data.stop_reason": "error" },
          filter_rules: [{ field: "state", op: "equals", value: ["STOPPED"] }],
        });
      });

      it("Should compare without the case only after the person changes the operator", () => {
        const onSubmit = vi.fn();
        render(
          <EditorHarness
            draft={automationTriggerToFormDraft({
              ...savedTrigger,
              filter: { "data.stop_reason": "Error" },
            })}
            mode="edit"
            onSubmit={onSubmit}
          />
        );
        expect(result()).toHaveTextContent("Would not start");

        change("automation-condition-operator-0", "equals");

        expect(screen.queryByTestId("automation-condition-field-0")).not.toBeInTheDocument();
        expect(screen.getByTestId("automation-rule-field-0")).toHaveValue("data.stop_reason");
        expect(screen.getByTestId("automation-rule-value-0")).toHaveValue("Error");
        expect(result()).toHaveTextContent("Would start");
        const { update } = requestOf(onSubmit);
        expect(update).toMatchObject({
          filter_rules: [
            { field: "data.stop_reason", op: "equals", value: ["Error"] },
            { field: "state", op: "equals", value: ["STOPPED"] },
          ],
        });
        expect("filter" in update ? update.filter : undefined).toEqual({});
      });

      it("Should give a new trigger the operators and the sample, also before a rule", () => {
        const onSubmit = vi.fn();
        render(<EditorHarness draft={readyDraft({ start: "event" })} onSubmit={onSubmit} />);
        expect(result()).toHaveTextContent("Would start");

        fireEvent.click(screen.getByTestId("automation-rule-add"));
        change("automation-rule-field-0", "data.stop_detail");
        change("automation-rule-operator-0", "contains");
        change("automation-rule-value-0", "DEADLINE");
        expect(result()).toHaveTextContent("Would start");
        expect(sentence()).toHaveTextContent("with stop detail contains DEADLINE");

        // A field of each event is not in the list of the sample, so its row names it.
        fireEvent.click(screen.getByTestId("automation-rule-add"));
        change("automation-rule-field-1", "source");
        change("automation-rule-value-1", "webhook");
        expect(result()).toHaveTextContent("Would not start");
        expect(sample().getByRole("listitem")).toHaveTextContent(
          /^Source is webhook\s*Does not match$/
        );
        fireEvent.click(screen.getByTestId("automation-rule-remove-1"));
        expect(requestOf(onSubmit).create).toMatchObject({
          event: "session.stopped",
          filter_rules: [{ field: "data.stop_detail", op: "contains", value: ["DEADLINE"] }],
        });

        // The new event does not have this field.
        fireEvent.click(screen.getByTestId("automation-event-session.created"));
        expect(screen.queryByTestId("automation-rule-field-0")).not.toBeInTheDocument();
      });

      it.each([
        ["a day", "2026-05-30", "Would start"],
        ["a time in UTC", "2026-05-30T00:00:00Z", "Would start"],
        ["a time with a fraction and an offset", "2026-06-01T00:11:07.5-03:00", "Would start"],
        ["a later time with an offset", "2026-06-01T00:11:09-03:00", "Would not start"],
        ["a time without a zone", "2026-05-30T00:00:00", "Would not start"],
        ["a time without seconds", "2026-05-30T00:00Z", "Would not start"],
        ["a day that the month does not have", "2026-02-30", "Would not start"],
      ])("Should compare %s as the daemon does", (_name, value, expected) => {
        render(<EditorHarness draft={readyDraft({ start: "event" })} />);
        fireEvent.click(screen.getByTestId("automation-rule-add"));
        change("automation-rule-field-0", "data.created_at");
        change("automation-rule-operator-0", "gt");
        change("automation-rule-value-0", value);

        // The sample has 2026-06-01T03:11:08Z.
        expect(result()).toHaveTextContent(expected);
      });

      it("Should take any value for a field of a link that has the name of a file field", () => {
        const onSubmit = vi.fn();
        const draft = readyDraft({
          start: "webhook",
          endpoint_slug: "deploys",
          webhook_id: "wbh_deploys",
          webhook_secret_value: "test-secret",
        });
        render(<EditorHarness draft={draft} onSubmit={onSubmit} />);

        fireEvent.click(screen.getByTestId("automation-rule-add"));
        for (const field of ["change", "data.change"]) {
          change("automation-rule-field-0", field);
          expect(screen.getByTestId("automation-rule-value-0")).toHaveRole("textbox");
        }
        change("automation-rule-value-0", "approved");

        expect(screen.getByTestId("automation-rule-value-0")).toHaveValue("approved");
        expect(requestOf(onSubmit).create).toMatchObject({
          filter_rules: [{ field: "data.change", op: "equals", value: ["approved"] }],
        });
      });

      it("Should compare the fields of the payload of a link", () => {
        render(<EditorHarness draft={readyDraft({ start: "webhook" })} />);

        fireEvent.click(screen.getByTestId("automation-rule-add"));
        change("automation-rule-field-0", "data.action");
        change("automation-rule-value-0", "deploy_started");
        expect(result()).toHaveTextContent("Would start");

        change("automation-rule-field-0", "data.branch");
        expect(result()).toHaveTextContent("Would not start");
        expect(sample().getByRole("listitem")).toHaveTextContent("Not in this event");
      });
    });

    it("Should say that the issue trigger needs its extension", async () => {
      extensions.value = { isSuccess: true, data: [] };
      try {
        render(<EditorHarness draft={readyDraft()} />);
        fireEvent.click(screen.getByTestId("automation-start-event"));
        fireEvent.click(screen.getByTestId("automation-ready-trigger-github.issue_opened"));
        expect(screen.getByTestId("automation-github-missing")).toHaveTextContent(
          "Needs the GitHub extension"
        );
        expect(
          within(screen.getByTestId("automation-github-missing")).getByRole("link")
        ).toHaveAttribute("href", "/marketplace");
        expect(screen.queryByLabelText("Repository")).not.toBeInTheDocument();
        expect(submit()).toBeDisabled();
      } finally {
        extensions.value = { isSuccess: false, data: [] };
      }
    });
  });

  describe("Tell an always-on agent (UT-061)", () => {
    const GLOBAL_TRIAGE = agentInstanceFixture({
      id: "ainst-global",
      agent_name: "triage",
      workspace_id: "",
      scope: "@user",
    });

    beforeEach(() => {
      alwaysOnInstances.read = async () => [];
    });

    function eventDraft() {
      return readyDraft({ start: "event", agent_name: "" });
    }

    it("Should allow the always-on target on a schedule with responsibility controls [IT-008]", async () => {
      alwaysOnInstances.read = async () => [GLOBAL_TRIAGE];
      render(<EditorHarness draft={readyDraft({ agent_name: "" })} />);

      const target = screen.getByTestId("automation-does-always-on");
      expect(target).toBeEnabled();
      fireEvent.click(target);

      const agent = await screen.findByTestId("automation-always-on-agent");
      await screen.findByRole("option", { name: "Triage Lead" });
      fireEvent.change(agent, { target: { value: "triage" } });
      fireEvent.change(screen.getByTestId("automation-always-on-scope"), { target: { value: "" } });

      expect(screen.getByTestId("automation-always-on-schedule-fields")).toBeInTheDocument();
      expect(screen.getByTestId("automation-delivery-check")).toBeInTheDocument();
      expect(screen.getByTestId("automation-respect-quiet-switch")).toBeInTheDocument();
      expect(screen.getByTestId("automation-expires-at-picker")).toBeInTheDocument();
      expect(screen.getByTestId("automation-required-read-add")).toBeInTheDocument();
    });

    it("Should require an instruction only for work and keep the mode when the language changes", () => {
      const previous = getLocalePreference();
      try {
        render(<EditorHarness draft={readyDraft({ prompt: "   " })} />);
        fireEvent.click(screen.getByTestId("automation-does-always-on"));
        const work = screen.getByTestId("automation-delivery-act");
        expect(work).toHaveAttribute("aria-checked", "true");
        expect(work).toHaveTextContent("Do the work");
        expect(screen.getByLabelText("What should the agent do?")).toBeRequired();
        expect(submit()).toBeDisabled();
        fireEvent.click(screen.getByTestId("automation-delivery-check"));
        expect(submit()).toBeEnabled();
        expect(screen.getByTestId("automation-always-on-prompt")).not.toBeRequired();
        fireEvent.click(work);
        fireEvent.change(screen.getByTestId("automation-always-on-prompt"), {
          target: { value: "Send the report." },
        });
        expect(submit()).toBeEnabled();
        expect(sentence()).toHaveTextContent("to send the report");
        act(() => setLocalePreference("pt-BR"));
        expect(screen.getByTestId("automation-delivery-act")).toHaveTextContent("Fazer o trabalho");
        expect(screen.getByTestId("automation-delivery-act")).toHaveAttribute(
          "aria-checked",
          "true"
        );
        expect(screen.getByTestId("automation-always-on-prompt")).toHaveValue("Send the report.");
      } finally {
        act(() => setLocalePreference(previous));
      }
    });

    it.each(["event", "webhook"])("Should explain why a %s cannot start work [UT-026]", start => {
      render(<EditorHarness draft={readyDraft()} />);
      fireEvent.click(screen.getByTestId("automation-does-always-on"));
      fireEvent.click(screen.getByTestId(`automation-start-${start}`));
      expect(screen.queryByTestId("automation-delivery-act")).not.toBeInTheDocument();
      expect(screen.getByText(/Only schedules can start work/)).toBeVisible();
      fireEvent.click(screen.getByTestId("automation-start-schedule"));
      expect(screen.getByTestId("automation-delivery-act")).toHaveAttribute("aria-checked", "true");
    });

    it("Should show no status while instances load", async () => {
      alwaysOnInstances.read = () => new Promise(() => undefined);
      render(<EditorHarness draft={eventDraft()} />);

      fireEvent.click(screen.getByTestId("automation-does-always-on"));

      expect(await screen.findByText("Loading agents…")).toBeInTheDocument();
      expect(screen.queryByTestId("automation-always-on-missing")).not.toBeInTheDocument();
    });

    it("Should let a link reach an always-on agent in its project (BUG-20261103-link-trigger-always-on-scope)", async () => {
      alwaysOnInstances.read = async () => [
        agentInstanceFixture({
          id: "ainst-project",
          agent_name: "inbox",
          label: "Inbox",
          workspace_id: "ws_test",
          scope: "checkout-api",
        }),
      ];
      render(<EditorHarness draft={readyDraft({ start: "webhook", agent_name: "" })} />);

      fireEvent.click(screen.getByTestId("automation-does-always-on"));
      const agent = await screen.findByTestId("automation-always-on-agent");
      await screen.findByRole("option", { name: "Inbox" });
      fireEvent.change(agent, { target: { value: "inbox" } });

      expect(screen.getByTestId("automation-always-on-scope")).toHaveValue("ws_test");
      expect(screen.getByRole("option", { name: "checkout-api" })).toBeEnabled();
      expect(screen.queryByTestId("automation-always-on-missing")).not.toBeInTheDocument();
      expect(screen.getByTestId("automation-webhook-global-note")).toHaveTextContent(
        "lives where that agent runs"
      );
    });

    it("Should say the agent isn't running here, then move the trigger to where it runs", async () => {
      alwaysOnInstances.read = async () => [GLOBAL_TRIAGE];
      render(<EditorHarness draft={eventDraft()} />);

      fireEvent.click(screen.getByTestId("automation-does-always-on"));
      const agent = await screen.findByTestId("automation-always-on-agent");
      await screen.findByRole("option", { name: "Triage Lead" });
      fireEvent.change(agent, { target: { value: "triage" } });

      expect(await screen.findByTestId("automation-always-on-missing")).toHaveTextContent(
        "triage isn't running in this project"
      );

      fireEvent.change(screen.getByTestId("automation-always-on-scope"), { target: { value: "" } });

      expect(screen.queryByTestId("automation-always-on-missing")).not.toBeInTheDocument();
      expect(screen.getByTestId("automation-always-on-scope")).toHaveValue("");
    });
  });
});

describe("Then run (US-011)", () => {
  const previousRead = heartbeat.read;
  afterEach(() => {
    heartbeat.read = previousRead;
  });

  const action = (id: string) => screen.findByTestId(`automation-action-${id}`);

  it("Should offer the actions only to a quiet check, and save the chosen one", async () => {
    heartbeat.read = async () => heartbeatActionsFixture();
    const onSubmit = vi.fn();
    const { action_id: _action, ...job } = linkedActionJob;
    render(<EditorHarness draft={automationJobToFormDraft(job)} mode="edit" onSubmit={onSubmit} />);

    expect(await action("none")).toHaveAttribute("aria-checked", "true");
    fireEvent.click(await action("draft-replies"));
    expect(await action("draft-replies")).toHaveTextContent("Allowed");
    expect(status()).toHaveTextContent("Ready");
    fireEvent.click(submit());
    expect(onSubmit).toHaveBeenLastCalledWith(
      expect.objectContaining({ action_id: "draft-replies" })
    );

    fireEvent.click(screen.getByTestId("automation-delivery-act"));
    expect(screen.queryByTestId("automation-then-run")).not.toBeInTheDocument();
  });

  it("Should only report when an agent linked an action that nobody allowed", async () => {
    heartbeat.read = async () => heartbeatActionsFixture();
    const job = { ...linkedActionJob, action_linked_by: "agent" };
    render(<EditorHarness draft={automationJobToFormDraft(job)} mode="edit" />);

    expect(await action("draft-replies")).toHaveTextContent("Needs permission");
    expect(screen.getByTestId("automation-action-permission")).toHaveTextContent(
      "You did not choose this action, so you must allow it"
    );
    expect(status()).toHaveTextContent("Only reports");
    expect(submit()).toBeEnabled();

    fireEvent.click(await action("label-new-bugs"));
    expect(screen.queryByTestId("automation-action-permission")).not.toBeInTheDocument();
    expect(status()).toHaveTextContent("Ready");
  });

  it("Should ask for approval when the actions of the agent wait for it", async () => {
    heartbeat.read = async () => heartbeatActionsFixture("unapproved");
    render(<EditorHarness draft={automationJobToFormDraft(linkedActionJob)} mode="edit" />);

    expect(await action("label-new-bugs")).toHaveTextContent("Needs permission");
    expect(screen.getByTestId("automation-action-permission")).toHaveTextContent(
      "wait for your approval"
    );
    expect(status()).toHaveTextContent("Only reports");
  });

  it("Should name an action that is gone and wait for another choice", async () => {
    heartbeat.read = async () => heartbeatActionsFixture("approved", []);
    render(<EditorHarness draft={automationJobToFormDraft(linkedActionJob)} mode="edit" />);

    const gone = await action("missing");
    expect(gone).toHaveTextContent("draft-replies");
    expect(gone).toHaveTextContent("Not found");
    expect(status()).toHaveTextContent("Needs a fix");
    expect(submit()).toBeDisabled();

    fireEvent.click(await action("none"));
    expect(await screen.findByTestId("automation-no-actions")).toBeInTheDocument();
    expect(submit()).toBeEnabled();
  });

  it("Should keep the saved action when the actions cannot be read", async () => {
    heartbeat.read = async () => {
      throw new Error("offline");
    };
    const onSubmit = vi.fn();
    render(
      <EditorHarness
        draft={automationJobToFormDraft(linkedActionJob)}
        mode="edit"
        onSubmit={onSubmit}
      />
    );

    const unread = await screen.findByTestId("automation-actions-error");
    fireEvent.click(submit());
    expect(onSubmit).toHaveBeenCalledWith(expect.objectContaining({ action_id: "draft-replies" }));

    heartbeat.read = async () => heartbeatActionsFixture();
    fireEvent.click(within(unread).getByRole("button"));
    expect(await action("draft-replies")).toHaveAttribute("aria-checked", "true");
  });

  it("Should hide Then run for a CompozyOS without checks", async () => {
    const templates = vi
      .spyOn(checksApi, "listAutomationTriggerTemplates")
      .mockRejectedValue(new AutomationApiError("not found", 404));
    try {
      const { action_id: _action, ...job } = linkedActionJob;
      render(<EditorHarness draft={automationJobToFormDraft(job)} mode="edit" />);
      await vi.waitFor(() =>
        expect(screen.queryByTestId("automation-then-run")).not.toBeInTheDocument()
      );
    } finally {
      templates.mockRestore();
    }
  });
});

it("Should retain the edited name and schedule when the language changes", () => {
  const previous = getLocalePreference();
  try {
    render(<EditorHarness draft={readyDraft()} />);
    const input = screen.getByTestId("automation-name-input");
    fireEvent.change(input, { target: { value: "my-name" } });
    fireEvent.click(screen.getByRole("button", { name: "Weekdays 9am" }));
    const monday = screen.getByRole("button", { name: "Monday" });
    monday.focus();
    act(() => {
      setLocalePreference("pt-BR");
    });
    expect(screen.getByRole("button", { name: "segunda-feira" })).toBe(monday);
    expect(monday).toHaveFocus();
    expect(monday).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Dias úteis às 9h" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(screen.getByTestId("automation-name-input")).toHaveValue("my-name");
    fireEvent.click(monday);
    expect(readout()).toHaveTextContent("0 9 * * 2-5");
  } finally {
    act(() => {
      setLocalePreference(previous);
    });
  }
});
