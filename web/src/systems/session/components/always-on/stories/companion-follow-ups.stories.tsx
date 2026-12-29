import type { Meta, StoryObj } from "@storybook/react-vite";
import { companionFollowUpsFixture } from "../../../mocks/companion-follow-ups";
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
