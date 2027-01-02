import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, http, HttpResponse } from "msw";
import { userEvent, within } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import {
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
  appRouteParameters,
} from "@/storybook/route-story-meta";
import { accountStatusStoryFixture } from "@/systems/account/mocks/handlers";
import { DEFAULT_COMPUTERS_LIST, DEFAULT_REMOTE_STATUS } from "@/systems/computers/mocks/handlers";
import { REMOTE_LINK_ACTIVATION_FIXTURE } from "@/systems/computers/mocks/remote-link-activation";

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/settings/routes/SettingsComputers",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Settings → Computers route stories rendered through the real app shell, including the retired /settings/gateway redirect, empty list, loading, and error states.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  args: {},
  parameters: appRouteParameters("/settings/computers"),
  render: () => <StorybookWorkspaceSetup />,
};

export const RetiredGatewayRedirect: Story = {
  args: {},
  parameters: appRouteParameters("/settings/gateway"),
  render: () => <StorybookWorkspaceSetup />,
};

export const Empty: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/computers"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/computers", () =>
          HttpResponse.json({
            local: {
              run_agents: true,
              load_balancing: false,
              distribute_subagents: false,
              load_balancing_weight: 50,
            },
            computers: [],
          })
        ),
        http.get("/api/computers/available", () => HttpResponse.json({ computers: [] })),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const Loading: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/computers"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/computers", async () => {
          await delay("infinite");
          return HttpResponse.json(DEFAULT_COMPUTERS_LIST);
        }),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const Error: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/computers"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/computers", () =>
          HttpResponse.json({ error: "Failed to load computers" }, { status: 500 })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const RemoteLinkActivation: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/computers"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/account", () =>
          HttpResponse.json({
            ...accountStatusStoryFixture,
            state: "signed_out",
            signed_in: false,
            source: null,
            email: "",
            device: null,
            installation_linked: false,
          })
        ),
        http.get("/api/remote", () =>
          HttpResponse.json({
            ...DEFAULT_REMOTE_STATUS,
            computer_id: "",
            enabled: false,
            control_link: "disconnected",
            entitlement: null,
          })
        ),
        http.post("/api/remote/link", () =>
          HttpResponse.json({
            attempt_id: "att_story_link",
            verification_uri: REMOTE_LINK_ACTIVATION_FIXTURE.url,
            user_code: REMOTE_LINK_ACTIVATION_FIXTURE.code,
            expires_at: new Date(Date.now() + 10 * 60_000).toISOString(),
          })
        ),
        http.get(
          "/api/account/sign-in/events",
          () =>
            new HttpResponse(new ReadableStream(), {
              headers: { "Content-Type": "text/event-stream" },
            })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
  play: async ({ canvasElement }) => {
    await userEvent.click(
      await within(canvasElement).findByRole("switch", { name: "Remote access" })
    );
  },
};

export const CloudUnavailable: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/computers"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/computers/available", () =>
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
