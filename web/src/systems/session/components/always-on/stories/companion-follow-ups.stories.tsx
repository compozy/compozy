import type { Meta, StoryObj } from "@storybook/react-vite";
import {
  companionFollowUpsFixture,
  companionWaitsFixture,
} from "../../../mocks/companion-follow-ups";
import { CompanionFollowUpsSection } from "../companion/always-on-companion-follow-ups";

const meta: Meta<typeof CompanionFollowUpsSection> = {
  title: "systems/session/components/CompanionFollowUps",
  component: CompanionFollowUpsSection,
  args: { followUps: companionFollowUpsFixture, readOnly: false },
  parameters: { layout: "centered" },
};
export default meta;
type Story = StoryObj<typeof meta>;

export const FailedSource: Story = {};
/** A message arrived for each wait and did not close it. The last wait has no answer. */
export const UnconfirmedAnswers: Story = {
  args: {
    followUps: {
      ...companionFollowUpsFixture,
      items: Object.values(companionWaitsFixture),
      due: [],
      pendingCount: 0,
    },
  },
};
export const NoSource: Story = {
  args: {
    followUps: {
      ...companionFollowUpsFixture,
      items: companionFollowUpsFixture.due,
      due: [],
      pendingCount: 0,
    },
  },
};
export const Off: Story = { args: { followUps: { ...companionFollowUpsFixture, enabled: false } } };
export const Empty: Story = {
  args: { followUps: { ...companionFollowUpsFixture, items: [], due: [], pendingCount: 0 } },
};
