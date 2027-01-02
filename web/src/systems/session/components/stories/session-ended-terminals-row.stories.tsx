import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";
import { TERMINAL_FIXTURE_SESSION } from "@/systems/terminal/mocks/terminal-fixtures";
import { projectTerminals } from "@/systems/terminal/parts";

import { sessionEndedTerminals } from "../../lib/session-ended-terminals";
import { SESSION_TERMINAL_STATES } from "../../mocks/session-terminal-fixtures";
import { SessionEndedTerminalsRow } from "../session-ended-terminals-row";

function ended(state: "restarted" | "restarted_many") {
  const { terminals, requests } = SESSION_TERMINAL_STATES[state];
  return sessionEndedTerminals(projectTerminals(terminals, requests), TERMINAL_FIXTURE_SESSION);
}
const [COMMAND, SHELL] = ended("restarted");

/** The row at the end of a conversation whose terminals a restart ended. */
const meta = {
  title: "systems/session/components/SessionEndedTerminalsRow",
  component: SessionEndedTerminalsRow,
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="w-full max-w-3xl">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
  args: {
    terminals: [COMMAND!],
    agentKnows: false,
    onOpen: fn(),
    onRunAgain: fn(),
    onShowAll: fn(),
  },
} satisfies Meta<typeof SessionEndedTerminalsRow>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Command: Story = {};

export const StartingAgain: Story = { args: { starting: true } };

/** The command had a secret in it, or the conversation only reads. */
export const OutputOnly: Story = { args: { onRunAgain: undefined } };

/** The agent worked after the restart, so it has the note. */
export const AgentKnows: Story = { args: { agentKnows: true } };

export const Shell: Story = { args: { terminals: [SHELL!] } };

/** Several terminals share one row. Their own actions are in the list. */
export const Several: Story = { args: { terminals: ended("restarted") } };

export const SeveralRestarts: Story = { args: { terminals: ended("restarted_many") } };
