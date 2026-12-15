import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";
import { HttpResponse } from "msw";
import { useState } from "react";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";

import { PanelBlockHostContext, type PanelBlockHost } from "../../contexts/panel-block-context";
import {
  RERUN_ACTION,
  SPEC_CYCLE_STATES,
  type SpecCycleState,
  specCycleStateTree,
} from "../../mocks/panel-fixtures";
import { createPanelActionStore } from "../../stores/panel-action-store";
import { PanelBlockList, PanelBlockView } from "../blocks/panel-block-view";
import { SessionPanelFrame } from "../session-panel-frame";
import { PanelHostBody } from "../session-panel-host";

const TAB_IDS = ["overview", "parts", "activity", "integration", "review", "delivery"];

// The run's sessions live in the panel's workspace, so session-bound rows show live state.
const WORKSPACE_ID = primarySessionFixture.workspace_id;

const host: PanelBlockHost = {
  extensionName: "spec-cycle",
  workspaceId: WORKSPACE_ID,
  actions: createPanelActionStore(),
  runAction: async () => true,
  renderBlocks: blocks => <PanelBlockList blocks={blocks} />,
  headerCondensed: false,
  onOpenSession: () => undefined,
};

interface SpecCyclePanelProps {
  /** The panel width: 420 and 480 px are the drawer sizes, 75% the widest split. */
  width: "420px" | "480px" | "75%";
  tab: string;
  /** The run state the Go producer drew for the sample spec. */
  state: SpecCycleState;
}

/** The host composition of `SessionPanelHost` on a fixture tree: frame, header, tabs and body. */
function SpecCyclePanel({ width, tab: initialTab, state }: SpecCyclePanelProps) {
  const [tab, setTab] = useState(initialTab);
  const tree = specCycleStateTree(state);
  const currentTab = tree.tabs?.find(candidate => candidate.id === tab);
  return (
    <div className="flex h-screen justify-end bg-canvas-soft">
      <div className="flex h-full flex-col border-l border-line bg-canvas" style={{ width }}>
        <PanelBlockHostContext value={host}>
          <SessionPanelFrame
            activeTab={tab}
            header={tree.header ? <PanelBlockView block={tree.header} /> : null}
            icon="activity"
            onClose={() => undefined}
            onTabChange={setTab}
            tabs={(tree.tabs ?? []).map(item => ({
              value: item.id,
              label: item.title,
              count: item.badge ?? undefined,
            }))}
            title="Spec cycle"
          >
            <PanelHostBody
              citationKey={undefined}
              currentTab={currentTab}
              key={`${state}-${tab}`}
              revision="fixture"
              tree={tree}
            />
          </SessionPanelFrame>
        </PanelBlockHostContext>
      </div>
    </div>
  );
}

const meta: Meta<typeof SpecCyclePanel> = {
  title: "systems/session-panels/components/SpecCyclePanel",
  component: SpecCyclePanel,
  parameters: {
    layout: "fullscreen",
    msw: {
      handlers: [
        compozyApiMock.get("/api/sessions/{session_id}", ({ params }) =>
          HttpResponse.json({
            session: { ...primarySessionFixture, id: String(params.session_id) },
          })
        ),
      ],
    },
    docs: {
      description: {
        component:
          "The spec-cycle panel trees that the Go producer draws for a sample run in each prototype state (`panel-spec-cycle-states.json`), shown through the production block registry in the session panel frame. Parity captures compare each tab and state with the approved prototype.",
      },
    },
  },
  args: { width: "480px", tab: "overview", state: "running" },
  argTypes: {
    state: { control: "select", options: SPEC_CYCLE_STATES },
    width: { control: "inline-radio", options: ["420px", "480px", "75%"] },
    tab: { control: "select", options: TAB_IDS },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Story sentence, stage track, path to finish and usage, with Technical details folded. */
export const Overview: Story = {};

/** The dependency map with its Map and List views and the key-path filter. */
export const Parts: Story = { args: { tab: "parts" } };

/** Right now, the parallel timeline and the plain-language history. */
export const Activity: Story = { args: { tab: "activity" } };

/** Work landing on the shared branch, with the overlap the conductor is combining. */
export const Integration: Story = { args: { tab: "integration", state: "conflict" } };

/** Open must-fix findings that the conductor sent back for a fix. */
export const Review: Story = { args: { tab: "review", state: "review" } };

/** Merge readiness with one failed check that the conductor is handling. */
export const Delivery: Story = { args: { tab: "delivery", state: "ci-red" } };

/** The build plan stop: the conductor waits for you to accept the plan. */
export const PlanWaiting: Story = { args: { state: "plan-waiting" } };

/** A blocked part that needs your input. */
export const Blocked: Story = { args: { state: "blocked" } };

/** The merge authorization stop on a pull request. */
export const ReadyToMerge: Story = { args: { tab: "delivery", state: "ready-to-merge" } };

/** The merged run. */
export const Merged: Story = { args: { state: "merged" } };

/** The merge authorization stop on a local branch without a forge. */
export const NoForge: Story = { args: { tab: "delivery", state: "no-forge" } };

/** The narrowest drawer: the tab strip scrolls and every block fits. */
export const NarrowOverview: Story = { args: { width: "420px" } };

/** The widest split. */
export const WideOverview: Story = { args: { width: "75%" } };

/** Narrow extension controls keep full labels, values and the field's own error. */
export const NarrowControls: Story = {
  render: () => (
    <div className="flex w-80 max-w-full flex-col gap-3 bg-canvas p-4">
      <PanelBlockHostContext value={host}>
        <PanelBlockList
          blocks={[
            {
              type: "metric_grid",
              metrics: [
                { label: "Checks completed since the last release", value: "1,048,576" },
                { label: "Target environment", value: "preproduction-europe" },
              ],
            },
            {
              type: "form",
              fields: [{ id: "suite", type: "text", label: "Test suite", required: true }],
              submit: {
                action: {
                  ...RERUN_ACTION,
                  label: "Run the selected checks again in this environment",
                },
              },
            },
            {
              type: "empty",
              text: "No results for the selected environment yet",
              hint: "Results appear when the first check finishes.",
            },
          ]}
        />
      </PanelBlockHostContext>
    </div>
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: /Run the selected checks/ }));
    await expect(canvas.getByRole("textbox", { name: /Test suite/ })).toHaveAccessibleDescription(
      "Test suite is required."
    );
  },
};
