import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, HttpResponse } from "msw";
import { useState } from "react";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { CodeHighlightPoolProvider } from "@compozy/ui";
import { createCodeHighlightWorker } from "@compozy/ui/lib/code-highlight-worker";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import type { CompozyShellBridge } from "@/systems/os";

import type { FilesRootRef } from "../../adapters/files-api";
import {
  DEFAULT_FILES_SEARCH_OPTIONS,
  filesRootKey,
  filesSearchPrefsStore,
} from "../../hooks/use-files-search-prefs";
import { filesTreePrefsStore, filesTreeRootKey } from "../../hooks/use-files-tree-prefs";
import {
  fileViewerTarget,
  outsideViewerTarget,
  type FileViewerTarget,
} from "../../lib/file-viewer-target";
import {
  filesRootFixture,
  sessionFilesHandlers,
  sessionFilesRootUnavailableHandlers,
} from "../../mocks/files-handlers";
import { FilesExplorer } from "../files-explorer";
import { GoToFileBox } from "../go-to-file-box";

const ROOT: FilesRootRef = { kind: "session", workspaceId: "ws_alpha", sessionId: "sess-files" };

/** The saved tree of the story root: which folders open with it, and Show ignored. */
function treePrefs(expanded: string[], showIgnored = true) {
  filesTreePrefsStore.trigger.changed({
    key: filesTreeRootKey(ROOT),
    patch: { expanded, showIgnored },
  });
}

const CHANGED_FOLDERS = ["internal/", "internal/projectfiles/"];

/** The desktop shell's targets, so Open in shows as in the desktop app. */
function withDesktopTargets() {
  const targets = [
    { id: "cursor", label: "Cursor", kind: "editor", supportsLine: true },
    { id: "zed", label: "Zed", kind: "editor", supportsLine: true },
    { id: "default", label: "Default app", kind: "default", supportsLine: false },
    { id: "ghostty", label: "Ghostty", kind: "terminal", supportsLine: false },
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

function treeRow(canvasElement: HTMLElement, path: string): HTMLElement {
  const root = canvasElement.querySelector("file-tree-container")?.shadowRoot;
  const row = root?.querySelector<HTMLElement>(`[data-type="item"][data-item-path="${path}"]`);
  if (!row) throw new Error(`Expected the row ${path}`);
  return row;
}

function Explorer({ initial }: { initial: FileViewerTarget | null }) {
  const [target, setTarget] = useState(initial);
  return (
    <CodeHighlightPoolProvider workerFactory={createCodeHighlightWorker}>
      <div className="flex h-[620px] w-full flex-col border border-line bg-canvas">
        <FilesExplorer
          root={ROOT}
          target={target}
          onOpenFile={(path, line, find) => setTarget(fileViewerTarget(path, line, find))}
        />
      </div>
    </CodeHighlightPoolProvider>
  );
}

/**
 * The project files explorer (`_uiux.md` S3/S4): the lazy tree and the read-only viewer with
 * every truthful state. Session Review panel's Files tab and the Files app compose it.
 */
const meta = {
  title: "systems/files/components/FilesExplorer",
  component: Explorer,
  parameters: { layout: "fullscreen", ...storybookMswParameters({ files: sessionFilesHandlers }) },
  args: { initial: null },
  beforeEach: () => treePrefs([]),
} satisfies Meta<typeof Explorer>;

export default meta;
type Story = StoryObj<typeof meta>;

export const NoSelection: Story = {};

/**
 * The tree as it was left: its folders come back open. Only the status letter has colour, a
 * folder keeps a small dot, and an ignored name is dim.
 */
export const ExpandedTree: Story = {
  args: { initial: fileViewerTarget("go.mod") },
  beforeEach: () => treePrefs([...CHANGED_FOLDERS, "docs/", "web/", "web/src/"]),
};

export const ExpandedTreeLight: Story = { ...ExpandedTree, globals: { theme: "light" } };

export const NarrowTree: Story = {
  ...ExpandedTree,
  decorators: [
    Story => (
      <div className="w-[420px] max-w-full">
        <Story />
      </div>
    ),
  ],
};

export const NarrowTreeLight: Story = { ...NarrowTree, globals: { theme: "light" } };

async function typeFilter(canvasElement: HTMLElement, text: string) {
  const canvas = within(canvasElement);
  await waitFor(() => treeRow(canvasElement, "README.md"));
  await userEvent.type(canvas.getByTestId("files-filter"), text);
  return canvas;
}

/** A name in a folder that the tree has not listed. */
export const FilterOtherFolders: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    await typeFilter(canvasElement, "main");
    await waitFor(() => expect(treeRow(canvasElement, "web/src/main.tsx")).toBeVisible());
  },
};

export const FilterOtherFoldersLight: Story = {
  ...FilterOtherFolders,
  globals: { theme: "light" },
};

export const FilterSearching: Story = {
  tags: ["play-fn"],
  parameters: storybookMswParameters({
    files: [
      compozyApiMock.get(
        "/api/workspaces/{workspace_id}/sessions/{session_id}/files/find",
        async () => {
          await delay("infinite");
          return HttpResponse.error();
        }
      ),
      ...sessionFilesHandlers,
    ],
  }),
  play: async ({ canvasElement }) => {
    const canvas = await typeFilter(canvasElement, "main");
    await expect(await canvas.findByText("Searching other folders…")).toBeVisible();
  },
};

export const FilterNoMatch: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = await typeFilter(canvasElement, "zzz");
    await expect(await canvas.findByText("No files match")).toBeVisible();
  },
};

async function openViewMenu(canvasElement: HTMLElement) {
  await userEvent.click(await within(canvasElement).findByTestId("files-view-menu"));
  const body = within(canvasElement.ownerDocument.body);
  await body.findByTestId("files-changed-only");
  return body;
}

async function showChangedOnly(canvasElement: HTMLElement) {
  await waitFor(() => treeRow(canvasElement, "README.md"));
  const body = await openViewMenu(canvasElement);
  await userEvent.click(body.getByTestId("files-changed-only"));
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(body.queryByTestId("files-changed-only")).toBeNull());
}

/** Changed only keeps each change and the folders above it; "…" shows that files are hidden. */
export const ChangedOnly: Story = {
  tags: ["play-fn"],
  beforeEach: () => treePrefs(CHANGED_FOLDERS),
  play: async ({ canvasElement }) => {
    await showChangedOnly(canvasElement);
    await waitFor(() =>
      expect(treeRow(canvasElement, "internal/projectfiles/reader.go")).toBeVisible()
    );
    await expect(() => treeRow(canvasElement, "README.md")).toThrow();
    await expect(within(canvasElement).getByTestId("files-view-menu")).toHaveAttribute(
      "data-active",
      "true"
    );
  },
};

export const ChangedOnlyLight: Story = { ...ChangedOnly, globals: { theme: "light" } };

export const ChangedOnlyEmpty: Story = {
  tags: ["play-fn"],
  parameters: storybookMswParameters({
    files: [
      compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}/files/entries", () =>
        HttpResponse.json({
          root: filesRootFixture,
          path: "",
          entries: [{ name: "README.md", path: "README.md", kind: "file", size: 4_812 }],
          truncated: false,
        })
      ),
      ...sessionFilesHandlers,
    ],
  }),
  play: async ({ canvasElement }) => {
    await showChangedOnly(canvasElement);
    await expect(await within(canvasElement).findByText("No changed files")).toBeVisible();
  },
};

/** What the tree shows, Refresh, and the shared file menu for the root folder. */
export const ViewMenu: Story = {
  tags: ["play-fn"],
  beforeEach: () => {
    treePrefs(CHANGED_FOLDERS);
    return withDesktopTargets();
  },
  play: async ({ canvasElement }) => {
    const body = await openViewMenu(canvasElement);
    await expect(body.getByTestId("files-show-ignored")).toHaveAttribute("aria-checked", "true");
    await expect(body.getByTestId("files-refresh")).toBeVisible();
  },
};

export const ViewMenuLight: Story = { ...ViewMenu, globals: { theme: "light" } };

/** The one file menu on a text file, with its copy group and the desktop ways out. */
export const RowMenu: Story = {
  tags: ["play-fn"],
  beforeEach: () => {
    treePrefs(CHANGED_FOLDERS);
    return withDesktopTargets();
  },
  play: async ({ canvasElement }) => {
    await waitFor(() => treeRow(canvasElement, "go.mod"));
    const row = treeRow(canvasElement, "go.mod");
    const box = row.getBoundingClientRect();
    row.dispatchEvent(
      new MouseEvent("contextmenu", {
        bubbles: true,
        composed: true,
        cancelable: true,
        clientX: box.left + 24,
        clientY: box.top + box.height / 2,
      })
    );
    const menu = await within(canvasElement.ownerDocument.body).findByRole("menu");
    await expect(
      await within(menu).findByRole("menuitem", { name: /^Copy relative path/ })
    ).toBeVisible();
  },
};

export const RowMenuLight: Story = { ...RowMenu, globals: { theme: "light" } };

/** The bands keep their size and controls while the root lists. */
export const TreeLoading: Story = {
  parameters: storybookMswParameters({
    files: [
      compozyApiMock.get(
        "/api/workspaces/{workspace_id}/sessions/{session_id}/files/entries",
        async () => {
          await delay("infinite");
          return HttpResponse.error();
        }
      ),
      ...sessionFilesHandlers,
    ],
  }),
};

export const TreeError: Story = {
  parameters: storybookMswParameters({
    files: [
      compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}/files/entries", () =>
        HttpResponse.json(
          { code: "files_internal", error: "The folder could not be read." },
          { status: 500 }
        )
      ),
      ...sessionFilesHandlers,
    ],
  }),
};

let refreshFails = false;

/** A refresh that failed: the last loaded tree stays, with a note under it. */
export const TreeStale: Story = {
  tags: ["play-fn"],
  parameters: storybookMswParameters({
    files: [
      compozyApiMock.get("/api/workspaces/{workspace_id}/sessions/{session_id}/files/entries", () =>
        refreshFails
          ? HttpResponse.json(
              { code: "files_internal", error: "The folder could not be read." },
              { status: 500 }
            )
          : undefined
      ),
      ...sessionFilesHandlers,
    ],
  }),
  beforeEach: () => {
    refreshFails = false;
    treePrefs(CHANGED_FOLDERS);
  },
  play: async ({ canvasElement }) => {
    await waitFor(() => treeRow(canvasElement, "internal/projectfiles/reader.go"));
    refreshFails = true;
    const body = await openViewMenu(canvasElement);
    await userEvent.click(body.getByTestId("files-refresh"));
    await expect(await within(canvasElement).findByTestId("files-tree-stale")).toBeVisible();
    await expect(treeRow(canvasElement, "README.md")).toBeVisible();
  },
};

export const TreeStaleLight: Story = { ...TreeStale, globals: { theme: "light" } };

export const TextAtLine: Story = { args: { initial: fileViewerTarget("web/src/main.tsx", 12) } };

export const LinePastEnd: Story = {
  args: { initial: fileViewerTarget("web/src/main.tsx", 420) },
};

export const Truncated: Story = { args: { initial: fileViewerTarget("README.md") } };

export const SensitiveGate: Story = { args: { initial: fileViewerTarget(".env") } };

export const Image: Story = { args: { initial: fileViewerTarget("docs/logo.png") } };

export const Binary: Story = { args: { initial: fileViewerTarget("docs/diagram.bin") } };

export const NotFound: Story = { args: { initial: fileViewerTarget("internal/gone.go") } };

export const OutsideProject: Story = { args: { initial: outsideViewerTarget("/tmp/report.md") } };

export const RootUnavailable: Story = {
  parameters: storybookMswParameters({ files: sessionFilesRootUnavailableHandlers }),
};

export const TextAtLineLight: Story = {
  args: { initial: fileViewerTarget("web/src/main.tsx", 12) },
  globals: { theme: "light" },
};

export const SensitiveGateLight: Story = {
  args: { initial: fileViewerTarget(".env") },
  globals: { theme: "light" },
};

/** The two Markdown files served by sessionFilesHandlers, with matches in source order. */
const markdownSearch = compozyApiMock.get(
  "/api/workspaces/{workspace_id}/sessions/{session_id}/files/search",
  () =>
    HttpResponse.json({
      root: filesRootFixture,
      engine: "git",
      query: {
        pattern: "file",
        case_sensitive: false,
        whole_word: false,
        regex: false,
        include: ["**/*.md"],
        exclude: [],
      },
      files: [
        {
          path: "docs/guide.md",
          matches: [
            {
              line: 2,
              column: 8,
              text: "title: File explorer guide",
              text_offset: 0,
              ranges: [[7, 11]],
            },
            { line: 4, column: 3, text: "# File explorer", text_offset: 0, ranges: [[2, 6]] },
          ],
        },
        {
          path: "README.md",
          matches: [
            {
              line: 3,
              column: 32,
              text: "The first megabyte of a larger file.",
              text_offset: 0,
              ranges: [[31, 35]],
            },
          ],
        },
      ],
      sensitive_excluded: 1,
      timed_out: false,
      truncated: false,
      totals: { matches: 3, files: 2 },
    })
);

export const SearchResults: Story = {
  tags: ["play-fn"],
  parameters: storybookMswParameters({ files: [...sessionFilesHandlers, markdownSearch] }),
  beforeEach: () => {
    const key = filesRootKey(ROOT);
    const previous = filesSearchPrefsStore.getSnapshot().context.byRoot[key]?.options;
    filesSearchPrefsStore.trigger.optionsChanged({
      key,
      patch: { ...DEFAULT_FILES_SEARCH_OPTIONS, showGlobs: true, include: "**/*.md" },
    });
    return () => {
      filesSearchPrefsStore.trigger.optionsChanged({
        key,
        patch: previous ?? DEFAULT_FILES_SEARCH_OPTIONS,
      });
    };
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByTestId("files-pane-search"));
    await userEvent.type(await canvas.findByTestId("files-search-input"), "file{Enter}");
    const results = await canvas.findByRole("listbox", { name: "Search results" });
    await within(results).findAllByRole("option");
    results.focus();
    await userEvent.keyboard("{ArrowDown}{ArrowDown}");
    await waitFor(async () => {
      await expect(canvas.getByTestId("viewer-find-count")).toHaveTextContent("2 of 2");
      const selected = within(results).getByRole("option", { selected: true });
      await expect(selected).toHaveAttribute("data-line", "4");
      await expect(results).toHaveAttribute("aria-activedescendant", selected.id);
      await expect(results).toHaveFocus();
    });

    const header = within(canvas.getByTestId("file-viewer-header"));
    const directory = header.getByText("docs").getBoundingClientRect();
    const file = header.getByText("guide.md").getBoundingClientRect();
    await expect(directory.right).toBeLessThanOrEqual(file.left);
    const include = canvas.getByTestId("files-search-include");
    await expect(include).toHaveValue("**/*.md");
    await expect(getComputedStyle(include).direction).toBe("ltr");
    await expect(getComputedStyle(canvas.getByText("2 of 2")).direction).toBe("ltr");
    const match = within(results).getByRole("option", { selected: true });
    await expect(match).toHaveTextContent("# File explorer");
    await expect(getComputedStyle(within(match).getByText("File")).direction).toBe("ltr");
    const source = canvas
      .getByTestId("file-viewer-text")
      .querySelector('[data-slot="code-viewer-source"]');
    if (!source) throw new Error("Expected the Markdown source");
    await expect(getComputedStyle(source).direction).toBe("ltr");
  },
};

export const RightToLeftSearchResults: Story = {
  ...SearchResults,
  decorators: [
    Story => (
      <div dir="rtl">
        <Story />
      </div>
    ),
  ],
};

export const NarrowSearchResults: Story = {
  ...SearchResults,
  decorators: [
    Story => (
      <div className="w-[460px] max-w-full">
        <Story />
      </div>
    ),
  ],
};

export const RecentFiles: Story = {
  render: () => (
    <div className="relative h-56 w-80 max-w-full bg-canvas">
      <GoToFileBox
        root={ROOT}
        recent={[
          "web/src/components/customer-experience-internationalization.tsx",
          "web/src/preview/customer-experience-internationalization.tsx",
          "packages/ui/src/index.ts",
          "web/src/index.ts",
        ]}
        onClose={fn()}
        onOpenFile={fn()}
        onRevealFolder={fn()}
      />
    </div>
  ),
};
