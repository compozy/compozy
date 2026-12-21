import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { TerminalWindowHostContext } from "../../hooks/use-terminal-window-host";
import { buildTerminalQuote } from "../../lib/terminal-quote";
import {
  DEV_SERVER_TERMINAL,
  JOURNAL_FIXTURES,
  TERMINAL_FIXTURE_PROFILE,
} from "../../mocks/terminal-fixtures";
import { TerminalJournalHead, TerminalJournalPanel } from "../terminal-journal-panel";
import { TerminalQuoteBlock } from "../terminal-quote-block";
import { TerminalVisualStage } from "./terminal-visual-stage";

const meta: Meta = {
  title: "systems/terminal/components/TerminalErrorHandoff",
  parameters: { layout: "fullscreen" },
};

export default meta;
type Story = StoryObj<typeof meta>;

const NOOP = fn();
const STAGED_PREVIEW = buildTerminalQuote({
  terminalId: DEV_SERVER_TERMINAL.id,
  source: "error_preview",
  lines: ["bun run dev", "Exit code 1", "Cannot resolve @compozy/ui in src/app.ts"],
});
const ERROR_PREVIEW_HOST = {
  workspaceId: "ws-atlas",
  profile: TERMINAL_FIXTURE_PROFILE,
  actions: {
    hasActiveSession: true,
    onSendSelection: fn(),
    onChooseSession: fn(),
    onStartSession: fn(),
  },
};

export const ErrorPreview: Story = {
  name: "Review a failed command before adding a session quote",
  render: () => (
    <TerminalVisualStage width="wide">
      <TerminalWindowHostContext value={ERROR_PREVIEW_HOST}>
        <TerminalJournalHead projectLabel="atlas-api" />
        <TerminalJournalPanel
          onFiltersChange={NOOP}
          onLoadMore={NOOP}
          onOpenNewTerminal={NOOP}
          onOpenTerminal={NOOP}
          onReplay={NOOP}
          chips={[]}
          entries={JOURNAL_FIXTURES}
          selectedCommandId="cmd-4aa01f"
          hasMore={false}
        />
      </TerminalWindowHostContext>
    </TerminalVisualStage>
  ),
  tags: ["play-fn"],
  play: async ({ canvas, userEvent }) => {
    await userEvent.click(
      await canvas.findByRole("button", { name: "Ask agent about this error" })
    );
  },
};

export const StagedPreview: Story = {
  name: "Edited error preview in the composer",
  render: () => (
    <TerminalVisualStage width="block">
      <div className="p-4">
        <TerminalQuoteBlock onRemove={NOOP} quote={STAGED_PREVIEW} />
      </div>
    </TerminalVisualStage>
  ),
};
