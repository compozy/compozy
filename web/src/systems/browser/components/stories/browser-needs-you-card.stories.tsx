import type { Meta, StoryObj } from "@storybook/react-vite";

import { LOGIN_REQUEST_STATES, loginImportFixture } from "../../mocks/browser-login-import";
import type { BrowserSignInRequest } from "../../lib/browser-sign-in";
import { BrowserNeedsYouCard } from "../browser-needs-you-card";

const noop = () => undefined;

const request: BrowserSignInRequest = {
  id: "login-staging",
  sessionId: "sess-reviewer",
  agentName: "Checkout reviewer",
  url: "https://staging.northstar.example/login",
  reason: "It compares the staging checkout with your branch",
  expiresAt: new Date(Date.now() + 14 * 60_000).toISOString(),
  outcome: "pending",
  browserProfile: "default",
};

const meta: Meta<typeof BrowserNeedsYouCard> = {
  title: "systems/browser/components/BrowserNeedsYouCard",
  component: BrowserNeedsYouCard,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "One sign-in request of an agent. The operator opens the page, declines, or imports the browser login of the site. The import is absent if the page cannot use it.",
      },
    },
  },
  args: {
    request,
    onImport: noop,
    onOpenTab: noop,
    onDecline: noop,
    onDismiss: noop,
  },
  decorators: [
    Story => (
      <div className="mx-auto max-w-3xl">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Request: Story = {};

export const ImportAvailable: Story = {
  args: { login: loginImportFixture(LOGIN_REQUEST_STATES.available) },
};

/** An import exists already, so macOS does not ask and the sync has its own choice. */
export const ImportAfterEarlierImport: Story = {
  args: { login: loginImportFixture({ imported: true, notice: false }) },
};

/** The login goes only to the browser profile of the page. */
export const ImportToNamedProfile: Story = {
  args: {
    request: { ...request, browserProfile: "Staging" },
    login: loginImportFixture(LOGIN_REQUEST_STATES.available),
  },
};

export const Importing: Story = {
  args: { login: loginImportFixture(LOGIN_REQUEST_STATES.importing) },
};

export const NoLoginInChrome: Story = {
  args: { login: loginImportFixture(LOGIN_REQUEST_STATES.empty) },
};

export const Denied: Story = {
  args: { login: loginImportFixture(LOGIN_REQUEST_STATES.denied) },
};

export const Busy: Story = {
  args: { login: loginImportFixture(LOGIN_REQUEST_STATES.busy) },
};

/** The import ended, but the request still waits because its page did not load. */
export const ImportedPageNotLoaded: Story = {
  args: { login: loginImportFixture(LOGIN_REQUEST_STATES["not-loaded"]), pageNotLoaded: true },
};

export const CompletedByImport: Story = {
  args: { request: { ...request, outcome: "completed", completedBy: "import" } },
};

export const CompletedByOperator: Story = {
  args: { request: { ...request, outcome: "completed", completedBy: "operator" } },
};

/** An older daemon does not say what completed the request. */
export const Completed: Story = {
  args: { request: { ...request, outcome: "completed" } },
};
