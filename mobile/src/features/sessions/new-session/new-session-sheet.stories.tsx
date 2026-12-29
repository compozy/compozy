import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";

import { fixtureSessionOptions } from "@/data/fixture-sessions";
import type { SessionOptions } from "@/data/sessions";
import { SheetFrame } from "@/gallery/screen-frames";

import { NewSessionSheet, type NewSessionSheetProps } from "./new-session-sheet";

const noop = () => undefined;

/** A computer with many agents and projects, with the longest names that a person writes. */
const MANY: SessionOptions = {
  projects: [
    ...fixtureSessionOptions.projects,
    { id: "ws_long", name: "partner-settlement-reconciliation-service-mexico" },
    ...["mobile", "design-system", "data-pipeline", "support-tools"].map(name => ({
      id: `ws_${name}`,
      name,
    })),
  ],
  agents: [
    ...fixtureSessionOptions.agents,
    ...[
      "Security Reviewer",
      "Regional Compliance and Settlement Investigator",
      "Release Notes",
      "Incident Responder",
      "Data Modeler",
      "Docs Writer",
      "QA Walker",
    ].map((displayName, index) => ({
      name: displayName.toLowerCase().replaceAll(" ", "-"),
      displayName,
      appearance: null,
      provider: ["claude", "opencode", "codex"][index % 3]!,
      model: ["claude-opus-5-6", "openrouter/deepseek/deepseek-v4-terminus-preview", "gpt-6.3"][
        index % 3
      ]!,
      reasoningEffort: index % 2 ? "medium" : null,
      isDefault: false,
    })),
  ],
};

const ready = <Option,>(items: readonly Option[]) => ({ status: "ready" as const, items });
const LOADING = { status: "loading" as const };
const FAILED = { status: "error" as const };

/** The pickers change in the gallery. */
function EditableSheet(initial: NewSessionSheetProps) {
  const [computerId, setComputerId] = useState(initial.computerId);
  const [projectId, setProjectId] = useState(initial.projectId);
  const [agentName, setAgentName] = useState(initial.agentName);
  return (
    <NewSessionSheet
      {...initial}
      computerId={computerId}
      projectId={projectId}
      agentName={agentName}
      canStart={Boolean(
        computerId &&
        projectId &&
        agentName &&
        initial.agents.status === "ready" &&
        initial.projects.status === "ready"
      )}
      onSelectComputer={setComputerId}
      onSelectProject={setProjectId}
      onSelectAgent={setAgentName}
    />
  );
}

const meta = {
  title: "Screens/New session",
  component: NewSessionSheet,
  args: {
    computers: [
      { id: "cmp_studio", name: "Studio MacBook Pro" },
      { id: "cmp_office", name: "Office Mac mini" },
    ],
    computerId: "cmp_studio",
    projects: ready(fixtureSessionOptions.projects),
    agents: ready(fixtureSessionOptions.agents),
    projectId: "ws_platform",
    agentName: "analyst",
    canStart: true,
    onSelectComputer: noop,
    onSelectProject: noop,
    onSelectAgent: noop,
    onRetryOptions: noop,
    onStart: noop,
    onCancel: noop,
    onShowComputers: noop,
  },
  parameters: { gallery: "screen" },
  render: args => (
    <SheetFrame>
      <EditableSheet {...args} />
    </SheetFrame>
  ),
} satisfies Meta<typeof NewSessionSheet>;

export default meta;
type Story = StoryObj<typeof meta>;

export const ReadyToStart: Story = {};

/** Six agents and "Show all". The selected agent is in the first rows. */
export const ManyChoices: Story = {
  args: {
    projects: ready(MANY.projects),
    agents: ready(MANY.agents),
    projectId: "ws_long",
    agentName: "docs-writer",
  },
};

export const Starting: Story = { args: { creating: true } };

export const LoadingComputers: Story = {
  args: { computers: null, computerId: null, projects: LOADING, agents: LOADING },
};

export const LoadingProjects: Story = {
  args: { projects: LOADING, agents: LOADING, projectId: null, agentName: null },
};

/** Another project was just chosen. "Start" waits for its agents. */
export const LoadingAgents: Story = {
  args: { projectId: "ws_docs", agents: LOADING, agentName: null },
};

export const AgentsFailed: Story = {
  args: { projectId: "ws_docs", agents: FAILED, agentName: null },
};

export const ProjectsFailed: Story = {
  args: { projects: FAILED, agents: LOADING, projectId: null, agentName: null },
};

export const NoProjects: Story = {
  args: {
    projects: ready([]),
    projectId: null,
  },
};

export const NoAgents: Story = {
  args: {
    agents: ready([]),
    agentName: null,
  },
};

export const NoComputerOnline: Story = { args: { computers: [], computerId: null } };

export const ComputerWentOffline: Story = {
  args: {
    error: { kind: "failed", computerName: "Studio MacBook Pro", reason: null },
  },
};

export const ChoiceGone: Story = {
  args: {
    error: { kind: "choice_gone", computerName: "Studio MacBook Pro", reason: null },
  },
};
