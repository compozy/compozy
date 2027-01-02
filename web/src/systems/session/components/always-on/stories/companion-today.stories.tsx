import type { Meta, StoryObj } from "@storybook/react-vite";

import {
  companionTodayFixture,
  incompleteDayCardFixture,
  quietDayCardFixture,
} from "../../../mocks/companion-day-card";
import { CompanionTodaySection } from "../companion/companion-today";

const meta: Meta<typeof CompanionTodaySection> = {
  title: "systems/session/components/CompanionToday",
  component: CompanionTodaySection,
  args: { today: companionTodayFixture },
  parameters: { layout: "centered" },
};
export default meta;
type Story = StoryObj<typeof meta>;

export const NewItem: Story = {};
/** The last check missed a source, so the items of the check before stay. */
export const Incomplete: Story = {
  args: { today: { ...companionTodayFixture, card: incompleteDayCardFixture } },
};
export const Quiet: Story = {
  args: { today: { ...companionTodayFixture, card: quietDayCardFixture } },
};
export const Empty: Story = { args: { today: { ...companionTodayFixture, card: null } } };
export const Loading: Story = {
  args: { today: { ...companionTodayFixture, card: null, loading: true } },
};
export const Unavailable: Story = {
  args: { today: { ...companionTodayFixture, card: null, failed: true } },
};
