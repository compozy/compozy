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
import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";
import { HttpResponse } from "msw";

import { CenteredSurface } from "@/storybook/story-layout";
import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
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
import { browserPageImage } from "../../mocks/session-browser-fixtures";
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

const artifactID = `art_${"d".repeat(64)}`;
const artifactURI = `compozy://tool-artifacts/${artifactID}`;
const retainedResult = JSON.stringify(
  {
    content: [
      {
        type: "text",
        text: "Release verification completed across runtime, Web, and documentation surfaces.",
      },
    ],
    structured: {
      checkpoint: "iteration-043",
      status: "verified",
      evidence: ["make verify", "Storybook capture", "workspace isolation"],
    },
    truncated: false,
  },
  null,
  2
);
const retainedResultBytes = new TextEncoder().encode(retainedResult);
const retainedPageBytes = 160;
const retainedResultPreview =
  "Release verification completed across runtime, Web, and documentation surfaces…";

function base64Bytes(bytes: Uint8Array): string {
  let binary = "";
  for (const byte of bytes) binary += String.fromCharCode(byte);
  return globalThis.btoa(binary);
}

const artifactHandler = compozyApiMock.get(
  "/api/workspaces/{workspace_id}/tool-artifacts/{artifact_id}",
  ({ request }) => {
    const offset = Number(new URL(request.url).searchParams.get("offset") ?? "0");
    const chunk = retainedResultBytes.slice(offset, offset + retainedPageBytes);
    const nextOffset = offset + chunk.byteLength;
    return HttpResponse.json({
      artifact: {
        uri: artifactURI,
        name: "tool-result.json",
        mime_type: "application/vnd.compozy.tool-result+json",
        bytes: retainedResultBytes.byteLength,
        sha256: "d".repeat(64),
      },
      offset,
      bytes: chunk.byteLength,
      total_bytes: retainedResultBytes.byteLength,
      data_base64: base64Bytes(chunk),
      next_offset: nextOffset,
      eof: nextOffset === retainedResultBytes.byteLength,
    });
  }
);

const unavailableArtifactHandler = compozyApiMock.get(
  "/api/workspaces/{workspace_id}/tool-artifacts/{artifact_id}",
  () =>
    HttpResponse.json(
      { error: { code: "tool_not_found", message: "tool artifact not found" } },
      { status: 404 }
    )
);

const truncatedToolMessageFixture: UIMessage = {
  id: "tool_retained_result",
  role: "tool_result",
  content: "",
  toolName: "compozy__session_search",
  toolInput: { query: "release verification evidence" },
  toolResult: {
    preview: retainedResultPreview,
    truncated: true,
    artifacts: [
      {
        uri: artifactURI,
        name: "tool-result.json",
        mime_type: "application/vnd.compozy.tool-result+json",
        bytes: retainedResultBytes.byteLength,
        sha256: "d".repeat(64),
      },
    ],
  },
  timestamp: Date.parse("2026-07-19T04:32:00Z"),
};

const readableImageDigest = "a".repeat(64);

/** One image that a browser can decode, and one file that it cannot. */
const toolImageHandler = compozyApiMock.get(
  "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/images/{digest}",
  ({ params }) =>
    params.digest === readableImageDigest
      ? new Response(browserPageImage())
      : new Response("no image data", { headers: { "Content-Type": "image/heic" } })
);

const toolImagesFixture: UIMessage = {
  id: "tool_canvas_render",
  role: "tool_result",
  content: "",
  toolName: "mcp__canvas__render",
  toolInput: { frame: "checkout" },
  toolResult: {
    images: [
      { mime: "image/svg+xml", bytes: browserPageImage().size, digest: readableImageDigest },
      { mime: "image/heic", bytes: 2_411_724, digest: "b".repeat(64) },
    ],
  },
  timestamp: Date.parse("2026-12-24T16:07:00Z"),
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
