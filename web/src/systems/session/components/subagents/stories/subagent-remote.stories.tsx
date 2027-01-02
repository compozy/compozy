import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { SessionInspectorSubagentsSection } from "../session-inspector-subagents-section";
import { SubagentCard } from "../subagent-card";
import { SubagentComposerControl } from "../subagent-composer-control";
import { subagentCounts } from "../subagent-format";
import type { SubagentView } from "../types";
import {
  ALL_REMOTE_STATES,
  localWithFiles,
  MIXED_ROSTER,
  remoteStates,
} from "./subagent-remote-fixtures";

/** The subagents that run on another computer: their rows, their cards and what came back. */
const meta: Meta = {
  title: "systems/session/components/subagents/OtherComputers",
  parameters: { layout: "fullscreen" },
};

export default meta;
type Story = StoryObj<typeof meta>;

const Roster = ({ subagents }: { subagents: SubagentView[] }) => (
  <div className="p-8">
    <aside className="w-80 rounded-lg border border-line bg-canvas-soft p-4">
      <SessionInspectorSubagentsSection
        defaultPreviousOpen
        onOpen={fn()}
        onStop={fn()}
        subagents={subagents}
      />
    </aside>
  </div>
);

const Detail = ({ subagent }: { subagent: SubagentView }) => (
  <div className="flex h-screen items-end p-8">
    <SubagentComposerControl
      counts={subagentCounts([subagent])}
      defaultOpen
      defaultSelectedId={subagent.id}
      onOpen={fn()}
      onReturn={fn(() => Promise.resolve())}
      onStop={fn(() => Promise.resolve())}
      subagents={[subagent]}
    />
  </div>
);

export const MixedRoster: Story = { render: () => <Roster subagents={MIXED_ROSTER} /> };
export const OfflineRow: Story = { render: () => <Roster subagents={[remoteStates.offline]} /> };
export const StoppingRows: Story = {
  render: () => <Roster subagents={[remoteStates.stopping, remoteStates.stoppingOffline]} />,
};

/** Each state of a remote row, in the order of its life. */
export const Cards: Story = {
  render: () => (
    <div className="flex w-160 flex-col gap-2 p-8">
      {ALL_REMOTE_STATES.map(subagent => (
        <SubagentCard key={subagent.id} onOpen={fn()} subagent={subagent} />
      ))}
    </div>
  ),
};

export const DetailCleanReturn: Story = {
  render: () => <Detail subagent={remoteStates.clean} />,
};
export const DetailConflicts: Story = {
  render: () => <Detail subagent={remoteStates.conflicts} />,
};
export const DetailFailedReturn: Story = {
  render: () => <Detail subagent={remoteStates.failedReturn} />,
};
export const DetailLocalFiles: Story = { render: () => <Detail subagent={localWithFiles} /> };
