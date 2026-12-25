import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import {
  appRouteParameters,
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
} from "@/storybook/route-story-meta";
import {
  importedLoginStatusFixture,
  LOGIN_BROWSERS,
  loginStatusFixture,
} from "@/systems/browser/mocks/browser-login-import";
import { settingsGeneralSectionFixture } from "@/systems/settings/mocks";

function settings(logins = loginStatusFixture()) {
  return storybookMswParameters({
    browser: [
      compozyApiMock.get("/api/browser-profiles", () =>
        HttpResponse.json({
          profiles: [{ id: "default", kind: "persistent", name: "Default", cookie_count: 0 }],
        })
      ),
      compozyApiMock.get("/api/browser-vault-policies", () => HttpResponse.json({ policies: [] })),
      compozyApiMock.get("/api/browser/logins", () => HttpResponse.json(logins)),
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
              cookie_import_enabled: logins.enabled,
              idle_tab_timeout: "30m0s",
              finished_tab_timeout: "2m0s",
              human_control_timeout: "30s",
              remote: { enabled: true, max_fps: 15, max_quality: 60, max_width: 1440 },
            },
          },
        })
      ),
    ],
  });
}

const meta = {
  title: "systems/settings/routes/SettingsBrowser",
  component: StorybookRouteCanvas,
  parameters: { ...appRouteParameters("/settings/browser"), ...settings() },
  render: () => <StorybookWorkspaceSetup />,
} satisfies Meta<typeof StorybookRouteCanvas>;

export default meta;
type Story = StoryObj<typeof meta>;

type PausedReason = NonNullable<ReturnType<typeof loginStatusFixture>["paused_reason"]>;

function paused(paused_reason: PausedReason, needs_macos_prompt = false): Story {
  const status = importedLoginStatusFixture({ state: "paused", paused_reason, needs_macos_prompt });
  return { parameters: settings(status) };
}

/** No import exists. */
export const Default: Story = {};

export const LoginsOff: Story = { parameters: settings(loginStatusFixture({ enabled: false })) };

export const LoginsUnsupported: Story = {
  parameters: settings(
    loginStatusFixture({ supported: false, unsupported_reason: "browser_unsupported_platform" })
  ),
};

export const LoginsUnprotected: Story = {
  parameters: settings(
    loginStatusFixture({ supported: false, unsupported_reason: "browser_login_import_unprotected" })
  ),
};

export const LoginsImporting: Story = {
  parameters: settings(importedLoginStatusFixture({ state: "importing" })),
};

/** The sync is off. */
export const LoginsImported: Story = {
  parameters: settings(importedLoginStatusFixture({ state: "imported", keep_in_sync: false })),
};

export const LoginsActive: Story = { parameters: settings(importedLoginStatusFixture()) };

export const LoginsActiveDia: Story = {
  parameters: settings(importedLoginStatusFixture({ source: "dia", sources: LOGIN_BROWSERS })),
};

/** The macOS notice stays before **Allow sync**. */
export const LoginsPausedKeyAccess: Story = paused("key_access", true);

export const LoginsPausedKeyLocked: Story = paused("key_locked");

/** The import took all sites, so a new one takes all sites again. */
export const LoginsPausedKeyLost: Story = paused("key_lost", true);

export const LoginsPausedProtectionMissing: Story = paused("protection_missing");

export const LoginsPausedSourceMissing: Story = paused("source_missing");

export const LoginsPausedFormatUnknown: Story = paused("format_unknown");

export const LoginsPausedFileAccess: Story = paused("file_access");

/** Information, not an error: these browsers get the logins before their next page. */
export const LoginsWaiting: Story = {
  parameters: settings(
    importedLoginStatusFixture({
      waiting_destinations: [
        { browser_profile: "default", runtime: "desktop" },
        { browser_profile: "compozy_agents", runtime: "headless" },
      ],
    })
  ),
};

const agentsJar = { browser_profile: "compozy_agents", runtime: "headless" } as const;

/** No browser refused the removal since the start of the daemon. The operator can still retry it. */
export const LoginsRemoving: Story = {
  parameters: settings(
    loginStatusFixture({
      offer: false,
      removing_destinations: [agentsJar],
      failed_destinations: [],
    })
  ),
};

/** One browser refused the removal. The other one deletes the logins before its next page. */
export const LoginsNotRemoved: Story = {
  parameters: settings(
    loginStatusFixture({
      offer: false,
      removing_destinations: [{ browser_profile: "default", runtime: "desktop" }, agentsJar],
      failed_destinations: [agentsJar],
    })
  ),
};

/** A later import waits for the same browser. **Try again** does not change this import. */
export const LoginsNotRemovedAfterImport: Story = {
  parameters: settings(
    importedLoginStatusFixture({
      waiting_destinations: [agentsJar],
      removing_destinations: [agentsJar],
      failed_destinations: [agentsJar],
    })
  ),
};
