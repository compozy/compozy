import { agentFixtures } from "@/systems/agent/mocks";
import { agentInstanceFixture } from "@/systems/agent/mocks/instance-fixtures";
import { seedAgentInstanceMock } from "@/systems/agent/mocks/instance-handlers";
import { useState } from "react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";
import { userEvent, within } from "storybook/test";

import {
  storyAgentNames,
  storyWorkspaceIds,
  storyWorkspaceNames,
} from "@/storybook/fintech-scenario";
import { storybookMswParameters } from "@/storybook/msw";
import type { AutomationEditorSection } from "@/systems/automation";
import { AutomationEditorDialog } from "@/systems/automation/components/automation-editor-dialog";
import { filterRuleRow } from "@/systems/automation/lib/automation-filter-rules";
import {
  automationCondition,
  automationJobToFormDraft,
  createAutomationFormDraft,
  type AutomationFormDraft,
} from "@/systems/automation/lib/automation-form-draft";
import {
  heartbeatActionsFixture,
  linkedActionJob,
} from "@/systems/automation/mocks/linked-action-fixtures";

const meta: Meta<typeof AutomationEditorDialog> = {
  title: "systems/automation/components/AutomationEditorDialog",
  component: AutomationEditorDialog,
  parameters: {
    layout: "fullscreen",
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

const ACTIVE_WORKSPACE_ID = storyWorkspaceIds.hq;

const storyWorkspaces = [
  { id: storyWorkspaceIds.hq, name: storyWorkspaceNames.hq },
  { id: storyWorkspaceIds.risk, name: storyWorkspaceNames.risk },
  { id: storyWorkspaceIds.growth, name: storyWorkspaceNames.growth },
];

function readySchedule(): AutomationFormDraft {
  return {
    ...createAutomationFormDraft(ACTIVE_WORKSPACE_ID),
    name: "morning-digest",
    agent_name: storyAgentNames.product,
    prompt: "Summarize yesterday's sessions for the team channel.",
    schedule: { mode: "cron", expr: "0 9 * * 1-5" },
  };
}

function readyEvent(): AutomationFormDraft {
  return {
    ...createAutomationFormDraft(ACTIVE_WORKSPACE_ID, { start: "event" }),
    name: "summarize-failures",
    agent_name: storyAgentNames.support,
    conditions: [automationCondition("data.stop_reason", "error")],
    prompt:
      'Session {{ .Data.session_id }} stopped with reason "{{ .Data.stop_reason }}". ' +
      "Summarize what went wrong and one suggested next step.",
  };
}

function readyLink(): AutomationFormDraft {
  return {
    ...createAutomationFormDraft(ACTIVE_WORKSPACE_ID, { start: "webhook" }),
    name: "deploy-webhook",
    agent_name: storyAgentNames.product,
    endpoint_slug: "deploy",
    webhook_id: "wbh_abc123",
    webhook_secret_value: "whsec_demo",
    prompt: "A deploy started: {{ .Data.payload }}. Watch it and report back.",
  };
}

function readyFileTrigger(): AutomationFormDraft {
  return {
    ...createAutomationFormDraft(ACTIVE_WORKSPACE_ID, { start: "event" }),
    name: "removed-prices",
    agent_name: storyAgentNames.product,
    prompt: "Say which price list was removed: {{ .Data.path }}.",
    event: "source.changed",
    template_id: "file.changed",
    template_config: { path: "prices/*.csv", every: "5m" },
    rules: [filterRuleRow("change", "equals", "deleted")],
  };
}

interface HarnessProps {
  id?: string;
  initialDraft: () => AutomationFormDraft;
  mode?: "create" | "edit";
  lockedLoop?: string;
  section?: AutomationEditorSection;
  submitError?: string;
  submitErrorField?: "name";
}

function AutomationEditorHarness({
  id,
  initialDraft,
  mode = "create",
  lockedLoop,
  section,
  submitError,
  submitErrorField,
}: HarnessProps) {
  const [draft, setDraft] = useState<AutomationFormDraft>(initialDraft);

  return (
    <AutomationEditorDialog
      agents={agentFixtures}
      activeWorkspaceId={ACTIVE_WORKSPACE_ID}
      editor={{
        id,
        draft,
        isPending: false,
        lockedLoop,
        mode,
        onCancel: () => undefined,
        onChange: setDraft,
        onSubmit: () => undefined,
        section,
        submitError,
        submitErrorField,
      }}
      workspaces={storyWorkspaces}
    />
  );
}

/** editor VC-01: a new schedule, ready to create. */
export const NewSchedule: Story = {
  args: {},
  render: () => <AutomationEditorHarness initialDraft={readySchedule} />,
};

/** editor VC-01: an event start with a condition. */
export const NewOnEvent: Story = {
  args: {},
  render: () => <AutomationEditorHarness initialDraft={readyEvent} />,
};

/** US-012: a saved schedule that reads a web address first. Test now is available. */
export const CheckFirst: Story = {
  args: {},
  render: () => (
    <AutomationEditorHarness
      id="late-orders"
      initialDraft={() => ({
        ...readySchedule(),
        precheck: { kind: "http", with: { url: "https://status.example.com/orders" } },
      })}
      mode="edit"
    />
  ),
};

function heartbeatHandlers(...args: Parameters<typeof heartbeatActionsFixture>) {
  return storybookMswParameters({
    agent: [
      http.get("/api/agents/:name/heartbeat", () =>
        HttpResponse.json(heartbeatActionsFixture(...args))
      ),
    ],
  });
}

const thenRunJob = { ...linkedActionJob, workspace_id: ACTIVE_WORKSPACE_ID };

/** The always-on agent that the schedule asks, in the project of the editor. */
function seedThenRunAgent() {
  seedAgentInstanceMock([
    agentInstanceFixture({
      agent_name: linkedActionJob.agent_name,
      workspace_id: ACTIVE_WORKSPACE_ID,
      scope: storyWorkspaceNames.hq,
    }),
  ]);
}

/** US-011: a quiet check runs one action of HEARTBEAT.md. */
export const ThenRun: Story = {
  args: {},
  beforeEach: seedThenRunAgent,
  parameters: heartbeatHandlers(),
  render: () => (
    <AutomationEditorHarness
      initialDraft={() => automationJobToFormDraft(thenRunJob)}
      mode="edit"
    />
  ),
};

/** US-011 EC-2: an agent linked the action, so the schedule only reports until a person allows it. */
export const ThenRunNeedsPermission: Story = {
  args: {},
  beforeEach: seedThenRunAgent,
  parameters: heartbeatHandlers(),
  render: () => (
    <AutomationEditorHarness
      initialDraft={() => automationJobToFormDraft({ ...thenRunJob, action_linked_by: "agent" })}
      mode="edit"
    />
  ),
};

/** US-011 EC-1: the action is not in HEARTBEAT.md anymore. */
export const ThenRunMissing: Story = {
  args: {},
  beforeEach: seedThenRunAgent,
  parameters: heartbeatHandlers("approved", []),
  render: () => (
    <AutomationEditorHarness
      initialDraft={() => automationJobToFormDraft(thenRunJob)}
      mode="edit"
    />
  ),
};

/** US-013: a ready trigger with a rule that stops the sample event. */
export const ReadyTrigger: Story = {
  args: {},
  render: () => <AutomationEditorHarness initialDraft={readyFileTrigger} />,
};

/** editor VC-01: a link start, always in User. */
export const NewOnLink: Story = {
  args: {},
  render: () => <AutomationEditorHarness initialDraft={readyLink} />,
};

/** editor VC-05: a blank draft reads "Needs a fix" with the missing parts dashed. */
export const NeedsAFix: Story = {
  args: {},
  render: () => (
    <AutomationEditorHarness initialDraft={() => createAutomationFormDraft(ACTIVE_WORKSPACE_ID)} />
  ),
};

/** editor VC-02: the preview swap for a schedule (next runs + request). */
export const Preview: Story = {
  args: {},
  render: () => <AutomationEditorHarness initialDraft={readySchedule} />,
  play: async ({ canvasElement }) => {
    // The dialog portals out of the story root.
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByTestId("automation-preview-toggle"));
  },
};

/** editor VC-03: Options open with retries on. */
export const OptionsOpen: Story = {
  args: {},
  render: () => (
    <AutomationEditorHarness
      initialDraft={() => ({
        ...readySchedule(),
        retry: { strategy: "backoff", max_retries: 3, base_delay: "2s" },
      })}
      section="options"
    />
  ),
};

/** editor VC-04: edit mode locks Starts and Does and says why. */
export const EditLocked: Story = {
  args: {},
  render: () => <AutomationEditorHarness initialDraft={readySchedule} mode="edit" />,
};

/** US-027: the Loop page seed fixes Does to its Loop. */
export const FromLoopPage: Story = {
  args: {},
  render: () => (
    <AutomationEditorHarness
      initialDraft={() => ({
        ...createAutomationFormDraft(ACTIVE_WORKSPACE_ID, {
          start: "event",
          loop: "review-and-fix",
        }),
        name: "fix-on-failure",
      })}
      lockedLoop="review-and-fix"
    />
  ),
};

/** US-019 EC-1: the daemon's name conflict lands on the Name field. */
export const NameConflict: Story = {
  args: {},
  render: () => (
    <AutomationEditorHarness
      initialDraft={readySchedule}
      submitError="An automation named morning-digest already exists."
      submitErrorField="name"
    />
  ),
};
