import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";

import type { SessionQuotaWait } from "../../lib/session-quota-wait";
import { SessionQuotaWaitNotice } from "../session-quota-wait-notice";

const MINUTE = 60_000;
const at = (minutes: number) => new Date(Date.now() + minutes * MINUTE).toISOString();

const wait = (overrides: Partial<SessionQuotaWait> = {}): SessionQuotaWait => ({
  provider: "codex",
  since: at(-5),
  until: at(41),
  attempt: 1,
  state: "waiting",
  message_waiting: false,
  ...overrides,
});

const meta: Meta<typeof SessionQuotaWaitNotice> = {
  title: "systems/session/components/SessionQuotaWaitNotice",
  component: SessionQuotaWaitNotice,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Notice in the session window while the provider has no quota. It takes the place of the error of the refused turn, says when the session continues, and offers the ways out of the wait.",
      },
    },
  },
  args: {
    accounts: { provider: "Codex", count: 3 },
    onCancel: fn(),
    onContinueWithAgent: fn(),
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="w-full max-w-3xl">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The provider said when the first account returns. */
export const KnownTime: Story = { args: { wait: wait() } };

/** The provider gave no time, so the notice does not guess one. */
export const UnknownTime: Story = { args: { wait: wait({ until: undefined }) } };

/** The operator sent a message during the wait. It runs when an account returns. */
export const MessageWaits: Story = { args: { wait: wait({ message_waiting: true }) } };

/** The operator turned off automatic resume, so nothing waits. */
export const ResumeOff: Story = { args: { wait: wait({ state: "resume_off", attempt: 0 }) } };

/** Automatic resume went off during the wait, and the daemon keeps the operator's message. */
export const ResumeOffMessageWaits: Story = {
  args: { wait: wait({ state: "resume_off", message_waiting: true }) },
};

/** Quota returned and the session starts its next turn. */
export const Continuing: Story = {
  args: { wait: wait({ state: "continuing", until: undefined }) },
};

/** The provider refused each attempt, so the session stopped the automatic attempts. */
export const AttemptsEnded: Story = {
  args: { wait: wait({ state: "attempts_ended", attempt: 5, until: undefined }) },
};

/** The request to stop the wait is on the wire. */
export const Canceling: Story = { args: { wait: wait(), isCanceling: true } };

/** The agent has no reserve model, so the notice opens the place to add one. */
export const WithoutReserveModel: Story = { args: { wait: wait(), onAddReserveModel: fn() } };

/** Each model of the list is at its limit. */
export const AllModelsLimited: Story = {
  args: { wait: wait({ all_limited: true, next_selection_at: at(95) }) },
};
