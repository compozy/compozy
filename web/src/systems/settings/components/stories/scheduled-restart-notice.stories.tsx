import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { StorySurface } from "@/storybook/story-layout";

import {
  restartHandlers,
  scheduledRestartFixture,
  scheduledUpdateFixture,
  settingsUpdateBothAvailableFixture,
} from "../../mocks";
import type { ScheduledRestart } from "../../types";
import { ScheduledRestartNoticeHost } from "../scheduled-restart-notice-host";

function withSchedule(schedule: ScheduledRestart) {
  return storybookMswParameters({
    settings: [
      ...restartHandlers({ schedule }),
      compozyApiMock.get("/api/settings/update", () =>
        HttpResponse.json(settingsUpdateBothAvailableFixture)
      ),
    ],
  });
}

const meta = {
  title: "systems/settings/components/ScheduledRestartNotice",
  component: ScheduledRestartNoticeHost,
  parameters: {
    layout: "fullscreen",
    ...withSchedule({ ...scheduledUpdateFixture, state: "asking" }),
  },
  render: () => (
    <StorySurface>
      <div className="overflow-hidden rounded-lg border border-line">
        <ScheduledRestartNoticeHost />
      </div>
    </StorySurface>
  ),
} satisfies Meta<typeof ScheduledRestartNoticeHost>;

export default meta;
type Story = StoryObj<typeof meta>;

/** Prototype state `asking`. */
export const Asking: Story = {};

/** The same question for a plain restart. */
export const AskingRestart: Story = {
  parameters: withSchedule({ ...scheduledRestartFixture, state: "asking" }),
};

/** Prototype state `applying`. */
export const Applying: Story = {
  parameters: withSchedule({ ...scheduledUpdateFixture, state: "applying" }),
};

/** Prototype state `failed`. */
export const Failed: Story = {
  parameters: withSchedule({
    ...scheduledUpdateFixture,
    state: "failed",
    failure: "preflight_failed",
  }),
};

/** Prototype state `canceled-elsewhere`. */
export const CanceledElsewhere: Story = {
  parameters: withSchedule({ ...scheduledUpdateFixture, state: "canceled" }),
};
