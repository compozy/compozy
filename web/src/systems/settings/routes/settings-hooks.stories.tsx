import { projectApprovalHandlers } from "../mocks/project-declarations";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, HttpResponse } from "msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { storybookMswParameters } from "@/storybook/msw";
import {
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
  appRouteParameters,
} from "@/storybook/route-story-meta";
import { settingsHooksExtensionsSectionFixture } from "@/systems/settings/mocks";

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/settings/routes/SettingsHooks",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component: "Hook declarations on the dedicated Hooks route, including retired task hooks.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  parameters: appRouteParameters("/settings/hooks"),
  render: () => <StorybookWorkspaceSetup />,
};

export const WithRetiredHooks: Story = {
  parameters: {
    ...appRouteParameters("/settings/hooks"),
    ...storybookMswParameters({
      settings: [
        compozyApiMock.get("/api/hooks/catalog", () =>
          HttpResponse.json({
            hooks: [
              {
                name: "block-weekend-deploys",
                event: "task.run.pre_claim",
                mode: "sync",
                source: "config",
                order: 0,
                priority: 100,
                required: true,
                matcher: {},
                retired: true,
                retirement_replacement: "loop.execution.pre_claim",
              },
              {
                name: "notify-on-finish",
                event: "task.run.completed",
                mode: "async",
                source: "config",
                order: 0,
                priority: 100,
                required: false,
                matcher: {},
                retired: true,
                retirement_replacement: "loop.execution.completed",
              },
              {
                name: "legacy-blocked-alert",
                event: "task.blocked",
                mode: "async",
                source: "config",
                order: 0,
                priority: 100,
                required: false,
                matcher: {},
                retired: true,
              },
            ],
          })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const Loading: Story = {
  parameters: {
    ...appRouteParameters("/settings/hooks"),
    ...storybookMswParameters({
      settings: [
        compozyApiMock.get("/api/settings/hooks-extensions", async () => {
          await delay("infinite");
          return HttpResponse.json(settingsHooksExtensionsSectionFixture);
        }),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const WaitingForApproval: Story = {
  parameters: {
    ...appRouteParameters("/settings/hooks"),
    ...storybookMswParameters({ settings: projectApprovalHandlers("review") }),
  },
  render: () => <StorybookWorkspaceSetup />,
};
