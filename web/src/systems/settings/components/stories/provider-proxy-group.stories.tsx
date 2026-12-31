import type { Meta, StoryObj } from "@storybook/react-vite";

import { storybookMswParameters } from "@/storybook/msw";
import { StorySurface } from "@/storybook/story-layout";
import type { ProviderProxyStatus } from "@/systems/provider-usage";
import {
  connectedProxyStatus,
  disconnectedProxyStatus,
  hiddenProxyStatus,
  providerUsageHandlers,
  proxyProblem,
  proxyProvider,
} from "@/systems/provider-usage/mocks";
import { settingsProviderFixtures } from "@/systems/settings/mocks";

import { ProviderProxyGroup } from "../provider-proxy-group";

const DISPLAY_NAMES: Record<string, string> = { claude: "Claude", codex: "Codex" };
const providers = settingsProviderFixtures.map(entry => ({
  ...entry,
  settings: {
    ...entry.settings,
    display_name: DISPLAY_NAMES[entry.name] ?? entry.settings.display_name,
  },
}));

const meta: Meta<typeof ProviderProxyGroup> = {
  title: "systems/settings/components/ProviderProxyGroup",
  component: ProviderProxyGroup,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The connection to the operator's own CLIProxyAPI: its state with one step, the route of each provider, and the switches for the return of quota.",
      },
    },
  },
  args: { providers },
  render: args => (
    <StorySurface>
      <div className="mx-auto max-w-4xl">
        <ProviderProxyGroup {...args} />
      </div>
    </StorySurface>
  ),
};

export default meta;
type Story = StoryObj<typeof meta>;

function daemon(status: () => ProviderProxyStatus) {
  return storybookMswParameters({ "provider-usage": providerUsageHandlers(undefined, status) });
}

/** No address is saved. **Connect…** opens the form. */
export const NotConnected: Story = { parameters: daemon(disconnectedProxyStatus) };

/** An open pool, a waiting pool with a custom command, and a provider that keeps its command. */
export const Connected: Story = { parameters: daemon(() => connectedProxyStatus()) };

/**
 * Codex got accounts after the connection, Claude has none, and the proxy has no Antigravity model,
 * so each one uses its sign-in.
 */
export const DirectProviders: Story = {
  parameters: daemon(() =>
    connectedProxyStatus({
      providers: [
        proxyProvider("claude", {
          route: "direct",
          active_route: "direct",
          pool: { state: "no_account", accounts_total: 0, accounts_available: 0, reopens_at: null },
        }),
        proxyProvider("codex", { route: "direct", active_route: "direct" }),
        proxyProvider("agy", { active_route: "direct" }),
      ],
      warnings: ["agy_no_models"],
    })
  ),
};

export const TurnedOff: Story = {
  parameters: daemon(() =>
    connectedProxyStatus({
      enabled: false,
      state: "off",
      providers: [
        proxyProvider("claude", { active_route: "direct" }),
        proxyProvider("codex", { active_route: "direct" }),
      ],
    })
  ),
};

export const Checking: Story = {
  parameters: daemon(() => hiddenProxyStatus({ state: "checking", checked_at: null })),
};

export const Unreachable: Story = {
  parameters: daemon(() =>
    connectedProxyStatus(proxyProblem("unreachable", "The provider proxy does not answer."))
  ),
};

export const ClientKeyRefused: Story = {
  parameters: daemon(() =>
    connectedProxyStatus(
      proxyProblem("client_key_refused", "The provider proxy refused the client key.")
    )
  ),
};

export const ManagementKeyRefused: Story = {
  parameters: daemon(() =>
    hiddenProxyStatus(
      proxyProblem("management_key_refused", "The provider proxy refused the management key.")
    )
  ),
};

export const UpdateRequired: Story = {
  parameters: daemon(() =>
    hiddenProxyStatus(
      proxyProblem("update_required", "This CLIProxyAPI version has no v8 management API.")
    )
  ),
};

/** Sessions use the proxy, but its accounts are not visible. */
export const NoManagementKey: Story = {
  parameters: daemon(() => hiddenProxyStatus({ has_management_key: false })),
};

/** Keys and sessions travel as readable text on the private network. */
export const PrivateAddress: Story = {
  parameters: daemon(() =>
    connectedProxyStatus({ base_url: "http://192.168.1.20:8317", warnings: ["private_http"] })
  ),
};

/** A client that is not the local operator can read the state and change nothing. */
export const ReadOnly: Story = {
  args: { readOnly: true },
  parameters: daemon(() => connectedProxyStatus()),
};
