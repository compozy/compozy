import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, http, HttpResponse } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import {
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
  appRouteParameters,
} from "@/storybook/route-story-meta";
import { accountStatusStoryFixture } from "@/systems/account/mocks/handlers";

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/settings/routes/SettingsAccount",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Settings → Account route stories rendered through the real app shell, covering Pro, Free, signed-out, loading, and error states.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {},
  parameters: appRouteParameters("/settings/account"),
  render: () => <StorybookWorkspaceSetup />,
};

export const FreePlan: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/account"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/account", () =>
          HttpResponse.json({
            ...accountStatusStoryFixture,
            plan: "free",
            remote_computers_limit: 1,
            cloud_routes_limit: 0,
            subscription: null,
          })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const Loading: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/account"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/account", async () => {
          await delay("infinite");
          return HttpResponse.json(accountStatusStoryFixture);
        }),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const Error: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/account"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/account", () =>
          HttpResponse.json({ error: "Failed to load account" }, { status: 500 })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

/** The account is read and its device list is not: the section holds the place of a row. */
export const DevicesLoading: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/account"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/account/devices", async () => {
          await delay("infinite");
          return HttpResponse.json({ devices: [] });
        }),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

/** The device read fails while Compozy Cloud answers, so the section offers its own retry. */
export const DevicesError: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/account"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/account/devices", () =>
          HttpResponse.json({ error: "Failed to load devices" }, { status: 500 })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const CloudUnavailable: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/account"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/account/devices", () =>
          HttpResponse.json(
            { code: "account_cloud_unreachable", error: "Can't reach Compozy Cloud." },
            { status: 503 }
          )
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};
