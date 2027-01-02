import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import {
  AGENT_MOVE_BLOCKED,
  AGENT_MOVE_COPYING,
  AGENT_MOVE_DEFINITION,
  AGENT_MOVE_DONE,
  AGENT_MOVE_FAILED,
  AGENT_MOVE_MAIN,
  AGENT_MOVE_NAME,
  AGENT_MOVE_NO_ANSWER,
  AGENT_MOVE_PLAN,
  AGENT_MOVE_STARTING,
} from "../../mocks/agent-move-fixtures";
import {
  MOVE_MACBOOK,
  MOVE_TARGET_DEVBOX,
  MOVE_TARGET_OFFLINE,
  MOVE_TARGET_STUDIO,
} from "../../mocks/session-move-fixtures";
import { AgentMoveDialogView } from "../agent-move/agent-move-dialog-view";

const meta: Meta<typeof AgentMoveDialogView> = {
  title: "systems/session/components/AgentMoveDialogView",
  component: AgentMoveDialogView,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The move of an always-on agent to another computer: the plan in four groups, the steps while the daemon moves it, and the two ends.",
      },
    },
  },
  args: {
    agent: AGENT_MOVE_NAME,
    mainSessionId: AGENT_MOVE_MAIN,
    source: MOVE_MACBOOK,
    target: MOVE_TARGET_DEVBOX,
    targets: [MOVE_TARGET_DEVBOX, MOVE_TARGET_STUDIO, MOVE_TARGET_OFFLINE],
    plan: AGENT_MOVE_PLAN,
    move: null,
    onSelect: fn(),
    onMove: fn(),
    onCheckAgain: fn(),
    onCancelMove: fn(),
    onOpenThere: fn(),
    onOpenBlocker: fn(),
    onClose: fn(),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Nothing blocks the move. */
export const Plan: Story = {};

export const PlanLoading: Story = { args: { plan: null, planLoading: true } };

/** Each row opens the place that ends its work. */
export const Blocked: Story = { args: { plan: AGENT_MOVE_BLOCKED } };

/** The other computer has an agent with the same name and different files. */
export const DefinitionDiffers: Story = { args: { plan: AGENT_MOVE_DEFINITION } };

/** The move can still be canceled. */
export const Copying: Story = { args: { move: AGENT_MOVE_COPYING } };

/** The move is confirmed, so only the other computer can finish it. */
export const Starting: Story = { args: { move: AGENT_MOVE_STARTING } };

export const NoAnswer: Story = { args: { move: AGENT_MOVE_NO_ANSWER } };

/** The agent works here again. */
export const Failed: Story = { args: { move: AGENT_MOVE_FAILED, lastStep: 1 } };

export const Moved: Story = { args: { move: AGENT_MOVE_DONE } };
