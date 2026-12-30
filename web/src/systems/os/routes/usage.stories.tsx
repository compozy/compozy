import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, http } from "msw";

import { storybookMswParameters } from "@/storybook/msw";
import {
  StorybookRouteCanvas,
  StorybookWorkspaceSetup,
  appRouteParameters,
} from "@/storybook/route-story-meta";
import {
  balanceTarget,
  claudeAliasTarget,
  claudeOkTarget,
  codexOkTarget,
  providerUsageHandlers,
  providerUsageStreamResponse,
  statusTargets,
  usageEnvelope,
} from "@/systems/provider-usage/mocks";

const meta: Meta<typeof StorybookRouteCanvas> = {
  title: "systems/os/routes/Usage",
  component: StorybookRouteCanvas,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The Usage app window: every sign-in of the shell's profile beside its reset windows, with search, Refresh and the options in the head — live from the same stream as the menu bar.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Claude with a second login, Codex, a balance, and a provider whose fix is configuration. */
export const Default: Story = {
  parameters: {
    ...appRouteParameters("/usage"),
    ...storybookMswParameters({
      "provider-usage": providerUsageHandlers(() => {
        const now = Date.now();
        return usageEnvelope(
          [
            claudeOkTarget(now),
            claudeAliasTarget(now),
            codexOkTarget(now),
            balanceTarget(now),
            statusTargets(now).noPlan,
          ],
          {},
          now
        );
      }),
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

/** Feature turned off while the window is open: the reason and the way back to settings. */
export const TurnedOff: Story = {
  parameters: {
    ...appRouteParameters("/usage"),
    ...storybookMswParameters({
      "provider-usage": providerUsageHandlers(() => usageEnvelope([], { enabled: false })),
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};

/** The first read has not answered: the rows hold their place in the window, under the real head. */
export const Loading: Story = {
  parameters: {
    ...appRouteParameters("/usage"),
    ...storybookMswParameters({
      "provider-usage": [
        http.get("*/api/provider-usage/stream", () => providerUsageStreamResponse()),
        http.get("*/api/provider-usage", async () => {
          await delay("infinite");
          return new Response(null, { status: 204 });
        }),
      ],
    }),
  },
  render: () => <StorybookWorkspaceSetup />,
};
