import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { expect, screen, userEvent, waitFor, within } from "storybook/test";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { holdWindowOpen } from "@/storybook/route-story-meta";
import { CenteredSurface } from "@/storybook/story-layout";
import type { SettingsMCPServerCollection, SettingsMCPServerEntry } from "@/systems/settings";

import { sessionKeys } from "../../lib/query-keys";
import {
  sessionMCPFailedFixture,
  sessionMCPFixture,
  sessionMCPNeedsSignInFixture,
  sessionMCPReloadFailedFixture,
  sessionMCPSummaryFixture,
  sessionMCPWaitingFixture,
} from "../../mocks/session-mcp-fixtures";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { SessionComposerMCP } from "../session-composer-mcp";

const WORKSPACE_ID = primarySessionFixture.workspace_id ?? "";

const RECOVERED = sessionMCPFixture({
  lastReload: { at: "2026-11-14T16:35:00Z", outcome: "applied", reason: "fingerprint" },
});

function session(summary: SessionPayload["mcp_summary"]): SessionPayload {
  return { ...primarySessionFixture, mcp_summary: summary };
}

function sessionMCPHandler(body: typeof sessionMCPReloadFailedFixture) {
  return compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}/mcp", () =>
    HttpResponse.json(body)
  );
}

/** A query client holding the session MCP read the way an earlier open of the popover left it. */
function cachedReadClient(data: typeof RECOVERED) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(sessionKeys.mcp(WORKSPACE_ID, primarySessionFixture.id), data);
  return client;
}

const FAILED_READ_CLIENT = cachedReadClient(sessionMCPReloadFailedFixture);

const meta: Meta<typeof SessionComposerMCP> = {
  title: "systems/session/components/SessionComposerMCP",
  component: SessionComposerMCP,
  beforeEach: holdWindowOpen,
  parameters: {
    docs: {
      description: {
        component:
          "The composer's MCP control. The closed trigger reports attention and the last reload outcome (issue #1758). Row actions open a panel beside the row, inside the popover: Sign in starts OAuth for an auth-required server, Review shows what a project server runs before Allow, and Not working says why with Check again.",
      },
    },
  },
  decorators: [
    Story => (
      <CenteredSurface>
        <div className="flex items-center gap-2 rounded-lg border border-line bg-surface-1 p-2">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** A reload failed and the popover was never opened: the closed trigger still says so. */
export const ClosedReloadFailed: Story = {
  parameters: { msw: { handlers: [sessionMCPHandler(sessionMCPReloadFailedFixture)] } },
  args: { session: session(sessionMCPSummaryFixture(sessionMCPReloadFailedFixture)) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await waitFor(() =>
      expect(
        canvas.getByRole("button", { name: /couldn't start with the new servers/ })
      ).toBeInTheDocument()
    );
    await expect(canvas.getByTestId("composer-mcp-attention")).toBeInTheDocument();
  },
};

/** An earlier read cached the failure; a later reload applied, so the closed trigger clears. */
export const ClosedReloadRecovered: Story = {
  args: { session: session(sessionMCPSummaryFixture(RECOVERED)) },
  decorators: [
    Story => (
      <QueryClientProvider client={FAILED_READ_CLIENT}>
        <Story />
      </QueryClientProvider>
    ),
  ],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole("button", { name: "MCP servers: 3 ready" })).toBeInTheDocument();
    await expect(canvas.queryByTestId("composer-mcp-attention")).not.toBeInTheDocument();
  },
};

const STILL_FAILING = sessionMCPFixture({
  compozy: sessionMCPFailedFixture.compozy_servers.map(row =>
    row.name === "pagerduty"
      ? {
          ...row,
          failure_class: "response_too_large",
          reason: "Tool discovery response exceeds the size limit",
        }
      : row
  ),
});

/** A server is not working: its panel says why, and Check again answers in place. */
export const NotWorkingCheckAgain: Story = {
  tags: ["play-fn"],
  parameters: {
    msw: {
      handlers: [
        sessionMCPHandler(sessionMCPFailedFixture),
        compozyApiMock.post(
          "/api/workspaces/{workspace_id}/sessions/{session_id}/mcp/servers/{name}/check",
          () => HttpResponse.json(STILL_FAILING)
        ),
      ],
    },
  },
  args: { session: session(sessionMCPSummaryFixture(sessionMCPFailedFixture)) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByTestId("composer-mcp-button"));
    await userEvent.click(await screen.findByRole("button", { name: "pagerduty is not working" }));
    const panel = await screen.findByRole("dialog", { name: "pagerduty isn't working" });
    await userEvent.click(within(panel).getByTestId("mcp-issue-panel-check"));
    await expect(await within(panel).findByTestId("mcp-issue-panel-still")).toHaveTextContent(
      "Still not working after the check."
    );
  },
};

const NOTION_UNCONFIGURED_OAUTH_ENTRY: SettingsMCPServerEntry = {
  name: "notion",
  owner: "manual",
  transport: "http",
  url: "https://mcp.notion.com/mcp",
  scope: "user",
  approval: {
    required: false,
    state: "not_required",
    definition_digest: "sha256:manual-notion",
  },
  callable_in_sessions: true,
  headers_configured: false,
  auth_status: {
    server_name: "notion",
    owner: "manual",
    scope: "user",
    status: "unconfigured",
    token_present: false,
    refreshable: false,
  },
  runtime_status: {
    configured: true,
    initialized: false,
    state: "auth_required",
    probe: "skipped",
    tool_count: 0,
    reason: "mcp_auth_required",
  },
  source_metadata: {
    available_targets: ["global-mcp-sidecar"],
    effective_source: { kind: "global-mcp-sidecar", scope: "user" },
  },
};

const NOTION_SETTINGS_COLLECTION: SettingsMCPServerCollection = {
  available_scopes: ["user", "profile", "workspace"],
  collection: "mcp-servers",
  mcp_servers: [NOTION_UNCONFIGURED_OAUTH_ENTRY],
  scope: "workspace",
  workspace_id: WORKSPACE_ID,
};

/** An HTTP server needs OAuth sign-in with no stored token: Sign in opens the sign-in panel beside the row. */
export const NeedsSignIn: Story = {
  tags: ["play-fn"],
  parameters: {
    msw: {
      handlers: [
        sessionMCPHandler(sessionMCPNeedsSignInFixture),
        compozyApiMock.get("/api/settings/mcp-servers", () =>
          HttpResponse.json(NOTION_SETTINGS_COLLECTION)
        ),
        compozyApiMock.get("/api/settings/mcp-servers/{name}", () =>
          HttpResponse.json({ server: NOTION_UNCONFIGURED_OAUTH_ENTRY })
        ),
        compozyApiMock.post("/api/settings/mcp-servers/{name}/auth/begin", () =>
          HttpResponse.json({
            authorization_url: "https://auth.notion.so/authorize?client_id=compozy&state=demo",
            callback_url: "http://127.0.0.1:2123/api/mcp/oauth/callback",
            expires_at: "2026-12-08T19:00:00Z",
            manual_supported: true,
            state: "demo",
          })
        ),
      ],
    },
  },
  args: { session: session(sessionMCPSummaryFixture(sessionMCPNeedsSignInFixture)) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByTestId("composer-mcp-button"));
    const signInButton = await screen.findByRole("button", { name: "Sign in notion" });
    await waitFor(() => expect(signInButton).toBeEnabled());
    await userEvent.click(signInButton);
    const panel = await screen.findByRole("dialog", { name: "Sign in to notion" });
    await expect(within(panel).getByTestId("mcp-sign-in-panel")).toHaveAttribute(
      "data-phase",
      "waiting"
    );
    await expect(screen.queryByTestId("mcp-issue-panel")).not.toBeInTheDocument();
  },
};

/** A project file added a server: Review shows what it runs and where it is defined. */
export const ReviewProjectServer: Story = {
  tags: ["play-fn"],
  parameters: { msw: { handlers: [sessionMCPHandler(sessionMCPWaitingFixture)] } },
  args: { session: session(sessionMCPSummaryFixture(sessionMCPWaitingFixture)) },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByTestId("composer-mcp-button"));
    await userEvent.click(await screen.findByRole("button", { name: "Review sentry" }));
    const panel = await screen.findByRole("dialog", { name: "Allow sentry?" });
    await expect(panel).toHaveTextContent("Added by .mcp.json in this project");
    await expect(within(panel).getByTestId("mcp-allow-panel-launch")).toHaveTextContent(
      "npx -y @sentry/mcp-server"
    );
    await expect(within(panel).getByTestId("mcp-allow-panel-source")).toHaveTextContent(
      "/Users/dev/project/.mcp.json"
    );
  },
};
