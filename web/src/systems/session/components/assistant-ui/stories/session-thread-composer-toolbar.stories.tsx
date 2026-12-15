import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";
import { HttpResponse } from "msw";
import { expect, screen, userEvent, waitFor, within } from "storybook/test";

import { SessionThread } from "@/components/assistant-ui/session-thread";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { SessionChatRuntimeProvider } from "@/systems/session/components/session-chat-runtime-provider";
import type { SessionMonitorPayload } from "@/systems/session/adapters/session-monitor-api";
import { MonitorComposerControl } from "@/systems/session/components/monitor-composer-control";
import { SessionComposerAgentControl } from "@/systems/session/components/session-composer-agent-control";
import { SessionProcessesComposerControl } from "@/systems/session/components/session-processes-composer-control";
import { SessionPromptRuntimeProvider } from "@/systems/session/contexts/session-prompt-runtime-context";
import { useSessionComposerAgentSwitch } from "@/systems/session/hooks/use-session-composer-agent-switch";
import type { SessionPayload } from "@/systems/session/types";
import { SubagentComposerControl } from "@/systems/session/components/subagents/subagent-composer-control";
import { primarySessionFixture, sessionProcessTreesFixture } from "@/systems/session/mocks";
import { agentFixtures } from "@/systems/agent/mocks";
import type { AgentPayload } from "@/systems/agent";

import { baseArgs, composerToolbarArgs } from "./session-thread-story-runtime";
import { mixedStreamingTranscript, transcriptPayload } from "./session-thread-story-transcripts";

const storyWorkspaceId = primarySessionFixture.workspace_id ?? "ws_alpha";

/**
 * The session composer's control row (issue #826). Every control is 28 px tall:
 * icon-only tools are the `InputGroupButton` `tool-icon` square, tools with a
 * label or count are the padded `tool` pill, 4 px apart inside the tool and
 * action groups, which wrap in narrow windows.
 */
const meta: Meta<typeof SessionThread> = {
  title: "systems/session/components/assistant-ui/SessionThread/ComposerToolbar",
  component: SessionThread,
  parameters: {
    layout: "fullscreen",
    ...storybookMswParameters({
      session: [
        compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}/transcript", () =>
          HttpResponse.json(transcriptPayload(mixedStreamingTranscript))
        ),
      ],
    }),
  },
  decorators: [
    Story => (
      <SessionChatRuntimeProvider
        sessionId={primarySessionFixture.id}
        workspaceId={storyWorkspaceId}
      >
        <div className="flex h-[640px] max-h-dvh w-full flex-col bg-background border border-line">
          <Story />
        </div>
      </SessionChatRuntimeProvider>
    ),
  ],
};

export default meta;

type Story = StoryObj<typeof meta>;

/** Idle — model picker, folder, context ring, subagents and attach, then the send disc. */
export const Idle: Story = {
  args: { ...baseArgs, ...composerToolbarArgs },
};

/**
 * Turn running — the live subagents count widens its tool into a pill, and Stop
 * takes the send disc's place with no visible shortcut badges (the Enter hint
 * stays for screen readers).
 */
export const Busy: Story = {
  args: {
    ...baseArgs,
    ...composerToolbarArgs,
    subagentControl: (
      <SubagentComposerControl
        subagents={[]}
        counts={{ live: 2, total: 3, failed: 0, attention: 0 }}
      />
    ),
    isSessionRunning: true,
    allowBusyInput: true,
    onQueuePrompt: () => undefined,
    onSteerPrompt: () => undefined,
  },
};

/**
 * The subagents popover while its roster loads: placeholder rows in the roster's own frame, one
 * per row the session's summary reports, under the real heading and count.
 */
export const SubagentsLoading: Story = {
  tags: ["play-fn"],
  args: {
    ...baseArgs,
    ...composerToolbarArgs,
    subagentControl: (
      <SubagentComposerControl
        subagents={[]}
        counts={{ live: 0, total: 3, failed: 0, attention: 0 }}
        loading
      />
    ),
  },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByTestId("composer-subagents-button"));
    await expect(await screen.findByText("Loading subagents")).toBeInTheDocument();
  },
};

const IN_TWELVE_MINUTES = new Date(Date.now() + 12 * 60_000).toISOString();

const STORY_MONITORS: readonly SessionMonitorPayload[] = [
  {
    monitor_id: "mon-1",
    session_id: primarySessionFixture.id,
    kind: "timer",
    description: "Check CI on PR #875",
    status: "active",
    created_at: new Date().toISOString(),
    deadline_at: IN_TWELVE_MINUTES,
  },
  {
    monitor_id: "mon-2",
    session_id: primarySessionFixture.id,
    kind: "terminal",
    description: "Wait for the release build",
    status: "active",
    until: "match",
    pattern: "published v\\d+",
    created_at: new Date().toISOString(),
    deadline_at: IN_TWELVE_MINUTES,
  },
  {
    monitor_id: "mon-3",
    session_id: primarySessionFixture.id,
    kind: "session",
    description: "Wait for the migration workers",
    status: "active",
    until: "all",
    target_session_ids: ["sess-worker-1", "sess-worker-2", "sess-worker-3"],
    created_at: new Date().toISOString(),
    deadline_at: IN_TWELVE_MINUTES,
  },
];

/** The monitors popover with its rows: what each one watches, when it fires or gives up, Cancel. */
export const Monitors: Story = {
  tags: ["play-fn"],
  args: {
    ...baseArgs,
    ...composerToolbarArgs,
    monitorControl: (
      <MonitorComposerControl
        active={STORY_MONITORS.length}
        monitors={STORY_MONITORS}
        onCancel={() => undefined}
      />
    ),
  },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByTestId("composer-monitors-button"));
    await expect(await screen.findByTestId("composer-monitor-mon-1")).toBeInTheDocument();
  },
};

/**
 * The monitors popover while its list loads: one placeholder row per active monitor the session's
 * summary reports, in the live row's own frame, under the real heading.
 */
export const MonitorsLoading: Story = {
  tags: ["play-fn"],
  args: {
    ...baseArgs,
    ...composerToolbarArgs,
    monitorControl: <MonitorComposerControl active={STORY_MONITORS.length} monitors={[]} loading />,
  },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByTestId("composer-monitors-button"));
    await expect(await screen.findByText("Loading monitors")).toBeInTheDocument();
  },
};

/**
 * The processes popover beside Monitoring: what the session left running, each row's kind, age
 * and `localhost` ports, a Stop per row, and Stop all. Shown only while the count is positive.
 */
export const Processes: Story = {
  tags: ["play-fn"],
  args: {
    ...baseArgs,
    ...composerToolbarArgs,
    monitorControl: <MonitorComposerControl active={1} monitors={STORY_MONITORS.slice(0, 1)} />,
    processControl: (
      <SessionProcessesComposerControl
        count={sessionProcessTreesFixture.length}
        trees={sessionProcessTreesFixture}
        onStop={() => undefined}
        onStopAll={() => undefined}
      />
    ),
  },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByTestId("composer-processes-button"));
    await expect(await screen.findByTestId("session-process-76050")).toBeInTheDocument();
  },
};

/** The processes popover while its list loads: one placeholder row per counted process. */
export const ProcessesLoading: Story = {
  tags: ["play-fn"],
  args: {
    ...baseArgs,
    ...composerToolbarArgs,
    processControl: <SessionProcessesComposerControl count={3} trees={[]} loading />,
  },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByTestId("composer-processes-button"));
    await expect(await screen.findByText("Loading processes")).toBeInTheDocument();
  },
};

const agentSwitchSession: SessionPayload = {
  ...primarySessionFixture,
  type: "user",
  archived_at: null,
  badge: "idle",
};

/**
 * The session window's agent control: the agent picker beside the model picker, wired to the
 * production switch hook and the composer's submit interceptor over the agent mocks.
 */
function AgentSwitchHost(args: ComponentProps<typeof SessionThread>) {
  const agentSwitch = useSessionComposerAgentSwitch({
    session: agentSwitchSession,
    workspaceId: storyWorkspaceId,
    offered: true,
    openInThisWindow: () => undefined,
  });
  return (
    <SessionPromptRuntimeProvider canPrompt session={agentSwitchSession}>
      <SessionThread
        {...args}
        runtimeControl={<SessionComposerAgentControl agentSwitch={agentSwitch} canPrompt />}
        submitInterceptor={agentSwitch.submitInterceptor}
      />
    </SessionPromptRuntimeProvider>
  );
}

/**
 * The daemon sends each agent's display name as `label` (`AgentDef.Label()`); the shared
 * fixtures carry slugs there, so the picker stories serve the names the daemon would.
 */
const AGENT_DISPLAY_NAMES: Record<string, string> = {
  "cto-agent": "CTO",
  "cfo-agent": "CFO",
  "product-manager-agent": "Product Manager",
  "frontend-engineer-agent": "Frontend Engineer",
  "platform-engineer-agent": "Platform Engineer",
  "release-manager-agent": "Release Manager",
  "marketing-lead-agent": "Marketing Lead",
  "copywriter-agent": "Copywriter",
  "support-lead-agent": "Support Lead",
  "fraud-ops-agent": "Fraud Ops",
  "compliance-review-agent": "Compliance Review",
};

const agentSwitchAgents: AgentPayload[] = agentFixtures.map(agent => ({
  ...agent,
  label: AGENT_DISPLAY_NAMES[agent.name] ?? agent.label,
}));

const agentSwitchParameters = storybookMswParameters({
  agent: [
    compozyApiMock.get("/api/agents", () => HttpResponse.json({ agents: agentSwitchAgents })),
  ],
});

async function openAgentPicker(canvasElement: HTMLElement) {
  const trigger = await within(canvasElement).findByTestId("session-composer-agent-select");
  // The trigger stays disabled until the agent catalog's first page arrives.
  await waitFor(() => expect(trigger).toBeEnabled());
  await userEvent.click(trigger);
  return screen.findByRole("option", { name: /^CTO/ });
}

/** The agent picker leads the control row with the session's own agent; the model picker follows. */
export const AgentSwitch: Story = {
  args: { ...baseArgs, ...composerToolbarArgs },
  parameters: agentSwitchParameters,
  render: args => <AgentSwitchHost {...args} />,
};

const inventoryFailure = [
  "Could not load providers for this workspace. The model gateway did not respond.",
  "The connection closed before the gateway returned the list of available models.",
  "The workspace proxy retried the request three times and reached its timeout.",
  "Provider endpoint: https://models.example.test/workspaces/platform/providers",
  "Request ID: 4a6c8efde82c476b854346372ee51a0e24f7870d27d4479caf5de9a196ca1e34",
  "Check the connection to the workspace and retry.",
].join("\n");

/** A long provider response scrolls independently of the draft and its actions. */
export const LongAvailabilityError: Story = {
  tags: ["play-fn"],
  args: { ...baseArgs, ...composerToolbarArgs },
  globals: { viewport: { value: "iphone14" } },
  parameters: storybookMswParameters({
    runtime: [
      compozyApiMock.get("/api/providers", () =>
        HttpResponse.json({ error: inventoryFailure }, { status: 500 })
      ),
    ],
  }),
  render: args => <AgentSwitchHost {...args} />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const error = await canvas.findByRole(
      "region",
      { name: "Runtime availability error" },
      { timeout: 10000 }
    );
    await userEvent.type(canvas.getByLabelText("Session prompt"), "Review the release notes");
    await expect(error.textContent).toBe(inventoryFailure);
    await expect(error.scrollHeight).toBeGreaterThan(error.clientHeight);
    await expect(error.scrollWidth).toBeLessThanOrEqual(error.clientWidth);
    error.focus();
    await expect(error).toHaveFocus();
    error.scrollTop = error.scrollHeight;
    await expect(error.scrollTop).toBeGreaterThan(0);
    await userEvent.tab();
    const retry = canvas.getByRole("button", { name: "Retry" });
    await expect(retry).toHaveFocus();
    const send = canvas.getByRole("button", { name: "Send message" });
    await expect(send).toBeEnabled();
    for (const action of [retry, send]) {
      const bounds = action.getBoundingClientRect();
      const target = canvasElement.ownerDocument.elementFromPoint(
        bounds.left + bounds.width / 2,
        bounds.top + bounds.height / 2
      );
      await expect(action.contains(target)).toBe(true);
    }
  },
};

/** The picker lists on-demand agents; the session's own agent is checked. */
export const AgentSwitchPicker: Story = {
  tags: ["play-fn"],
  args: { ...baseArgs, ...composerToolbarArgs },
  parameters: agentSwitchParameters,
  render: args => <AgentSwitchHost {...args} />,
  play: async ({ canvasElement }) => {
    await expect(await openAgentPicker(canvasElement)).toBeInTheDocument();
  },
};

/**
 * Another agent chosen: the next send continues this conversation with it in a new session, so
 * the model picker gives way to the note until the switch lands or the own agent is chosen again.
 */
export const AgentSwitchArmed: Story = {
  tags: ["play-fn"],
  args: { ...baseArgs, ...composerToolbarArgs },
  parameters: agentSwitchParameters,
  render: args => <AgentSwitchHost {...args} />,
  play: async ({ canvasElement }) => {
    await userEvent.click(await openAgentPicker(canvasElement));
    await expect(
      await within(canvasElement).findByTestId("session-composer-agent-switch-note")
    ).toHaveTextContent("Send to switch agents");
  },
};
