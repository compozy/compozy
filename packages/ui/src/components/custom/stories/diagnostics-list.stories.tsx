import type { Meta, StoryObj } from "@storybook/react-vite";

import { DiagnosticsList } from "../diagnostics-list";

const meta: Meta<typeof DiagnosticsList> = {
  title: "components/custom/DiagnosticsList",
  component: DiagnosticsList,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Severity-toned daemon findings as a stack of alerts. The icon carries the severity, so no severity word is repeated in the row, and the finding's own title and message are the operator's text. One primitive serves every surface that shows daemon findings — a session's diagnostics and a marketplace's trust warnings read the same way.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[520px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * A warning the operator should read: a residual catalog row whose session
 * folder is gone. The finding names itself and says what still works.
 */
export const Warning: Story = {
  args: {
    items: [
      {
        id: "session_directory_missing:sess-1",
        severity: "warn",
        title: "Session folder is missing",
        message:
          "The session record exists but its folder is gone. You can inspect or remove the session.",
      },
    ],
  },
};

/**
 * A failure and an information side by side — the severity is the icon, never
 * a repeated word.
 */
export const MixedSeverities: Story = {
  args: {
    items: [
      {
        id: "error-1",
        severity: "error",
        title: "Provider handshake failed",
        message: "The provider rejected the initialization request.",
      },
      {
        id: "info-1",
        severity: "info",
        title: "MCP configuration discovered",
        message: "The extension declared an MCP server that is not connected yet.",
      },
    ],
  },
};

/**
 * A finding with the command that resolves it.
 */
export const WithCommand: Story = {
  args: {
    items: [
      {
        id: "warn-1",
        severity: "warn",
        title: "Plugin dropped",
        message: 'plugin "legacy-tool": no manifest found.',
        suggested_command: "compozy plugin reinstall legacy-tool",
      },
    ],
  },
};
