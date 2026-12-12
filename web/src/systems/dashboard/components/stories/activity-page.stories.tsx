import type { Meta, StoryObj } from "@storybook/react-vite";

import { AgentAvatar } from "@compozy/ui";

import { PROFILE_SPRITE_URL } from "@/systems/profiles/lib/profile-identity";

import { deriveActivityModel } from "../../lib/activity-view";
import {
  ACTIVITY_NOW,
  activityEntriesFixture,
  activityRollupFixture,
} from "../../mocks/activity-fixtures";
import { ActivityPageView } from "../activity/activity-page-view";

const rollup = activityRollupFixture(false);
const model = deriveActivityModel(
  "all",
  rollup.rollups,
  activityEntriesFixture(false).map(entry =>
    entry.id === "1"
      ? {
          ...entry,
          resource:
            "bun test web/src/systems/automation/components/automation-detail/__tests__/automation-rule-does.test.tsx",
          initiator_id: "automation_nightly_workspace_review_for_all_active_projects",
        }
      : entry
  ),
  new Date(rollup.until),
  new Date(ACTIVITY_NOW)
);

const meta = {
  title: "systems/dashboard/components/ActivityPage",
  component: ActivityPageView,
  parameters: { layout: "fullscreen" },
  args: {
    filter: "all",
    model,
    rows: model.rows,
    truncated: false,
    workspaceName: "compozy",
    agentMark: (name, size) => ({
      label: name,
      avatar: (
        <AgentAvatar
          appearance={{ avatar: "generated", seed: name }}
          label={name}
          quietIdle
          size={size}
          spriteUrl={PROFILE_SPRITE_URL}
        />
      ),
    }),
  },
} satisfies Meta<typeof ActivityPageView>;

export default meta;
type Story = StoryObj<typeof meta>;

export const LongDetails: Story = {};
export const NoMatches: Story = { args: { rows: [] } };
