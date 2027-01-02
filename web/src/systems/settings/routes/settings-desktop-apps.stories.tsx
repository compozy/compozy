import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, http, HttpResponse } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import {
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
  appRouteParameters,
} from "@/storybook/route-story-meta";
import {
  nativeAppActivityFixture,
  nativeAppStatusFixture,
  stoppedNativeAppRunFixture,
} from "@/systems/native-apps/mocks";
import type { NativeAppStatus } from "@/systems/native-apps";
import { settingsGeneralSectionFixture } from "@/systems/settings/mocks/fixtures";

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/settings/routes/SettingsDesktopApps",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Settings → Desktop apps route stories rendered through the real app shell. Storybook is a browser, so the page asks for the desktop app in each state where agents cannot use apps.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

function enabledWith(status: Partial<NativeAppStatus>): Story {
  return {
    args: {},
    parameters: {
      ...appRouteParameters("/settings/desktop-apps"),
      ...storybookMswParameters({
        settings: [
          http.get("/api/settings/general", () =>
            HttpResponse.json({
              ...settingsGeneralSectionFixture,
              config: { ...settingsGeneralSectionFixture.config, native_apps_enabled: true },
            })
          ),
          http.get("/api/native-apps/status", () =>
            HttpResponse.json({ status: { ...nativeAppStatusFixture, ...status } })
          ),
        ],
      }),
    },
    render: () => <StorybookWorkspaceSetup />,
  };
}

export const Default: Story = {
  args: {},
  parameters: appRouteParameters("/settings/desktop-apps"),
  render: () => <StorybookWorkspaceSetup />,
};

export const Enabled: Story = enabledWith({});

export const PermissionMissing: Story = enabledWith({
  state: "permission_missing",
  permissions: [
    { name: "accessibility", granted: true },
    { name: "screen_recording", granted: false },
    { name: "input_monitoring", granted: true },
  ],
});

export const DriverStopped: Story = enabledWith({
  state: "driver_stopped",
  permissions: [],
  apps: [],
});

export const RemoteSession: Story = enabledWith({
  platform: "windows",
  state: "remote_session",
  permissions: undefined,
  apps: [],
});

export const LinuxSessionUnsupported: Story = enabledWith({
  platform: "linux",
  state: "unsupported_platform",
  permissions: undefined,
  apps: [],
});

export const InUse: Story = enabledWith({ active: nativeAppActivityFixture });

export const Waiting: Story = enabledWith({
  active: { ...nativeAppActivityFixture, waiting: true },
});

export const Stopped: Story = enabledWith({ stopped: [stoppedNativeAppRunFixture] });

export const Empty: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/desktop-apps"),
    ...storybookMswParameters({
      settings: [http.get("/api/native-apps/grants", () => HttpResponse.json({ grants: [] }))],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const Loading: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/desktop-apps"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/native-apps/grants", async () => {
          await delay("infinite");
          return HttpResponse.json({ grants: [] });
        }),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

export const Error: Story = {
  args: {},
  parameters: {
    ...appRouteParameters("/settings/desktop-apps"),
    ...storybookMswParameters({
      settings: [
        http.get("/api/native-apps/grants", () =>
          HttpResponse.json({ error: { code: "native_apps_unavailable" } }, { status: 503 })
        ),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};
