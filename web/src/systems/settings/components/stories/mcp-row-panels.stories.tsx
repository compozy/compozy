import type { Meta, StoryObj } from "@storybook/react-vite";
import type { ReactNode } from "react";
import { expect, waitFor, within } from "storybook/test";

import { Button, Popover, PopoverPanelContent, PopoverTrigger } from "@compozy/ui";

import { claudeRuntimeMCPFixture } from "../../mocks/runtime-mcp-fixtures";
import { MCPAllowPanel } from "../mcp-panels/mcp-allow-panel";
import { MCPCopyPanel } from "../mcp-panels/mcp-copy-panel";
import { MCPIssuePanel } from "../mcp-panels/mcp-issue-panel";
import { MCPSignInPanel, type MCPSignInPhase } from "../mcp-panels/mcp-sign-in-panel";
import { ProviderLogo } from "../provider-logo";

const meta: Meta = {
  title: "systems/settings/components/MCPRowPanels",
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    const dialog = await body.findByRole("dialog");
    await expect(within(canvasElement).getByRole("button")).toHaveAttribute(
      "aria-expanded",
      "true"
    );
    await waitFor(() => expect(dialog).toBeVisible());
    await expect(dialog).toHaveAccessibleName();
  },
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "The panels that open beside an MCP server's row button: sign in (every phase of the store), review a project server before allowing it, see why a server isn't working, and add a coding agent's server to CompozyOS.",
      },
    },
  },
};

export default meta;
type Story = StoryObj;

const noop = () => undefined;

function Open({ action, children }: { action: string; children: ReactNode }) {
  return (
    <div className="flex justify-center">
      <Popover defaultOpen modal={false}>
        <PopoverTrigger render={<Button variant="secondary" size="sm" />}>{action}</PopoverTrigger>
        <PopoverPanelContent side="bottom" align="center" sideOffset={6}>
          {children}
        </PopoverPanelContent>
      </Popover>
    </div>
  );
}

function signIn(phase: MCPSignInPhase, extra: Partial<Parameters<typeof MCPSignInPanel>[0]> = {}) {
  return (
    <Open action="Sign in">
      <MCPSignInPanel
        server="linear"
        host="mcp.linear.app"
        phase={phase}
        url="https://mcp.linear.app/authorize?state=x"
        onClose={noop}
        onContinue={noop}
        onRetry={noop}
        onOpenAgain={noop}
        onRequestPaste={noop}
        onSubmitPaste={noop}
        {...extra}
      />
    </Open>
  );
}

export const SignInStarting: Story = { render: () => signIn("starting", { url: undefined }) };
export const SignInWaiting: Story = { render: () => signIn("waiting") };
export const SignInPaste: Story = { render: () => signIn("paste", { manual: true }) };
export const SignInConnected: Story = { render: () => signIn("connected", { toolCount: 23 }) };
export const SignInFailed: Story = {
  render: () => signIn("failed", { error: "The provider refused the sign-in." }),
};
export const SignInMoreAccess: Story = {
  render: () => signIn("scopes", { scopes: ["issues:read", "issues:write"] }),
};

export const Allow: Story = {
  render: () => (
    <Open action="Review">
      <MCPAllowPanel
        server="github-local"
        reason="added"
        launch={{
          kind: "command",
          value: "github-mcp-server stdio --read-only",
          start: {
            folder: "/work/platform",
            home: "isolated",
            home_folder: "/home/operator/.compozy/mcp/homes/compozy-mcp-3f2a",
          },
        }}
        onAllow={noop}
        onClose={noop}
      />
    </Open>
  ),
};

export const NotWorking: Story = {
  render: () => (
    <Open action="Not working">
      <MCPIssuePanel
        server="postgres"
        summary="It started but offered no tools"
        failureClass="transport"
        reason="connection refused: 127.0.0.1:5432"
        onCheck={noop}
        onOpenSettings={noop}
        onClose={noop}
      />
    </Open>
  ),
};

export const InvalidKey: Story = {
  render: () => (
    <Open action="Not working">
      <MCPIssuePanel
        server="github"
        local={false}
        failureClass="auth"
        reason="Server rejected authentication"
        onCheck={noop}
        onClose={noop}
      />
    </Open>
  ),
};

const copyServer =
  claudeRuntimeMCPFixture.servers.find(
    server => server.copyable && server.env_keys.length + server.header_keys.length > 0
  ) ?? claudeRuntimeMCPFixture.servers[0]!;

export const AddToCompozy: Story = {
  render: () => (
    <Open action="Add to CompozyOS">
      <MCPCopyPanel
        server={copyServer}
        runtimeName={claudeRuntimeMCPFixture.display_name}
        mark={<ProviderLogo provider="claude" className="size-3.5" />}
        canTurnOff
        profile={null}
        workspaceId="ws-platform"
        submitting={false}
        failure={null}
        onSubmit={noop}
        onClose={noop}
      />
    </Open>
  ),
};
