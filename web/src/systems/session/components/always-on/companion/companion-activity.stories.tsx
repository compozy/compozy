import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { companionActivityFixture } from "../../../mocks/companion-activity";
import { CompanionActivitySection } from "./always-on-companion-sections";
import type { CompanionActivity } from "../../../lib/companion-activity";

function InteractiveActivity({ activity }: { activity: CompanionActivity }) {
  const [subjects, setSubjects] = useState(activity.subjects);
  return (
    <CompanionActivitySection
      checkIns={[]}
      activity={{
        ...activity,
        subjects,
        setRule: (subject, enabled) =>
          setSubjects(current =>
            enabled ? [...current, subject] : current.filter(value => value !== subject)
          ),
      }}
    />
  );
}
const meta = {
  title: "systems/session/components/CompanionActivity",
  component: InteractiveActivity,
  args: { activity: companionActivityFixture },
  decorators: [
    Story => (
      <div className="w-80 bg-background">
        <Story />
      </div>
    ),
  ],
} satisfies Meta<typeof InteractiveActivity>;
export default meta;
type Story = StoryObj<typeof meta>;
export const Recent: Story = {};
export const FullAccess: Story = {
  args: { activity: { ...companionActivityFixture, fullAccess: true } },
};
export const Reviewing: Story = {
  args: { activity: { ...companionActivityFixture, reviewing: true, decisions: [] } },
};
