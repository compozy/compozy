import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { Button } from "@compozy/ui";
import { AgentProfileHero } from "../agent-profile/agent-profile-hero";
import { AgentFindingsPanel, AgentRecentWork } from "../agent-profile/agent-profile-work";
import type { UseAgentRuntimeEditorResult } from "../../hooks/use-agent-runtime-editor";
import { AgentProfileSetup } from "../agent-profile/agent-profile-setup";

function modelView(overrides: Partial<UseAgentRuntimeEditorResult> = {}) {
  return {
    value: { provider: "claude", model: "claude-opus-5-5", reasoning_effort: "high" },
    speed: "normal",
    overridden: false,
    onChange: fn(),
    onSpeedChange: fn(),
    onUseDefault: fn(),
    reserve: { routes: [], fixedByConfig: false, onChange: fn() },
    providerOptions: [{ id: "claude", name: "Claude", runtime_provider: "claude" }],
    providersLoading: false,
    providerSourceError: null,
    onRetryProviderSource: fn(),
    runtimeModels: [
      {
        id: "claude-opus-5-5",
        provider: "claude",
        name: "Opus 5.5",
        efforts: ["low", "medium", "high", "xhigh"],
        availability: "live",
        curated: true,
      },
      {
        id: "claude-sonnet-5-5",
        provider: "claude",
        name: "Sonnet 5.5",
        efforts: ["low", "medium", "high"],
        availability: "live",
        curated: true,
      },
    ],
    modelCatalogLoading: false,
    modelCatalogRefreshing: false,
    modelCatalogError: null,
    onRefreshCatalog: fn(),
    onOpenProviderSettings: fn(),
    isPending: false,
    error: null,
    conflictMessage: null,
    onReload: null,
    onDismissError: fn(),
    ...overrides,
  } satisfies UseAgentRuntimeEditorResult;
}

const meta: Meta<typeof AgentProfileSetup> = {
  title: "systems/agent/components/AgentProfileSetup",
  component: AgentProfileSetup,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "How an always-on agent is set up. The Model row is the runtime selector itself: a pick saves at once.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[22rem] max-w-full">
        <Story />
      </div>
    ),
  ],
  args: {
    alwaysOn: true,
    readOnly: false,
    model: modelView(),
    summaries: {
      behavior: "Watch new issues and propose the next step",
      checkIns: "On in 1 project",
      memory: "3 notes",
      tools: "Everything it's allowed",
      permissions: "Accept edits",
    },
    onOpenBehavior: fn(),
    onOpenCheckIns: fn(),
    onOpenMemory: fn(),
    onOpenTools: fn(),
    onOpenPermissions: fn(),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const UsesDefault: Story = {};

export const Overridden: Story = {
  args: {
    model: modelView({
      overridden: true,
      value: { provider: "claude", model: "claude-sonnet-5-5", reasoning_effort: "medium" },
    }),
  },
};

export const SaveFailed: Story = {
  args: {
    model: modelView({ overridden: true, error: "Couldn't update the model" }),
  },
};

export const ReserveModels: Story = {
  args: {
    model: modelView({
      reserve: {
        routes: [
          { provider: "claude", model: "claude-sonnet-5-5", reasoning_effort: "medium" },
          { provider: "claude", model: "claude-opus-5-5" },
        ],
        fixedByConfig: false,
        onChange: fn(),
      },
    }),
  },
};

export const ReadOnly: Story = {
  args: { readOnly: true, owner: "Acme kit", model: modelView({ overridden: true }) },
};

export const ProfileAndSessions: Story = {
  render: args => (
    <div className="flex min-w-0 flex-col gap-5">
      <AgentProfileHero
        action={
          <Button size="sm" variant="secondary" onClick={fn()}>
            Open session
          </Button>
        }
        identity={{
          name: "triage",
          label: "Triage Lead",
          description: "Reviews incoming issues and routes them to the right project.",
          appearance: { avatar: "generated", seed: "triage" },
          provider: "claude",
          alwaysOn: true,
          readOnly: false,
        }}
        line="Waiting for a decision"
        onSave={fn()}
        state="needs-you"
      />
      <AgentFindingsPanel
        findings={[
          {
            id: "one",
            title: "Review the release notes",
            scope: "internationalization-preview",
            when: "4m ago",
            workspaceId: "preview",
            waiting: true,
          },
        ]}
        onOpen={fn()}
      />
      <AgentRecentWork
        items={[
          {
            id: "release",
            title: "customer-experience-internationalization",
            detail: "Prepared the release notes",
            when: "1h ago",
            tone: "success",
          },
        ]}
        onOpen={fn()}
      />
      <AgentProfileSetup {...args} />
    </div>
  ),
};
