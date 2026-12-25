import {
  queuedSessionPromptFixture,
  runningDelegationFixture,
  failedSessionPromptFixture,
} from "./_messaging-tool-fixtures";
import {
  terminalPassedFixture,
  terminalFailedFixture,
  terminalStillRunningEmptyFixture,
  terminalSignaledFixture,
} from "./_terminal-tool-fixtures";
import {
  artifactHandler,
  retainedResultBytes,
  retainedResultPreview,
  toolImageHandler,
  toolImagesFixture,
  truncatedToolMessageFixture,
  unavailableArtifactHandler,
} from "./_tool-output-fixtures";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";
import { storybookMswParameters } from "@/storybook/msw";
import {
  bashToolMessageFixture,
  errorToolMessageFixture,
  multiHunkEditToolMessageFixture,
  readToolMessageFixture,
  runningBashToolMessageFixture,
  searchToolMessageFixture,
} from "@/systems/session/mocks";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import type { UIMessage } from "@/systems/session/types";

import { SessionRuntimeRenderProvider } from "../../lib/session-runtime-render-context";
import { SubagentCard } from "../subagents/subagent-card";
import { cardStates } from "../subagents/stories/subagent-story-fixtures";
import { SessionToolCallRow } from "../tool-call-card";

const meta: Meta<typeof SessionToolCallRow> = {
  title: "systems/session/components/SessionToolCallRow",
  component: SessionToolCallRow,
  parameters: {
    layout: "centered",
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

const mcpToolMessageFixture: UIMessage = {
  id: "tool_mcp_context",
  role: "tool_result",
  content: "",
  toolName: "mcp__context7__resolve-library-id",
  toolInput: {
    libraryName: "react",
  },
  toolResult: {
    content: "/websites/react_dev",
  },
  timestamp: Date.parse("2026-04-17T16:07:00Z"),
};

const globToolMessageFixture: UIMessage = {
  id: "tool_glob",
  role: "tool_result",
  content: "",
  toolName: "Glob",
  toolInput: {
    pattern: "apps/launch-site/**/*.test.tsx",
  },
  toolResult: {
    stdout: "apps/launch-site/src/components/hero-banner.test.tsx",
  },
  timestamp: Date.parse("2026-04-17T16:07:30Z"),
};

const webSearchToolMessageFixture: UIMessage = {
  id: "tool_web_search",
  role: "tool_result",
  content: "",
  toolName: "WebSearch",
  toolInput: {
    query: "BR partner-bank checkout timeout copy guidance",
  },
  toolResult: {
    content: "3 results reviewed.",
  },
  timestamp: Date.parse("2026-04-17T16:08:00Z"),
};

const compozyConfigToolMessageFixture: UIMessage = {
  id: "tool_compozy_config",
  role: "tool_result",
  content: "",
  toolName: "compozy__config_set",
  toolInput: {
    path: "log.level",
    value: "debug",
  },
  toolResult: {
    content: "Updated log.level.",
  },
  timestamp: Date.parse("2026-04-17T16:08:30Z"),
};

const pendingToolMessageFixture: UIMessage = {
  id: "tool_pending",
  role: "tool_call",
  content: "",
  toolName: "Read",
  toolInput: {},
  timestamp: Date.parse("2026-04-17T16:09:00Z"),
};

const emptyToolMessageFixture: UIMessage = {
  id: "tool_empty",
  role: "tool_result",
  content: "",
  toolName: "Grep",
  toolInput: {
    pattern: "TODO\\(launch\\)",
  },
  toolResult: {},
  timestamp: Date.parse("2026-04-17T16:09:30Z"),
};

function SessionToolCallRowFrame({ children }: { children: React.ReactNode }) {
  return (
    <CenteredSurface className="w-[calc(100vw-2rem)] max-w-3xl px-0">
      <div className="min-w-0 w-full">{children}</div>
    </CenteredSurface>
  );
}

function ArtifactResultStory() {
  return (
    <SessionRuntimeRenderProvider sessionId="session-release" workspaceId="ws-release">
      <SessionToolCallRowFrame>
        <SessionToolCallRow message={truncatedToolMessageFixture} defaultExpanded />
      </SessionToolCallRowFrame>
    </SessionRuntimeRenderProvider>
  );
}

/**
 * Running command row with compact progress status.
 */
export const Running: Story = {
  args: {},
  render: () => (
    <SessionToolCallRowFrame>
      <SessionToolCallRow message={runningBashToolMessageFixture} />
    </SessionToolCallRowFrame>
  ),
};

/**
 * Completed command row in its collapsed default state.
 */
export const Done: Story = {
  args: {},
  render: () => (
    <SessionToolCallRowFrame>
      <SessionToolCallRow message={bashToolMessageFixture} />
    </SessionToolCallRowFrame>
  ),
};

/**
 * Expanded Bash, Edit, and dynamic MCP payloads keep their existing output renderers inline.
 */
export const ExpandedOutputs: Story = {
  args: {},
  render: () => (
    <SessionToolCallRowFrame>
      <div className="flex min-w-0 flex-col gap-2">
        <SessionToolCallRow message={bashToolMessageFixture} defaultExpanded />
        <SessionToolCallRow message={multiHunkEditToolMessageFixture} defaultExpanded />
        <SessionToolCallRow message={mcpToolMessageFixture} defaultExpanded />
      </div>
    </SessionToolCallRowFrame>
  ),
};

/**
 * Completed read row with a path preview.
 */
export const DoneRead: Story = {
  args: {},
  render: () => (
    <SessionToolCallRowFrame>
      <SessionToolCallRow message={readToolMessageFixture} />
    </SessionToolCallRowFrame>
  ),
};

/**
 * Failed command row opens the inline error body by default.
 */
export const Error: Story = {
  args: {},
  render: () => (
    <SessionToolCallRowFrame>
      <SessionToolCallRow message={errorToolMessageFixture} />
    </SessionToolCallRowFrame>
  ),
};

/**
 * The unified status matrix: one row-state language across every tool state —
 * `pending` (muted, no glyph), `running` (Spinner), `failed` (X danger, danger
 * heading for the true runtime error), `success` (Check), and `empty` (Minus,
 * neutral mid-stream). No special-case bordered/danger boxes remain.
 */
export const StatusMatrix: Story = {
  args: {},
  render: () => (
    <SessionToolCallRowFrame>
      <div className="flex min-w-0 flex-col gap-0.5">
        <SessionToolCallRow message={pendingToolMessageFixture} />
        <SessionToolCallRow message={runningBashToolMessageFixture} />
        <SessionToolCallRow message={errorToolMessageFixture} />
        <SessionToolCallRow message={readToolMessageFixture} turnSettled />
        <SessionToolCallRow message={emptyToolMessageFixture} turnSettled={false} />
      </div>
    </SessionToolCallRowFrame>
  ),
};

/**
 * Mixed-tool batch: each row shows its per-tool glyph and a visible tense-aware
 * verb + target — terminal (running), file-text, file-pen, search, folder-search,
 * globe, the CompozyOS-native `config` family glyph, the MCP connector, and a failed
 * command. No two known tools share the generic terminal icon.
 */
export const MixedToolBatch: Story = {
  args: {},
  render: () => (
    <SessionToolCallRowFrame>
      <div className="flex min-w-0 flex-col gap-0.5">
        <SessionToolCallRow message={runningBashToolMessageFixture} />
        <SessionToolCallRow message={readToolMessageFixture} />
        <SessionToolCallRow message={multiHunkEditToolMessageFixture} />
        <SessionToolCallRow message={searchToolMessageFixture} />
        <SessionToolCallRow message={globToolMessageFixture} />
        <SessionToolCallRow message={webSearchToolMessageFixture} />
        <SessionToolCallRow message={compozyConfigToolMessageFixture} />
        <SessionToolCallRow message={mcpToolMessageFixture} />
        <SessionToolCallRow message={errorToolMessageFixture} />
      </div>
    </SessionToolCallRowFrame>
  ),
};

/** The images of an output show under the closed row. A file that cannot be decoded says so. */
export const OutputImages: Story = {
  args: {},
  parameters: storybookMswParameters({ session: [toolImageHandler] }),
  render: () => (
    <SessionRuntimeRenderProvider sessionId="session-release" workspaceId="ws-release">
      <SessionToolCallRowFrame>
        <SessionToolCallRow message={toolImagesFixture} />
      </SessionToolCallRowFrame>
    </SessionRuntimeRenderProvider>
  ),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByText("Cannot show this image (image/heic, 2.3 MB).")
    ).toBeVisible();
    await expect(canvas.getByRole("button", { name: "Open image 1" })).toBeVisible();
  },
};

/** A bounded preview keeps the operator oriented before any retained bytes are requested. */
export const TruncatedResultPreview: Story = {
  args: {},
  parameters: {
    layout: "fullscreen",
  },
  render: () => <ArtifactResultStory />,
};

/** The retained JSON opens inline and keeps the next bounded page behind an explicit action. */
export const TruncatedResultOpened: Story = {
  args: {},
  parameters: {
    ...storybookMswParameters({ session: [artifactHandler] }),
    layout: "fullscreen",
  },
  render: () => <ArtifactResultStory />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Open full result" }));
    const loadMore = await canvas.findByRole("button", { name: "Load more" });
    await expect(loadMore).toBeVisible();
    loadMore.scrollIntoView({ block: "nearest" });
  },
};

/** The final page proves the viewer assembles the complete retained JSON before decoding it. */
export const TruncatedResultLoadedTail: Story = {
  args: {},
  parameters: {
    ...storybookMswParameters({ session: [artifactHandler] }),
    layout: "fullscreen",
  },
  render: () => <ArtifactResultStory />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Open full result" }));
    for (let page = 0; page < 2; page += 1) {
      const loadMore = await canvas.findByRole("button", { name: "Load more" });
      await waitFor(() => expect(loadMore).toBeEnabled());
      await userEvent.click(loadMore);
    }
    await waitFor(() =>
      expect(canvas.queryByRole("button", { name: "Load more" })).not.toBeInTheDocument()
    );
    await expect(canvas.getByTestId("full-tool-result")).toHaveTextContent("workspace isolation");
    canvas
      .getByText(`${retainedResultBytes.byteLength} of ${retainedResultBytes.byteLength} bytes`)
      .scrollIntoView({ block: "nearest" });
  },
};

/** Expired and missing references share one terminal state while the bounded preview remains. */
export const TruncatedResultUnavailable: Story = {
  args: {},
  parameters: {
    ...storybookMswParameters({ session: [unavailableArtifactHandler] }),
    layout: "fullscreen",
  },
  render: () => <ArtifactResultStory />,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Open full result" }));
    await expect(await canvas.findByText("Full result unavailable")).toBeVisible();
    const unavailableMessage = canvas.getByText("This retained result is no longer available");
    await expect(unavailableMessage).toBeVisible();
    await expect(canvas.getByText(retainedResultPreview)).toBeVisible();
    await expect(
      canvas.queryByRole("button", { name: "Retry full result" })
    ).not.toBeInTheDocument();
    unavailableMessage.scrollIntoView({ block: "nearest" });
  },
};

const STORY_SHELL = {
  coordinator: { userOpen: () => Promise.resolve() },
  projection: { get: () => ({ windows: {}, activeDesktopId: null }) },
} as unknown as OsShellHandle;

/**
 * Supervised terminal calls read like every other tool row: one line with the
 * terminal's name, a single outcome (no glyph on success, `exit 1` beside the
 * settled ×, `signal TERM`, a spinner while it runs), the duration, and the
 * Open terminal jump on hover. Output stays closed until asked for.
 */
export const TerminalRows: Story = {
  args: {},
  render: () => (
    <OsShellContext.Provider value={STORY_SHELL}>
      <SessionToolCallRowFrame>
        <div className="flex min-w-0 flex-col gap-0.5">
          <SessionToolCallRow message={terminalPassedFixture} />
          <SessionToolCallRow message={terminalFailedFixture} />
          <SessionToolCallRow message={terminalSignaledFixture} />
          <SessionToolCallRow message={terminalStillRunningEmptyFixture} />
        </div>
      </SessionToolCallRowFrame>
    </OsShellContext.Provider>
  ),
};

/** Opened, the screen is sized to what the command printed — three lines, three rows. */
export const TerminalRowOpened: Story = {
  args: {},
  render: () => (
    <OsShellContext.Provider value={STORY_SHELL}>
      <SessionToolCallRowFrame>
        <div className="flex min-w-0 flex-col gap-0.5">
          <SessionToolCallRow message={terminalPassedFixture} defaultExpanded />
          <SessionToolCallRow message={terminalStillRunningEmptyFixture} defaultExpanded />
        </div>
      </SessionToolCallRowFrame>
    </OsShellContext.Provider>
  ),
};

/** A session send, a delegation and subsequent status reads, including the parent delivery state. */
export const Messaging: Story = {
  args: {},
  render: () => (
    <SessionToolCallRowFrame>
      <div className="flex min-w-0 flex-col gap-2">
        <SessionToolCallRow message={queuedSessionPromptFixture} defaultExpanded />
        <SessionToolCallRow message={runningDelegationFixture} defaultExpanded />
        <SessionToolCallRow message={failedSessionPromptFixture} />
        <SubagentCard subagent={cardStates.waiting} />
        <SubagentCard subagent={{ ...cardStates.completed, delivery: "pending" }} />
        <SubagentCard subagent={cardStates.resumed} />
      </div>
    </SessionToolCallRowFrame>
  ),
};
