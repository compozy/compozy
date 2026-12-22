import type { Meta, StoryObj } from "@storybook/react-native";
import { useState } from "react";

import { fixtureSessionOptions } from "@/data/fixture-sessions";
import type { SessionOptions } from "@/data/sessions";
import { SheetFrame } from "@/gallery/screen-frames";

import { NewSessionSheet, type NewSessionSheetProps } from "./new-session-sheet";

const noop = () => undefined;

const PROMPT = "Find out why the partner replay loses events. Look at the last 7 days.";

const LONG_PROMPT = `${PROMPT} Compare the archive with the partner's own export, and write one line for each event that is in only one of them. If the gap starts at one deploy, name the deploy and the change that caused it. Do not change any data. When you finish, propose the smallest fix and say what it does not cover.`;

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

/** The pickers and the field change in the gallery. */
function EditableSheet(initial: NewSessionSheetProps) {
  const [computerId, setComputerId] = useState(initial.computerId);
  const [projectId, setProjectId] = useState(initial.projectId);
  const [agentName, setAgentName] = useState(initial.agentName);
  const [prompt, setPrompt] = useState(initial.prompt);
  return (
    <NewSessionSheet
      {...initial}
      computerId={computerId}
      projectId={projectId}
      agentName={agentName}
      prompt={prompt}
      canStart={initial.agents.status === "ready" && prompt.trim() !== ""}
      onSelectComputer={setComputerId}
      onSelectProject={setProjectId}
      onSelectAgent={setAgentName}
      onChangePrompt={setPrompt}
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
    prompt: "",
    canStart: false,
    onSelectComputer: noop,
    onSelectProject: noop,
    onSelectAgent: noop,
    onChangePrompt: noop,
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

export const Empty: Story = {};

export const ReadyToStart: Story = { args: { prompt: PROMPT } };

/** The prompt scrolls in its box. The agents and the projects stay below it. */
export const LongPrompt: Story = { args: { prompt: LONG_PROMPT } };

/** Six agents and "Show all". The selected agent is in the first rows. */
export const ManyChoices: Story = {
  args: {
    projects: ready(MANY.projects),
    agents: ready(MANY.agents),
    projectId: "ws_long",
    agentName: "docs-writer",
    prompt: PROMPT,
  },
};

export const Starting: Story = { args: { prompt: PROMPT, creating: true } };

export const LoadingComputers: Story = {
  args: { computers: null, computerId: null, projects: LOADING, agents: LOADING },
};

export const LoadingProjects: Story = {
  args: { projects: LOADING, agents: LOADING, projectId: null, agentName: null },
};

/** Another project was just chosen. "Start" waits for its agents. */
export const LoadingAgents: Story = {
  args: { prompt: PROMPT, projectId: "ws_docs", agents: LOADING, agentName: null },
};

export const AgentsFailed: Story = {
  args: { prompt: PROMPT, projectId: "ws_docs", agents: FAILED, agentName: null },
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
    prompt: PROMPT,
    error: { kind: "failed", computerName: "Studio MacBook Pro", reason: null },
  },
};

export const ProviderSignedOut: Story = {
  args: {
    prompt: PROMPT,
    error: {
      kind: "signed_out",
      computerName: "Studio MacBook Pro",
      reason: "Claude is not signed in: run `claude /login`.",
    },
  },
};
