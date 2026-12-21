import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, HttpResponse } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { settingsGeneralSectionFixture } from "@/systems/settings/mocks";

import { appRouteParameters } from "@/storybook/route-story-meta";
import { StorybookRouteCanvas, StorybookWorkspaceSetup } from "@/storybook/route-story";

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/settings/routes/SettingsTerminal",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Live terminal appearance, process, retention, recording, and capacity settings.",
      },
    },
  },
};

export default meta;

type Story = StoryObj<typeof meta>;

/** Terminal settings with the current cursor, scrollback, and contrast values. */
export const Default: Story = {
  args: {},
  parameters: appRouteParameters("/settings/terminal"),
  render: () => <StorybookWorkspaceSetup />,
};

/** Loading state: the shell, retention and recording groups hold their place. */
export const Loading: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/terminal"),
    ...storybookMswParameters({
      settings: [
        compozyApiMock.get("/api/settings/general", async () => {
          await delay("infinite");
          return HttpResponse.json(settingsGeneralSectionFixture);
        }),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};
