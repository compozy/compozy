import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import type { AgentMove } from "@/systems/agent/companion-view";

import { agentMoveRow } from "../../lib/agent-move-copy";
import {
  AGENT_MOVE_COPYING,
  AGENT_MOVE_DONE,
  AGENT_MOVE_ELSEWHERE,
  AGENT_MOVE_LOST,
  AGENT_MOVE_NAME,
  AGENT_MOVE_NO_ANSWER,
  AGENT_MOVE_PREPARED,
  agentMoveFixture,
} from "../../mocks/agent-move-fixtures";
import {
  AgentMoveElsewhereView,
  AgentMoveRestoreView,
  AgentMoveUnfinishedView,
} from "../agent-move/agent-move-restore-view";
import { AgentMoveRowView } from "../agent-move/agent-move-row-view";

function MoveRow({ move }: { move: AgentMove }) {
  const row = agentMoveRow(move, AGENT_MOVE_NAME, useLocale());
  return row ? <AgentMoveRowView onAction={fn()} row={row} /> : null;
}

const meta: Meta<typeof MoveRow> = {
  title: "systems/session/components/AgentMoveRowView",
  component: MoveRow,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The row that takes the place of the composer while a move holds the agent and after the agent left, with the dialogs of Restore here.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Moving: Story = { args: { move: AGENT_MOVE_COPYING } };
export const NoAnswer: Story = { args: { move: AGENT_MOVE_NO_ANSWER } };
export const Moved: Story = { args: { move: AGENT_MOVE_DONE } };

/** The other computer left the account, so this copy can come back. */
export const TargetLeftAccount: Story = { args: { move: AGENT_MOVE_LOST } };

/** The copy waits for the confirmation of the source. */
export const Arriving: Story = {
  args: { move: agentMoveFixture({ role: "target", phase: "arriving" }) },
};

/** The source left the account before its confirmation. */
export const Prepared: Story = { args: { move: AGENT_MOVE_PREPARED } };
export const MovedAgain: Story = { args: { move: AGENT_MOVE_ELSEWHERE } };

export const RestoreOnSource: Story = {
  args: { move: AGENT_MOVE_LOST },
  render: ({ move }) => (
    <AgentMoveRestoreView agent={AGENT_MOVE_NAME} move={move} onClose={fn()} onRestore={fn()} />
  ),
};

export const RestoreOnTarget: Story = {
  ...RestoreOnSource,
  args: { move: AGENT_MOVE_PREPARED },
};

export const RestoreRefusedMovedAgain: Story = {
  args: { move: AGENT_MOVE_ELSEWHERE },
  render: () => (
    <AgentMoveElsewhereView agent={AGENT_MOVE_NAME} onClose={fn()} onOpen={fn()} place="studio" />
  ),
};

export const RestoreRefusedUnfinished: Story = {
  args: { move: AGENT_MOVE_PREPARED },
  render: () => <AgentMoveUnfinishedView agent={AGENT_MOVE_NAME} onClose={fn()} />,
};
