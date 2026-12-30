import type { Meta, StoryObj } from "@storybook/react-vite";
import { companionUncertainFixture, uncertainMail } from "../../mocks/companion-uncertain";
import { UncertainActionDock, UncertainActionRow } from "../uncertain-action-row";

const meta = {
  title: "systems/session/components/UncertainAction",
  component: UncertainActionDock,
  args: { item: uncertainMail, model: companionUncertainFixture },
} satisfies Meta<typeof UncertainActionDock>;

export default meta;
type Story = StoryObj<typeof meta>;
export const Dock: Story = {};
export const NeedsYou: Story = { render: args => <UncertainActionRow {...args} /> };
export const Retry: Story = {
  args: { model: { ...companionUncertainFixture, failureId: uncertainMail.id } },
};
