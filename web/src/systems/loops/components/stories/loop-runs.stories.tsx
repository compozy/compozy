import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ComponentProps } from "react";

import { StorySurface } from "@/storybook/story-layout";

import { LoopRunsSkeleton } from "../runs/loop-runs-skeleton";
import { LoopRunsView } from "../runs/loop-runs-view";
import type { LoopOutcomeValue } from "../../lib/loop-runs-view";
import type { LoopRun } from "../../types";
import { loopRunFixtures } from "../../mocks/fixtures";
import { dozensActiveRuns } from "./loop-runs-scale-fixtures";
import { STORY_NOW } from "./loop-run-page-fixture-world";
import { scopedListingScopeFixture } from "@/systems/profiles/mocks";

const meta: Meta<typeof LoopRunsView> = {
  title: "systems/loops/components/LoopRuns",
  component: LoopRunsView,
  parameters: { layout: "fullscreen" },
};

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * When the degraded read landed, near the board's staged 40s.
 *
 * Stamped once when the module loads rather than on every render: a pinned ISO
 * would age into "3w ago" and reading the clock during render is impure. Each
 * capture navigates to a fresh page, so the sentence lands within seconds of the
 * staged window.
 */
const STALE_READ_AT = new Date(Date.now() - 40_000).toISOString();

const projectOfFixture = () => ({ kind: "project", name: "launch-hq" }) as const;

function RunsHarness({
  outcome = "all",
  runs = loopRunFixtures,
  isReconnecting = false,
  projectOf,
}: {
  outcome?: LoopOutcomeValue;
  runs?: readonly LoopRun[];
  isReconnecting?: boolean;
  projectOf?: ComponentProps<typeof LoopRunsView>["projectOf"];
}) {
  return (
    <StorySurface className="p-8">
      <div className="mx-auto max-w-[1320px]">
        <LoopRunsView
          isReconnecting={isReconnecting}
          lastReadAt={isReconnecting ? STALE_READ_AT : undefined}
          nowMs={STORY_NOW}
          // The host wires both branches (`loop-runs-location.tsx`): browse the
          // catalog when nothing has ever run, clear the filter otherwise. A
          // story that omitted it captured an empty state with no action at all.
          onEmptyAction={() => undefined}
          onRetry={() => undefined}
          profileScope={scopedListingScopeFixture}
          projectOf={projectOf}
          outcome={outcome}
          runs={runs}
        />
      </div>
    </StorySurface>
  );
}

export const Default: Story = {
  render: () => <RunsHarness />,
};

/** The toolbar outcome chip narrows the partition to one status. */
export const OutcomeFiltered: Story = {
  render: () => <RunsHarness outcome="done" />,
};

/** No fixture run is `watching`, so the outcome filter reaches the truthful empty state. */
export const OutcomeFilteredEmpty: Story = {
  render: () => <RunsHarness outcome="watching" />,
};

/** VC-34 · a workspace that has never run a loop explains how to start one. */
export const EmptyWorkspace: Story = {
  render: () => <RunsHarness runs={[]} />,
};

/** VC-35 · dozens of them active: scale changes the count, not the composition. */
export const DozensActive: Story = {
  render: () => <RunsHarness runs={dozensActiveRuns} />,
};

/** VC-36 · a dropped stream is not an empty workspace and never borrows its words. */
export const TransportDegraded: Story = {
  render: () => <RunsHarness isReconnecting />,
};

/** Under All projects each row names its project, and the columns still agree between groups. */
export const AllProjects: Story = {
  render: () => <RunsHarness projectOf={projectOfFixture} />,
};

/** The first read has not answered: the roster's table frame with its real column header. */
export const RosterLoading: Story = {
  render: () => (
    <div className="min-h-dvh bg-canvas p-6">
      <LoopRunsSkeleton withProject={false} />
    </div>
  ),
};

/** Under All projects the roster also has its Project column. */
export const RosterLoadingAllProjects: Story = {
  render: () => (
    <div className="min-h-dvh bg-canvas p-6">
      <LoopRunsSkeleton withProject />
    </div>
  ),
};
