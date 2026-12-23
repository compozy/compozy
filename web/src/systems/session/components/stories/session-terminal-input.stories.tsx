import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn } from "storybook/test";

import { SessionTerminalBlock } from "@/systems/terminal";

import {
  SESSION_TERMINAL_INPUT_STATES,
  TERMINAL_INPUT_NOW,
} from "../../mocks/session-terminal-input-fixtures";
import { SessionTerminalInputList } from "../session-terminal-input-list";

const meta: Meta<typeof SessionTerminalInputList> = {
  title: "systems/session/components/SessionTerminalInputList",
  component: SessionTerminalInputList,
  parameters: {
    docs: {
      description: {
        component:
          "Terminals of the session that wait for a person, above the composer. The answer goes to the program and is kept nowhere.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="flex max-w-3xl flex-col p-8 text-fg">
        <Story />
      </div>
    ),
  ],
  args: {
    items: SESSION_TERMINAL_INPUT_STATES.password,
    sessionId: "sess-atlas-migration",
    canAnswer: true,
    now: TERMINAL_INPUT_NOW,
    onAnswer: fn(),
    onRefuse: fn(),
    onLeave: fn(),
    onOpenTerminal: fn(),
    renderOutput: item => (
      <SessionTerminalBlock
        className="max-w-none"
        blockId={item.request.id}
        preview={"$ sudo softwareupdate --install --all\r\n[sudo] password for pedro:"}
        terminalId={item.request.terminal_id}
        title={item.program ?? item.request.terminal_id}
      />
    ),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The daemon found the prompt, so there is no countdown and the refusal stops the command. */
export const Password: Story = {
  play: async ({ canvas, userEvent, args }) => {
    const field = canvas.getByLabelText(/hidden input/iu);
    await userEvent.type(field, "hunter2{Enter}");
    await expect(args.onAnswer).toHaveBeenCalled();
    await expect(field).toHaveValue("");
  },
};

/** An agent asked: its reason, its deadline, and Decline. */
export const AgentRequest: Story = { args: { items: SESSION_TERMINAL_INPUT_STATES.agent } };

/** A plain question shows what the person types. */
export const Question: Story = { args: { items: SESSION_TERMINAL_INPUT_STATES.question } };

/** The daemon does not know the program. */
export const UnknownProgram: Story = { args: { items: SESSION_TERMINAL_INPUT_STATES.unnamed } };

export const Sending: Story = { args: { items: SESSION_TERMINAL_INPUT_STATES.sending } };

export const TwoRequests: Story = { args: { items: SESSION_TERMINAL_INPUT_STATES.two } };

/** Three or more fold behind the first one. */
export const ManyRequests: Story = { args: { items: SESSION_TERMINAL_INPUT_STATES.many } };

/** A wrong password: the first answer is confirmed while the program asks again. */
export const WrongPassword: Story = { args: { items: SESSION_TERMINAL_INPUT_STATES.retry } };

/** Every quiet last line. Each one leaves after two seconds. */
export const Ended: Story = { args: { items: SESSION_TERMINAL_INPUT_STATES.ended } };

/** A remote computer that does not let this client operate its terminals. */
export const ViewOnly: Story = { args: { canAnswer: false } };

/** The screen of the terminal, open inside the card. */
export const WithOutput: Story = {
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(canvas.getByRole("button", { name: "Show output" }));
    await expect(canvas.getByRole("button", { name: "Hide output" })).toBeVisible();
  },
};

export const Narrow: Story = {
  decorators: [
    Story => (
      <div className="w-72">
        <Story />
      </div>
    ),
  ],
};
