import type { Meta, StoryObj } from "@storybook/react-vite";

import {
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
  appRouteParameters,
} from "@/storybook/route-story-meta";

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/session/routes/Sessions",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Empty session tab: a real /sessions route that keeps the session window and sidebar with nothing selected.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {},
  parameters: appRouteParameters("/sessions"),
  render: () => <StorybookWorkspaceSetup />,
};

export const LegacyTasksRedirect: Story = {
  args: {},
  parameters: appRouteParameters("/tasks"),
  render: () => <StorybookWorkspaceSetup />,
};

export const LegacyTaskSubpathRedirect: Story = {
  args: {},
  parameters: appRouteParameters("/tasks/task-1"),
  render: () => <StorybookWorkspaceSetup />,
};
