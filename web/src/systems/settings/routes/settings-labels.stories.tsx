import type { Meta, StoryObj } from "@storybook/react-vite";
import { http, HttpResponse } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import { appRouteParameters } from "@/storybook/route-story-meta";
import { StorybookRouteCanvas, StorybookWorkspaceSetup } from "@/storybook/route-story";

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/settings/routes/SettingsLabels",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Settings → Labels. Dedicated catalog manager for session label groups and standalone labels.",
      },
    },
  },
};

export default meta;

type Story = StoryObj<typeof StorybookRouteCanvas>;

export const Default: Story = {
  parameters: {
    ...appRouteParameters("/settings/labels"),
    ...storybookMswParameters({
      session: [
        http.get("*/api/session-labels", () =>
          HttpResponse.json({
            revision: "c3",
            groups: [
              {
                id: "sg-priority",
                name: "Priority",
                name_key: "priority",
                mode: "single",
                position: 0,
              },
              { id: "sg-area", name: "Area", name_key: "area", mode: "multiple", position: 1 },
            ],
            labels: [
              {
                id: "sl-urgent",
                name: "Urgent",
                name_key: "urgent",
                color: "#EF4444",
                group_id: "sg-priority",
                position: 0,
                archived: false,
              },
              {
                id: "sl-high",
                name: "High",
                name_key: "high",
                color: "#F97316",
                group_id: "sg-priority",
                position: 1,
                archived: false,
              },
              {
                id: "sl-web",
                name: "Web",
                name_key: "web",
                color: "#3B82F6",
                group_id: "sg-area",
                position: 0,
                archived: false,
              },
              {
                id: "sl-release",
                name: "Release",
                name_key: "release",
                color: "#22C55E",
                group_id: null,
                position: 0,
                archived: false,
              },
            ],
          })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const Empty: Story = {
  parameters: {
    ...appRouteParameters("/settings/labels"),
    ...storybookMswParameters({
      session: [
        http.get("*/api/session-labels", () =>
          HttpResponse.json({ revision: "c0", groups: [], labels: [] })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};
