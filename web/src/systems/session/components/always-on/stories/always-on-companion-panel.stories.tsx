import type { Meta, StoryObj } from "@storybook/react-vite";
import { companionPanelFixture, companionPanelState } from "../../../mocks/companion-panel";
import { AlwaysOnCompanionPanelView } from "../companion/always-on-companion-panel-view";

const meta: Meta<typeof AlwaysOnCompanionPanelView> = {
  title: "systems/session/components/AlwaysOnCompanionPanel",
  component: AlwaysOnCompanionPanelView,
  args: companionPanelFixture,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <div className="mx-auto h-dvh max-w-[390px]">
        <Story />
      </div>
    ),
  ],
};
export default meta;
type Story = StoryObj<typeof meta>;

export const AllGroups: Story = {};
export const ManyProposals: Story = { args: companionPanelState("many") };
export const UnconfirmedAnswers: Story = { args: companionPanelState("waits") };
export const IncompleteCheck: Story = { args: companionPanelState("incomplete") };
export const Partial: Story = { args: companionPanelState("partial") };
export const Offline: Story = { args: companionPanelState("offline") };
export const ScheduledWork: Story = { args: companionPanelState("scheduled") };
