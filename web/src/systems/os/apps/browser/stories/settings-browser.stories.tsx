import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import {
  appRouteParameters,
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
} from "@/storybook/route-story-meta";
import { settingsGeneralSectionFixture } from "@/systems/settings/mocks";

const meta = {
  title: "systems/settings/routes/SettingsBrowser",
  component: StorybookRouteCanvas,
  parameters: {
    ...appRouteParameters("/settings/browser"),
    ...storybookMswParameters({
      browser: [
        compozyApiMock.get("/api/browser-profiles", () =>
          HttpResponse.json({
            profiles: [{ id: "default", kind: "persistent", name: "Default", cookie_count: 0 }],
          })
        ),
        compozyApiMock.get("/api/browser-vault-policies", () =>
          HttpResponse.json({ policies: [] })
        ),
      ],
      settings: [
        compozyApiMock.get("/api/settings/general", () =>
          HttpResponse.json({
            ...settingsGeneralSectionFixture,
            config: {
              ...settingsGeneralSectionFixture.config,
              browser: {
                default_runtime: "auto",
                link_target: "app",
                terminal_open: false,
                search_engine: "duckduckgo",
                custom_search_url: "",
                default_viewport: "fill",
                default_zoom: 1,
                default_appearance: "system",
                journal_retention_days: 30,
                cookie_import_enabled: false,
                idle_tab_timeout: "30m0s",
                finished_tab_timeout: "2m0s",
                human_control_timeout: "30s",
                remote: { enabled: true, max_fps: 15, max_quality: 60, max_width: 1440 },
              },
            },
          })
        ),
      ],
    }),
  },
} satisfies Meta<typeof StorybookRouteCanvas>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => <StorybookWorkspaceSetup />,
};
