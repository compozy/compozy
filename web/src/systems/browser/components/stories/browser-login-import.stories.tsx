import type { Meta, StoryObj } from "@storybook/react-vite";
import { screen, userEvent } from "storybook/test";

import type { BrowserLoginImport } from "../../hooks/use-browser-login-import";
import {
  LOGIN_CARD_STATES,
  LOGIN_SITES_STATES,
  loginImportFixture,
} from "../../mocks/browser-login-import";
import { startFixture } from "../../mocks/browser-start";
import { BrowserLoginImportCard } from "../browser-login-import-card";
import { BrowserStartPage } from "../browser-start-page";

const page = startFixture("servers");

const meta: Meta<typeof BrowserLoginImportCard> = {
  title: "systems/browser/components/BrowserLoginImport",
  component: BrowserLoginImportCard,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The offer on the start view to import the logins of Chrome or Dia, and the dialog that limits it to some sites. The macOS notice appears before each click that can open the macOS prompt.",
      },
    },
  },
  render: args => (
    <div className="flex h-screen flex-col">
      <BrowserStartPage {...page} loginImport={<BrowserLoginImportCard {...args} />} />
    </div>
  ),
};

export default meta;
type Story = StoryObj<typeof meta>;

function story(login: Partial<BrowserLoginImport>): Story {
  return { args: { login: loginImportFixture(login), onSettings: page.onSettings } };
}

export const Offer: Story = story(LOGIN_CARD_STATES.offer);

/** The Mac has Chrome and Dia, so the operator can select the browser. */
export const SourceBrowser: Story = story(LOGIN_CARD_STATES["source-browser"]);

/** Dia has more than one profile. */
export const SourceBrowserProfile: Story = story(LOGIN_CARD_STATES["source-browser-profile"]);

/** Chrome has more than one profile. The selector appears after the first click. */
export const ChromeProfile: Story = story(LOGIN_CARD_STATES["chrome-profile"]);

export const WaitsForMacos: Story = story(LOGIN_CARD_STATES.prompt);

export const Importing: Story = story(LOGIN_CARD_STATES.importing);

export const Imported: Story = story(LOGIN_CARD_STATES.done);

/** The operator selected Allow and not Always Allow. */
export const ImportedSyncPaused: Story = story(LOGIN_CARD_STATES["sync-paused"]);

export const Denied: Story = story(LOGIN_CARD_STATES.denied);

export const FileAccess: Story = story(LOGIN_CARD_STATES["file-access"]);

/** The message has the name that macOS shows for the browser. */
export const FileAccessDia: Story = story(LOGIN_CARD_STATES["file-access-dia"]);

export const FormatUnknown: Story = story(LOGIN_CARD_STATES["format-unknown"]);

export const NoLogins: Story = story(LOGIN_CARD_STATES.empty);

export const SitesLoading: Story = story(LOGIN_SITES_STATES.loading);

export const Sites: Story = story(LOGIN_SITES_STATES.list);

export const SitesSourceBrowser: Story = story(LOGIN_SITES_STATES["source-browser"]);

export const ManySites: Story = story(LOGIN_SITES_STATES["many-sites"]);

export const NoSiteFound: Story = {
  ...story(LOGIN_SITES_STATES.list),
  play: async () => {
    await userEvent.type(await screen.findByRole("searchbox"), "unknown");
  },
};

/** The import action stays in place and waits for a site. */
export const NoSiteSelected: Story = story(LOGIN_SITES_STATES["none-selected"]);

export const SitesReadError: Story = story(LOGIN_SITES_STATES.error);
