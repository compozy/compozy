import type { Meta, StoryObj } from "@storybook/react-vite";
import { Surface } from "@compozy/ui";

import { viewportFixtures } from "../../mocks/browser-window-fixtures";
import { BrowserViewportState } from "../browser-viewport-state";

const meta: Meta<typeof BrowserViewportState> = {
  title: "systems/browser/components/BrowserViewportState",
  component: BrowserViewportState,
  decorators: [
    Story => (
      <Surface size="flush" className="flex h-dvh w-full flex-col">
        <Story />
      </Surface>
    ),
  ],
  parameters: {
    layout: "fullscreen",
    docs: { description: { component: "What the page area shows when it has no page to show." } },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Waking: Story = { args: viewportFixtures.waking };

export const LoadFailed: Story = { args: viewportFixtures.failed };

export const WaitingForServer: Story = { args: viewportFixtures.waiting };

export const SiteNotFound: Story = { args: viewportFixtures["not-found"] };

export const Offline: Story = { args: viewportFixtures.offline };

export const TimedOut: Story = { args: viewportFixtures.timeout };

export const BlockedByARule: Story = { args: viewportFixtures.blocked };

export const LocalCertificate: Story = { args: viewportFixtures.certificate };

/** A streamed page can trust only the certificates of its own computer. */
export const CertificateOfAnotherHost: Story = { args: viewportFixtures["certificate-remote"] };

export const ShownElsewhere: Story = { args: viewportFixtures.elsewhere };

export const ClosedByYou: Story = { args: viewportFixtures["closed-operator"] };

export const ClosedByAnAgent: Story = { args: viewportFixtures["closed-agent"] };

/** The tab has no saved page, so it has no Reopen. */
export const CannotReopen: Story = { args: viewportFixtures.gone };

export const TooManyAwake: Story = { args: viewportFixtures.limit };
