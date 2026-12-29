import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { fn } from "storybook/test";

import {
  buildSettingsDraftFromAgent,
  type AgentSettingsDraft,
} from "../../lib/agent-settings-draft";
import { AgentSettingsAccessSection } from "../agent-settings-access-section";
import { primaryAgentFixture } from "../../mocks/fixtures";
import {
  awaitingApprovalCheckInsModelFixture,
  blankCheckInsModelFixture,
  blankMemoryModelFixture,
  blankSoulDocumentFixture,
  checkInsModelFixture,
  memoryModelFixture,
  soulDocumentFixture,
} from "../../mocks/editor-fixtures";
import type { AgentPayload } from "../../types";
import { AgentCheckInsView } from "../agent-editors/check-ins-view";
import { AgentMemoryView } from "../agent-editors/memory-view";
import {
  AgentPermissionsView,
  type AgentPermissionsViewProps,
} from "../agent-editors/permissions-view";
import { AgentWhatItDoesView } from "../agent-editors/what-it-does-view";

const agent: AgentPayload = {
  ...primaryAgentFixture,
  label: "Triage Lead",
  description: "Watches issues and proposes the next step",
};

const meta: Meta<typeof AgentWhatItDoesView> = {
  title: "systems/agent/components/AgentEditors",
  component: AgentWhatItDoesView,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "The pure views behind Instructions, Heartbeat and Memory. The containers read the files; the page chrome belongs to the route.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="mx-auto w-full max-w-5xl">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const WhatItDoesFilled: Story = {
  render: () => (
    <AgentWhatItDoesView
      agent={agent}
      document={soulDocumentFixture()}
      readOnly={false}
      state="idle"
    />
  ),
};

export const WhatItDoesEmpty: Story = {
  render: () => (
    <AgentWhatItDoesView
      agent={agent}
      document={blankSoulDocumentFixture()}
      readOnly={false}
      state="idle"
    />
  ),
};

export const WhatItDoesExtensionOwned: Story = {
  render: () => (
    <AgentWhatItDoesView
      agent={{ ...agent, package_owned: true }}
      document={soulDocumentFixture()}
      readOnly
      state="idle"
    />
  ),
};

export const CheckInsFilled: Story = {
  render: () => <AgentCheckInsView agent={agent} model={checkInsModelFixture()} state="idle" />,
};

/** #1258: a new script waits before the first check; the notice above Sources asks for it. */
export const CheckInsScriptAwaitingApproval: Story = {
  render: () => (
    <AgentCheckInsView agent={agent} model={awaitingApprovalCheckInsModelFixture()} state="idle" />
  ),
};

/** #1258: the same script on a paused placement; approving now runs it on resume. */
export const CheckInsScriptAwaitingApprovalPaused: Story = {
  render: () => (
    <AgentCheckInsView
      agent={agent}
      model={awaitingApprovalCheckInsModelFixture({ paused: true })}
      state="paused"
    />
  ),
};

export const CheckInsEmpty: Story = {
  render: () => (
    <AgentCheckInsView agent={agent} model={blankCheckInsModelFixture()} state="idle" />
  ),
};

/** The first read of the schedules: placeholders, and no claim that there are none. */
export const CheckInsSchedulesLoading: Story = {
  render: () => {
    const model = checkInsModelFixture();
    return (
      <AgentCheckInsView
        agent={agent}
        model={{ ...model, schedules: { ...model.schedules, isLoading: true } }}
        state="idle"
      />
    );
  },
};

export const CheckInsNowhere: Story = {
  render: () => (
    <AgentCheckInsView
      agent={agent}
      model={checkInsModelFixture({
        instance: null,
        places: [],
        standing: "off",
        nowhere: true,
        on: false,
      })}
      onAddToProject={fn()}
      state="idle"
    />
  ),
};

export const MemoryFilled: Story = {
  render: () => <AgentMemoryView agent={agent} model={memoryModelFixture()} state="idle" />,
};

export const MemoryEmpty: Story = {
  render: () => <AgentMemoryView agent={agent} model={blankMemoryModelFixture()} state="idle" />,
};

const alwaysOnAgent: AgentPayload = { ...agent, kind: "always_on", provider: "claude" };

function permissionsProps(
  overrides: Partial<AgentPermissionsViewProps> = {}
): AgentPermissionsViewProps {
  return {
    agent: alwaysOnAgent,
    providerName: "Claude Code",
    level: "",
    sessionApproval: "",
    rules: [],
    invalidRule: null,
    reviewer: "available",
    degraded: false,
    readOnly: false,
    changes: 0,
    saving: false,
    onLevelChange: fn(),
    onSessionApprovalChange: fn(),
    onRulesChange: fn(),
    onSave: fn(),
    onDiscard: fn(),
    ...overrides,
  };
}

const permissionRules: AgentPermissionsViewProps["rules"] = [
  { id: "docs", kind: "edit", path: "docs/**", decision: "allow" },
  { id: "infra", kind: "edit", path: "infra/**", decision: "deny" },
  { id: "migrations", kind: "delete", path: "db/migrations/**", decision: "deny" },
];

export const PermissionsNothingSet: Story = {
  render: () => <AgentPermissionsView {...permissionsProps()} />,
};

export const PermissionsReviewerUnavailable: Story = {
  render: () => (
    <AgentPermissionsView
      {...permissionsProps({ level: "auto", providerName: "Cursor", reviewer: "unavailable" })}
    />
  ),
};

export const PermissionsReviewerDegraded: Story = {
  render: () => <AgentPermissionsView {...permissionsProps({ level: "auto", degraded: true })} />,
};

export const PermissionsExceptions: Story = {
  render: () => (
    <AgentPermissionsView
      {...permissionsProps({ level: "approve-edits", rules: permissionRules })}
    />
  ),
};

export const PermissionsExceptionInvalid: Story = {
  render: () => (
    <AgentPermissionsView
      {...permissionsProps({
        blocked: "Fix the exception first",
        changes: 1,
        invalidRule: {
          id: "outside",
          message: "Use a path inside the project, such as docs/** or src/app.",
        },
        rules: [
          ...permissionRules,
          { id: "outside", kind: "edit", path: "../secrets", decision: "allow" },
        ],
        sessionApproval: "workspace",
      })}
    />
  ),
};

export const PermissionsOnDemand: Story = {
  render: () => (
    <AgentPermissionsView
      {...permissionsProps({
        agent: { ...agent, kind: "on_demand" },
        settingsLevel: "approve-all",
      })}
    />
  ),
};

export const PermissionsExtensionOwned: Story = {
  render: () => (
    <AgentPermissionsView
      {...permissionsProps({
        agent: { ...alwaysOnAgent, package_owned: true },
        readOnly: true,
        rules: permissionRules,
      })}
    />
  ),
};

function NarrowAccessPanel() {
  const [draft, setDraft] = useState<AgentSettingsDraft>(() => ({
    ...buildSettingsDraftFromAgent(agent),
    layer: "user",
    workspaceAccess: "unrestricted",
  }));
  return (
    <div className="w-80 max-w-full">
      <AgentSettingsAccessSection
        defaultLevel="approve-edits"
        disabled={false}
        readOnly={false}
        draft={draft}
        onPatch={patch => setDraft(prev => ({ ...prev, ...patch }))}
      />
    </div>
  );
}
export const NarrowAccess: Story = { render: () => <NarrowAccessPanel /> };
