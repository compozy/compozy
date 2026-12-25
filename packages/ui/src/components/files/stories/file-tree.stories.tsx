import type { Meta, StoryObj } from "@storybook/react-vite";
import * as React from "react";
import { expect, fn, waitFor, within } from "storybook/test";

import { DropdownMenuItem, DropdownMenuSeparator } from "../../dropdown-menu";
import { Empty } from "../../empty";
import { FileTree, type FileTreeDecorations, type FileTreeProps } from "../file-tree";
import { CHANGED_PATHS, CHILD_LISTINGS, DEEP_CHANGED_PATHS, ROOT_LISTING } from "./files-fixtures";

const meta: Meta<typeof FileTree> = {
  title: "components/files/FileTree",
  component: FileTree,
  // The frame below is the sunken panel the Files explorer uses.
  args: { surface: "sunken" },
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Virtualized, keyboard-driven file tree over `@pierre/trees`. Paths are flat (`dir/` for directories); a lazy explorer starts closed and feeds children through `paths` after `onExpand`. Decorations carry git status, `+N −M`, sensitive, and symlink marks; unknown status renders no badge.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="h-[420px] w-[300px] bg-sunken p-1">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

const LISTING_DELAY_MS = 450;

function treeRow(canvasElement: HTMLElement, path: string): HTMLElement | null {
  const root = canvasElement.querySelector("file-tree-container")?.shadowRoot;
  return root?.querySelector<HTMLElement>(`[data-type="item"][data-item-path="${path}"]`) ?? null;
}

/** The message takes the first row's place, and no row shows behind it. */
async function expectMessageInsteadOfTree(canvasElement: HTMLElement, message: string) {
  const text = await within(canvasElement).findByText(message);
  await expect(text).toBeVisible();
  const host = canvasElement.querySelector<HTMLElement>("file-tree-container");
  await expect(host).not.toBeVisible();
  const slot = text.closest('[data-slot^="file-tree-"]');
  await expect(slot?.getBoundingClientRect().top).toBe(host?.getBoundingClientRect().top);
}

const explorerDecorations: FileTreeDecorations = {
  "node_modules/": { status: "ignored" },
  ".env": { sensitive: true },
  "go.mod": { status: "modified" },
  "internal/projectfiles/reader.go": { status: "modified" },
  "internal/projectfiles/status.go": { status: "untracked" },
  "internal/api/files.go": { status: "added" },
  "web/src/main.tsx": { symlink: true },
  // Unloaded until expanded; the daemon's listing says something below it changed.
  "web/": { containsChanges: true },
};

function LazyExplorer({
  onExpand,
  onSelect,
  surface,
}: {
  onExpand?: (dir: string) => void;
  onSelect?: FileTreeProps["onSelect"];
  surface?: FileTreeProps["surface"];
}) {
  const [paths, setPaths] = React.useState<string[]>(ROOT_LISTING);
  const [loading, setLoading] = React.useState<string[]>([]);
  const [selected, setSelected] = React.useState<string | null>(null);
  return (
    <FileTree
      aria-label="Project files"
      className="h-full"
      surface={surface}
      paths={paths}
      loadingPaths={loading}
      decorations={explorerDecorations}
      selectedPath={selected}
      onSelect={(path, clicks) => {
        setSelected(path);
        onSelect?.(path, clicks);
      }}
      onExpand={dir => {
        onExpand?.(dir);
        setLoading(current => [...current, dir]);
        window.setTimeout(() => {
          setPaths(current => [...current, ...(CHILD_LISTINGS[dir] ?? [])]);
          setLoading(current => current.filter(path => path !== dir));
        }, LISTING_DELAY_MS);
      }}
    />
  );
}

export const LazyExplorerTree: Story = {
  name: "Lazy explorer",
  tags: ["play-fn"],
  args: { onExpand: fn(), onSelect: fn() },
  render: args => (
    <LazyExplorer onExpand={args.onExpand} onSelect={args.onSelect} surface={args.surface} />
  ),
  parameters: {
    docs: {
      description: {
        story:
          "Closed directories load on first expand: the row shows a spinner while its listing is in flight, ignored folders dim, `.env` carries the sensitive lock, and changed rows carry badges with a dot on their ancestors.",
      },
    },
  },
  play: async ({ args, canvasElement }) => {
    await waitFor(() => expect(treeRow(canvasElement, "internal/")).not.toBeNull());
    treeRow(canvasElement, "internal/")?.click();
    await waitFor(() => expect(args.onExpand).toHaveBeenCalledWith("internal/"));
    await waitFor(() => expect(treeRow(canvasElement, "internal/projectfiles/")).not.toBeNull());
    treeRow(canvasElement, "internal/")?.click();
    treeRow(canvasElement, "internal/")?.click();
    await expect(args.onExpand).toHaveBeenCalledTimes(1);
  },
};

const changeDecorations: FileTreeDecorations = {
  "internal/projectfiles/reader.go": { status: "modified", additions: 42, deletions: 7 },
  "internal/projectfiles/roots.go": { status: "conflicted", additions: 3, deletions: 3 },
  "internal/api/files.go": { status: "added", additions: 128, deletions: 0 },
  "web/src/main.tsx": { status: "renamed", additions: 1, deletions: 1 },
  "docs/old.md": { status: "deleted", additions: 0, deletions: 64 },
};

export const ChangedFiles: Story = {
  name: "Changed files",
  tags: ["play-fn"],
  args: {
    "aria-label": "Changed files",
    paths: CHANGED_PATHS,
    initialExpansion: "open",
    decorations: changeDecorations,
    selectedPath: "internal/projectfiles/reader.go",
  },
  parameters: {
    docs: {
      description: {
        story:
          "The Changes sidebar shape: every changed path up front, expanded, with per-file `+N −M`, a destructive `C` for conflicts in the lane of the status letters, and status badges.",
      },
    },
  },
  play: async ({ canvasElement }) => {
    await waitFor(() =>
      expect(treeRow(canvasElement, "internal/projectfiles/roots.go")).not.toBeNull()
    );
    const conflict = treeRow(canvasElement, "internal/projectfiles/roots.go")?.querySelector(
      '[data-item-section="decoration"] > span > span:last-child'
    );
    const lane = treeRow(canvasElement, "internal/projectfiles/reader.go")?.querySelector(
      '[data-item-section="git"]'
    );
    await expect(conflict).toHaveTextContent("C");
    await expect(conflict?.getBoundingClientRect().left).toBeCloseTo(
      lane?.getBoundingClientRect().left ?? Number.NaN,
      0
    );
  },
};

const deepDecorations: FileTreeDecorations = Object.fromEntries(
  DEEP_CHANGED_PATHS.filter(path => !path.endsWith("/")).map((path, index) => [
    path,
    path.endsWith(".png")
      ? { status: "untracked", additions: 0, deletions: 0 }
      : {
          status: index % 2 === 0 ? "added" : "modified",
          additions: 24 * (index + 1),
          deletions: index,
        },
  ])
);

const deepChangedArgs = {
  "aria-label": "Changed files",
  paths: DEEP_CHANGED_PATHS,
  initialExpansion: "open",
  decorations: deepDecorations,
  selectedPath:
    "packages/frontend/proto/review/admin-billing-customer-detail/admin-billing-customer-detail.proto.tsx",
} satisfies Story["args"];

export const DeepChangedFiles: Story = {
  name: "Deep changed files",
  args: deepChangedArgs,
  parameters: {
    docs: {
      description: {
        story:
          "A change set six to eight levels deep with long, look-alike names (#1480). Single-child directory chains collapse into one `a / b / c` row, the indent stays bounded, a long name keeps its extension behind one clean ellipsis, and the counts and status sit in their own trailing lanes.",
      },
    },
  },
};

export const DeepChangedFilesNarrow: Story = {
  name: "Deep changed files, narrow",
  args: deepChangedArgs,
  decorators: [
    Story => (
      <div className="h-full w-[200px]">
        <Story />
      </div>
    ),
  ],
};

export const FilterWithoutMatches: Story = {
  name: "Filter without matches",
  tags: ["play-fn"],
  args: {
    "aria-label": "Project files",
    paths: CHANGED_PATHS,
    initialExpansion: "open",
    filter: "zzz",
    filterEmpty: (
      <p className="px-3 py-2 text-small-body text-muted-foreground">No loaded files match</p>
    ),
  },
  play: async ({ canvasElement }) => {
    await expectMessageInsteadOfTree(canvasElement, "No loaded files match");
  },
};

export const EmptyFolder: Story = {
  name: "Empty folder",
  tags: ["play-fn"],
  args: {
    "aria-label": "Project files",
    paths: [],
    empty: <Empty size="compact" title="This folder is empty" />,
  },
  play: async ({ canvasElement }) => {
    await expectMessageInsteadOfTree(canvasElement, "This folder is empty");
  },
};

const statusArgs = {
  "aria-label": "Project files",
  paths: [
    "docs/",
    "docs/old.md",
    "docs/guide.md",
    "node_modules/",
    "src/",
    "src/added.ts",
    "src/conflict.ts",
    "src/modified.ts",
    "src/new.ts",
    "src/renamed.ts",
    ".env",
    "package.json",
    "README.md",
  ],
  initialExpansion: "open",
  selectedPath: "src/modified.ts",
  decorations: {
    "docs/old.md": { status: "deleted" },
    "node_modules/": { status: "ignored" },
    "src/added.ts": { status: "added" },
    "src/conflict.ts": { status: "conflicted" },
    "src/modified.ts": { status: "modified" },
    "src/new.ts": { status: "untracked" },
    "src/renamed.ts": { status: "renamed" },
    ".env": { sensitive: true },
  },
} satisfies Story["args"];

export const RowStates: Story = {
  name: "Row states",
  tags: ["play-fn"],
  args: statusArgs,
  parameters: {
    docs: {
      description: {
        story:
          "Only the status letter has colour: a name keeps its ink, a deleted name is struck, and an ignored name is dim. The open file has a quiet fill. The ring is for the row that the keyboard focuses.",
      },
    },
  },
  play: async ({ canvasElement }) => {
    await waitFor(() => expect(treeRow(canvasElement, "src/modified.ts")).not.toBeNull());
    // Focus is not a choice: the open file keeps its fill while the ring sits on another row.
    treeRow(canvasElement, "src/new.ts")?.focus();
    await expect(treeRow(canvasElement, "src/modified.ts")).toHaveAttribute(
      "aria-selected",
      "true"
    );
  },
};

export const RowStatesLight: Story = { ...RowStates, globals: { theme: "light" } };

export const ChangedFilesLight: Story = { ...ChangedFiles, globals: { theme: "light" } };

export const RowMenu: Story = {
  name: "Row menu",
  tags: ["play-fn"],
  args: {
    "aria-label": "Project files",
    paths: CHANGED_PATHS,
    initialExpansion: "open",
    rowMenu: (item, { close }) => (
      <>
        <DropdownMenuItem onClick={close}>Copy path</DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={close}>Open in Cursor</DropdownMenuItem>
        <DropdownMenuItem onClick={close}>
          {item.kind === "directory" ? "Reveal folder in Finder" : "Reveal in Finder"}
        </DropdownMenuItem>
      </>
    ),
  },
  parameters: {
    docs: {
      description: {
        story:
          "Right-click a row, or press Shift+F10 on a focused row, to open its menu. The consumer returns `DropdownMenu` items; the tree anchors them at the row.",
      },
    },
  },
  play: async ({ canvasElement }) => {
    await waitFor(() => expect(treeRow(canvasElement, "docs/old.md")).not.toBeNull());
    const row = treeRow(canvasElement, "docs/old.md");
    const box = row?.getBoundingClientRect();
    row?.dispatchEvent(
      new MouseEvent("contextmenu", {
        bubbles: true,
        composed: true,
        cancelable: true,
        clientX: (box?.left ?? 0) + 24,
        clientY: (box?.top ?? 0) + (box?.height ?? 0) / 2,
      })
    );
    await waitFor(() =>
      expect(canvasElement.ownerDocument.querySelector('[role="menu"]')).not.toBeNull()
    );
  },
};
