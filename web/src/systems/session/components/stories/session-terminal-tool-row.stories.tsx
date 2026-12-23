import type { Meta, StoryObj } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { HttpResponse } from "msw";
import { useState } from "react";
import { fn } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { CenteredSurface } from "@/storybook/story-layout";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import {
  terminalCatalogQuery,
  terminalInputRequestsQuery,
  terminalScope,
  type TerminalInfo,
} from "@/systems/terminal";
import {
  AGENT_IDLE_TERMINAL,
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  DETECTED_PASSWORD_REQUEST,
  TERMINAL_FIXTURE_PROFILE,
  TERMINAL_FIXTURE_SESSION,
  TERMINAL_FIXTURE_WORKSPACE,
} from "@/systems/terminal/mocks/terminal-fixtures";

import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import type { UIMessage } from "../../types";
import { SessionToolCallRow } from "../tool-call-card";
import { terminalFailedFixture, terminalPassedFixture } from "./_terminal-tool-fixtures";

const TEST_WATCH: TerminalInfo = { ...AGENT_RUNNING_TERMINAL, title: "bun run test --watch" };
const SUDO_INSTALL: TerminalInfo = { ...AGENT_SUDO_TERMINAL, title: "brew install libvips" };
const AT_PROMPT: TerminalInfo = { ...AGENT_IDLE_TERMINAL, title: "release notes" };
const CATALOG = [TEST_WATCH, SUDO_INSTALL, AT_PROMPT];
const REQUESTS = { pending: [DETECTED_PASSWORD_REQUEST], resolved: [] };

const SHELL = {
  coordinator: { userOpen: fn(async () => "w-terminal") },
  projection: { get: () => ({ windows: {}, activeDesktopId: null }) },
} as unknown as OsShellHandle;

/** The call that opened this terminal, as the runtime records it. */
function openedTerminal(terminal: TerminalInfo): UIMessage {
  return {
    id: `tool_open_${terminal.id}`,
    role: "tool_result",
    content: "",
    toolName: "compozy__terminal_open",
    toolInput: { title: terminal.title },
    toolResult: { rawOutput: { structured: { terminal_id: terminal.id } } },
    timestamp: Date.parse("2026-08-25T12:46:00Z"),
  };
}

function seededClient(): QueryClient {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  const scope = terminalScope(TERMINAL_FIXTURE_WORKSPACE, TERMINAL_FIXTURE_PROFILE);
  client.setQueryData(terminalCatalogQuery(scope).queryKey, CATALOG);
  client.setQueryData(terminalInputRequestsQuery(scope).queryKey, REQUESTS);
  return client;
}

function TranscriptRows({ messages }: { messages: readonly UIMessage[] }) {
  const [client] = useState(seededClient);
  return (
    <QueryClientProvider client={client}>
      <OsShellContext value={SHELL}>
        <SessionRuntimeRenderProvider
          sessionId={TERMINAL_FIXTURE_SESSION}
          sessionProfileName={TERMINAL_FIXTURE_PROFILE}
          sessionResolved
          workspaceId={TERMINAL_FIXTURE_WORKSPACE}
        >
          <CenteredSurface className="w-[calc(100vw-2rem)] max-w-3xl px-0">
            <div className="flex w-full min-w-0 flex-col gap-0.5">
              {messages.map(message => (
                <SessionToolCallRow key={message.id} message={message} />
              ))}
            </div>
          </CenteredSurface>
        </SessionRuntimeRenderProvider>
      </OsShellContext>
    </QueryClientProvider>
  );
}

/**
 * A terminal call in the transcript while its terminal is alive: what runs shows the live mark and
 * Stop, what waits for the operator shows the way to its question, and a shell at its prompt rests.
 */
const meta = {
  title: "systems/session/components/SessionTerminalToolRow",
  component: TranscriptRows,
  parameters: {
    layout: "centered",
    // The same facts for a reread, so the rows hold their state.
    ...storybookMswParameters({
      terminal: [
        compozyApiMock.get("/api/workspaces/{workspace_id}/terminals", () =>
          HttpResponse.json({ terminals: CATALOG })
        ),
        compozyApiMock.get("/api/workspaces/{workspace_id}/terminals/input-requests", () =>
          HttpResponse.json(REQUESTS)
        ),
      ],
    }),
  },
} satisfies Meta<typeof TranscriptRows>;
export default meta;
type Story = StoryObj<typeof meta>;

export const Running: Story = { args: { messages: [openedTerminal(TEST_WATCH)] } };

export const NeedsInput: Story = { args: { messages: [openedTerminal(SUDO_INSTALL)] } };

/** The program ended and the shell stays: no mark, and Open on hover. */
export const AtThePrompt: Story = { args: { messages: [openedTerminal(AT_PROMPT)] } };

/** Finished commands stay quiet between the rows that still need a look. */
export const InATranscript: Story = {
  args: {
    messages: [
      terminalPassedFixture,
      openedTerminal(TEST_WATCH),
      terminalFailedFixture,
      openedTerminal(SUDO_INSTALL),
      openedTerminal(AT_PROMPT),
    ],
  },
};
