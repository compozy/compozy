import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn, userEvent, within } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import type { ScheduledRestart } from "@/systems/settings";
import {
  restartHandlers,
  restartImpactManyFixture,
  scheduledRestartFixture,
  scheduledUpdateFixture,
} from "@/systems/settings/mocks";

import { MenubarFixture, WORKSPACES } from "./_menubar-fixture";

const meta = {
  title: "systems/os/components/MenubarRestartWait",
  component: MenubarFixture,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof MenubarFixture>;

export default meta;
type Story = StoryObj<typeof meta>;

function restartWaitStory(schedule: ScheduledRestart, version?: string): Story {
  return {
    parameters: storybookMswParameters({ settings: restartHandlers({ schedule }) }),
    render: () => (
      <MenubarFixture
        update={{ state: "available", onUpdate: fn(), ...(version && { version }) }}
      />
    ),
  };
}

const openRestartWait: Story["play"] = async ({ canvasElement }) => {
  await userEvent.click(await within(canvasElement).findByTestId("os-menubar-restart-wait"));
};

/** An update waits until CompozyOS is idle. The wait replaces the offer. */
export const RestartWait: Story = restartWaitStory(scheduledUpdateFixture, "0.5.1");

/** A plain restart waits. */
export const RestartWaitPlain: Story = restartWaitStory(scheduledRestartFixture);

/** What the update waits for, with a link to each session. */
export const RestartWaitDetails: Story = {
  ...restartWaitStory(scheduledUpdateFixture, "0.5.1"),
  play: openRestartWait,
};

/** A person types in a terminal, so the restart waits a little longer. */
export const RestartWaitTyping: Story = {
  ...restartWaitStory(
    {
      ...scheduledUpdateFixture,
      waits_for: [
        {
          reason: "terminal_typing",
          label: "zsh",
          workspace_id: WORKSPACES[0].id,
          workspace_name: WORKSPACES[0].name,
        },
      ],
    },
    "0.5.1"
  ),
  play: openRestartWait,
};

/** Thirteen waits: five show first. */
export const RestartWaitMany: Story = {
  ...restartWaitStory(
    { ...scheduledUpdateFixture, waits_for: restartImpactManyFixture.waits_for },
    "0.5.1"
  ),
  play: openRestartWait,
};
