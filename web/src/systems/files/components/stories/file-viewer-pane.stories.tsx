import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { Button, CodeHighlightPoolProvider } from "@compozy/ui";
import { ArrowLeft, ArrowRight } from "@compozy/ui/icons";
import { createCodeHighlightWorker } from "@compozy/ui/lib/code-highlight-worker";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import type { CompozyShellBridge } from "@/systems/os";

import type { FileContentResponse, FilesRootRef } from "../../adapters/files-api";
import { FilesAddToChatContext } from "../../contexts/files-add-to-chat-context";
import { viewerWrapStore } from "../../hooks/use-viewer-wrap";
import { fileViewerTarget } from "../../lib/file-viewer-target";
import {
  fileContentFixture,
  filesRootFixture,
  sessionFilesHandlers,
} from "../../mocks/files-handlers";
import { FileViewerPane } from "../file-viewer-pane";

const ROOT: FilesRootRef = { kind: "session", workspaceId: "ws_alpha", sessionId: "sess-files" };
const DEEP_PATH = "web/src/systems/session/components/session-review-panel.tsx";
const BADGE_PATH = "docs/badge.svg";
const POSTER_PATH = "docs/launch/poster.png";
const GONE_PATH = "web/src/systems/files/removed-view.tsx";

const LONG_LINES = [
  'import { cn } from "@/lib/utils";',
  "",
  `export const REVIEW_TABS = [${Array.from({ length: 24 }, (_, index) => `"review-tab-${index + 1}"`).join(", ")}];`,
  "",
  "export function SessionReviewPanel() {",
  `  return <aside className={cn("flex min-h-0 flex-1 flex-col overflow-hidden border-s border-line bg-canvas text-small-body", "data-[state=closed]:hidden")} />;`,
  "}",
].join("\n");

const BADGE_SVG =
  '<svg xmlns="http://www.w3.org/2000/svg" width="1600" height="900"><circle cx="500" cy="450" r="320" fill="#e8572a"/><circle cx="1050" cy="450" r="320" fill="#3a7bd5" fill-opacity="0.6"/></svg>';

function viewerContent(path: string): FileContentResponse | null {
  const base = { root: filesRootFixture, path, truncated: false };
  if (path === DEEP_PATH) {
    return { ...base, kind: "text", size: 9_214, text: LONG_LINES, revision: "r-long" };
  }
  if (path === BADGE_PATH) {
    return {
      ...base,
      kind: "image",
      size: BADGE_SVG.length,
      image_mime: "image/svg+xml",
      image_base64: btoa(BADGE_SVG),
    };
  }
  // The raw route has no bytes for it, so the browser cannot load it and the viewer says so.
  if (path === POSTER_PATH) {
    return { ...base, kind: "image", size: 48_310_272, image_mime: "image/png", truncated: true };
  }
  return fileContentFixture(path, false);
}

const contentHandler = compozyApiMock.get(
  "/api/workspaces/{workspace_id}/sessions/{session_id}/files/content",
  ({ request }) => {
    const body = viewerContent(new URL(request.url).searchParams.get("path") ?? "");
    return body
      ? HttpResponse.json(body)
      : HttpResponse.json({ code: "file_not_found", error: "file not found" }, { status: 404 });
  }
);

/** The desktop shell's targets, so the ways out and Open in show as in the desktop app. */
function withDesktopTargets() {
  const targets = [
    { id: "cursor", label: "Cursor", kind: "editor", supportsLine: true },
    { id: "default", label: "Default app", kind: "default", supportsLine: false },
    { id: "finder", label: "Finder", kind: "reveal", supportsLine: false },
  ];
  window.compozyShell = {
    platform: "darwin",
    files: {
      openInEditor: fn(),
      openWith: fn(async () => ({ status: "opened" as const })),
      listOpenTargets: async () => targets,
    },
  } as unknown as CompozyShellBridge;
  return () => {
    delete window.compozyShell;
  };
}

/** Stands in for the Files app's history buttons, which own their behaviour elsewhere. */
function HistoryButtons() {
  return (
    <>
      <Button type="button" variant="quiet" size="icon-sm" aria-label="Back">
        <ArrowLeft aria-hidden />
      </Button>
      <Button type="button" variant="quiet" size="icon-sm" aria-label="Forward" disabled>
        <ArrowRight aria-hidden />
      </Button>
    </>
  );
}

function ViewerFrame({
  path,
  line,
  width,
  history,
}: {
  path: string;
  line?: number;
  width: number;
  history: boolean;
}) {
  return (
    <CodeHighlightPoolProvider workerFactory={createCodeHighlightWorker}>
      <div className="h-[420px] max-w-full border border-line bg-canvas" style={{ width }}>
        <FileViewerPane
          root={ROOT}
          target={fileViewerTarget(path, line)}
          history={history ? <HistoryButtons /> : undefined}
          onRevealInTree={fn()}
          onRevealFolder={fn()}
          onRefreshTree={fn()}
          onOpenFile={fn()}
        />
      </div>
    </CodeHighlightPoolProvider>
  );
}

/**
 * The viewer's own controls: breadcrumbs, mode and Open in, the "…" menu with every
 * action, and the states of a file it cannot show.
 */
const meta = {
  title: "systems/files/components/FileViewerPane",
  component: ViewerFrame,
  parameters: {
    layout: "centered",
    ...storybookMswParameters({ files: [contentHandler, ...sessionFilesHandlers] }),
  },
  args: { path: DEEP_PATH, width: 860, history: true },
  beforeEach: () => {
    const previous = viewerWrapStore.getSnapshot().context.wrap;
    viewerWrapStore.trigger.wrapChanged({ wrap: false });
    return () => viewerWrapStore.trigger.wrapChanged({ wrap: previous });
  },
} satisfies Meta<typeof ViewerFrame>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Wide: Story = { beforeEach: withDesktopTargets };

export const WideLight: Story = { ...Wide, globals: { theme: "light" } };

export const Wrapped: Story = {
  beforeEach: () => {
    viewerWrapStore.trigger.wrapChanged({ wrap: true });
  },
};

export const MarkdownWide: Story = { args: { path: "docs/guide.md" } };

async function expectOneRow(canvasElement: HTMLElement) {
  const header = within(canvasElement).getByTestId("file-viewer-header");
  await expect(header.scrollWidth).toBeLessThanOrEqual(header.clientWidth);
  await expect(header.clientHeight).toBeLessThan(48);
}

/** Mode and actions leave the row: "…" holds them. */
export const Narrow: Story = {
  tags: ["play-fn"],
  args: { path: "docs/guide.md", width: 420 },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByTestId("file-viewer-markdown-preview");
    await expectOneRow(canvasElement);
    await expect(canvas.getByTestId("file-viewer-mode")).not.toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "More actions" }));
    const menu = within(canvasElement.ownerDocument.body);
    await expect(await menu.findByRole("menuitemradio", { name: "Split" })).toBeVisible();
  },
};

export const NarrowLight: Story = { ...Narrow, tags: [], globals: { theme: "light" } };

/** The explorer's smallest viewer: the file name and "…" stay reachable. */
export const Smallest: Story = {
  tags: ["play-fn"],
  args: { width: 240 },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await canvas.findByTestId("file-viewer-text");
    await expectOneRow(canvasElement);
    await expect(canvas.getByRole("button", { name: "More actions" })).toBeVisible();
    await expect(canvas.getByTestId("file-viewer-copy-path")).toBeVisible();
  },
};

/** Selected lines offer Add to chat, where the viewer is in a window that can add. */
export const AddLinesToChat: Story = {
  tags: ["play-fn"],
  args: { width: 420 },
  decorators: [
    Story => (
      <FilesAddToChatContext value={fn()}>
        <Story />
      </FilesAddToChatContext>
    ),
  ],
  play: async ({ canvasElement }) => {
    const line = (number: number) =>
      canvasElement
        .querySelector("diffs-container")
        ?.shadowRoot?.querySelector<HTMLElement>(`[data-line="${number}"]`);
    await waitFor(() => expect(line(6)).toBeTruthy());
    document.getSelection()?.setBaseAndExtent(line(5)!, 0, line(6)!, 1);
    await expect(
      await within(canvasElement).findByRole("button", { name: "Add to chat" })
    ).toBeVisible();
  },
};

export const AddLinesToChatLight: Story = { ...AddLinesToChat, globals: { theme: "light" } };

export const GoToLine: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    (await canvas.findByTestId("file-viewer-focus")).focus();
    await userEvent.keyboard("{Control>}g{/Control}");
    await userEvent.type(await canvas.findByTestId("viewer-line-input"), "3:180");
    await expect(canvas.getByTestId("viewer-line-bar")).toBeVisible();
  },
};

/** Column 180 of a long line: the viewer scrolls sideways to it. */
export const WentToColumn: Story = {
  tags: ["play-fn"],
  play: async context => {
    await GoToLine.play?.(context);
    await userEvent.keyboard("{Enter}");
    await expect(within(context.canvasElement).getByTestId("file-viewer-text")).toHaveAttribute(
      "data-highlighted-line",
      "3"
    );
  },
};

/** The opened line: a tint and an edge beside its number, clear among the quiet ones. */
export const TargetLine: Story = { args: { line: 5 } };

export const TargetLineLight: Story = { ...TargetLine, globals: { theme: "light" } };

export const Binary: Story = {
  args: { path: "docs/diagram.bin" },
  beforeEach: withDesktopTargets,
};

export const BinaryLight: Story = { ...Binary, globals: { theme: "light" } };

export const BinaryNarrow: Story = { ...Binary, args: { ...Binary.args, width: 420 } };

/** A browser tab has no desktop targets, so Download is the one way out. */
export const BinaryInBrowser: Story = { args: { path: "docs/diagram.bin" } };

export const ImageTooLarge: Story = {
  args: { path: POSTER_PATH },
  beforeEach: withDesktopTargets,
};

export const ImageTooLargeLight: Story = { ...ImageTooLarge, globals: { theme: "light" } };

export const NotFound: Story = { args: { path: GONE_PATH } };

export const NotFoundLight: Story = { ...NotFound, globals: { theme: "light" } };

export const TruncatedNarrow: Story = { args: { path: "README.md", width: 420 } };

export const TransparentImage: Story = { args: { path: BADGE_PATH } };

export const TransparentImageLight: Story = { ...TransparentImage, globals: { theme: "light" } };
