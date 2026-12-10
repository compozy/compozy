import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";

import { PanelBlockHostContext, type PanelBlockHost } from "../../contexts/panel-block-context";
import { specCyclePanelTree } from "../../mocks/panel-fixtures";
import { createPanelActionStore } from "../../stores/panel-action-store";
import { PanelBlockList, PanelBlockView } from "../blocks/panel-block-view";
import { SessionPanelFrame } from "../session-panel-frame";
import { PanelHostBody } from "../session-panel-host";

const TREE = specCyclePanelTree();
const TAB_IDS = (TREE.tabs ?? []).map(tab => tab.id);

const host: PanelBlockHost = {
  extensionName: "spec-cycle",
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
}

/** The host composition of `SessionPanelHost` on a fixture tree: frame, header, tabs and body. */
function SpecCyclePanel({ width, tab: initialTab }: SpecCyclePanelProps) {
  const [tab, setTab] = useState(initialTab);
  const currentTab = TREE.tabs?.find(candidate => candidate.id === tab);
  return (
    <div className="flex h-screen justify-end bg-canvas-soft">
      <div className="flex h-full flex-col border-l border-line bg-canvas" style={{ width }}>
        <PanelBlockHostContext value={host}>
          <SessionPanelFrame
            activeTab={tab}
            header={TREE.header ? <PanelBlockView block={TREE.header} /> : null}
            icon="activity"
            onClose={() => undefined}
            onTabChange={setTab}
            tabs={(TREE.tabs ?? []).map(item => ({ value: item.id, label: item.title }))}
            title="Spec cycle"
          >
            <PanelHostBody
              citationKey={undefined}
              currentTab={currentTab}
              key={tab}
              revision="fixture"
              tree={TREE}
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
    docs: {
      description: {
        component:
          "The spec-cycle panel fixture (`specCyclePanelTree`) drawn through the production block registry: six tabs of the rich visualization kinds in the session panel frame. Parity captures compare each tab with the approved prototype.",
      },
    },
  },
  args: { width: "480px", tab: "overview" },
  argTypes: {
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

/** The parallel timeline above the plain-language history. */
export const Activity: Story = { args: { tab: "activity" } };

/** Work landing on the shared branch and the files more than one part edited. */
export const Integration: Story = { args: { tab: "integration" } };

/** Reviewer progress and findings. */
export const Review: Story = { args: { tab: "review" } };

/** Merge readiness and the automated checks with one failure. */
export const Delivery: Story = { args: { tab: "delivery" } };

/** The narrowest drawer: the tab strip scrolls and every block fits. */
export const NarrowOverview: Story = { args: { width: "420px" } };

/** The widest split. */
export const WideOverview: Story = { args: { width: "75%" } };
