import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, HttpResponse } from "msw";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

import { fileViewerTarget, outsideViewerTarget } from "../../lib/file-viewer-target";
import {
  filesRootFixture,
  sessionFilesHandlers,
  sessionFilesRootUnavailableHandlers,
} from "../../mocks/files-handlers";
import { ExplorerStoryHarness } from "./files-explorer-story-harness";
import { treePrefs, treeRow, withDesktopTargets } from "./files-story-helpers";

const CHANGED_FOLDERS = ["internal/", "internal/projectfiles/"];

/**
 * The project files explorer (`_uiux.md` S3/S4): the lazy tree and the read-only viewer with
 * every truthful state. Session Review panel's Files tab and the Files app compose it.
 */
const meta = {
  title: "systems/files/components/FilesExplorer",
  component: ExplorerStoryHarness,
  parameters: { layout: "fullscreen", ...storybookMswParameters({ files: sessionFilesHandlers }) },
  args: { initial: null },
  beforeEach: () => treePrefs([]),
} satisfies Meta<typeof ExplorerStoryHarness>;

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

/** With no room for three buttons, Collapse all is in the "…" menu, and only there. */
export const NarrowTree: Story = {
  ...ExpandedTree,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const body = await openViewMenu(canvasElement);
    await expect(await body.findByRole("menuitem", { name: "Collapse all" })).toBeVisible();
    await expect(body.queryByTestId("files-collapse-all")).toBeNull();
    await userEvent.keyboard("{Escape}");
  },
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
    await expect(canvasElement.querySelector("file-tree-container")).not.toBeVisible();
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
    await expect(canvasElement.querySelector("file-tree-container")).not.toBeVisible();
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
