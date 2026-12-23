import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { Topbar, TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";

import { storybookMswParameters } from "@/storybook/msw";
import { storyWorkspaceIds, storyWorkspaceNames } from "@/storybook/fintech-scenario";

import { FilesAddToChatContext } from "../../contexts/files-add-to-chat-context";
import { fileViewerModeStore } from "../../hooks/use-file-viewer-mode";
import { filesAppPlaceStore } from "../../hooks/use-files-app-place";
import { recordRecentFile } from "../../hooks/use-files-search-prefs";
import type { FilesTab } from "../../lib/files-place";
import { filesTreePrefsStore, filesTreeRootKey } from "../../hooks/use-files-tree-prefs";
import type { HtmlPreviewWidth } from "../../lib/html-preview";
import {
  filePreviewFailedHandlers,
  filePreviewRefusedHandlers,
  workspaceFilesHandlers,
} from "../../mocks/files-handlers";
import { FilesRootPicker } from "../files-app-pickers";
import { FilesAppWindow } from "../files-app-window";
import { treeRow, withDesktopTargets } from "./files-story-helpers";

const WORKSPACE_ID = storyWorkspaceIds.hq;

/** The tree saves its open folders, so one story's reveal must not open them in the next. */
function resetTree() {
  filesTreePrefsStore.trigger.changed({
    key: filesTreeRootKey({ kind: "workspace", workspaceId: WORKSPACE_ID }),
    patch: { expanded: [], showIgnored: true },
  });
}

function placeFile(path: string | null) {
  resetTree();
  filesAppPlaceStore.trigger.placed({
    workspaceId: WORKSPACE_ID,
    place: { worktreeId: null, path },
  });
}

/** Opens `tabs` with `path` on screen. Kept tabs are upright; the preview tab is in italics. */
function placeTabs(path: string | null, tabs: readonly FilesTab[]) {
  resetTree();
  filesAppPlaceStore.trigger.placed({
    workspaceId: WORKSPACE_ID,
    place: { worktreeId: null, path, roots: { "": { tabs } } },
  });
}

const OPEN_TABS: readonly FilesTab[] = [
  { path: "go.mod", kept: true },
  { path: "internal/projectfiles/reader.go", kept: true },
  { path: "docs/guide.md", kept: true },
  { path: "web/src/main.tsx", kept: false },
];

function openRecentFiles() {
  for (const path of ["docs/guide.md", "internal/projectfiles/status.go", "web/src/main.tsx"]) {
    recordRecentFile(`workspace:${WORKSPACE_ID}:`, path);
  }
}

/** Opens the HTML fixture as a page at one of the remembered layout widths. */
function placePage(width: HtmlPreviewWidth) {
  fileViewerModeStore.trigger.modeChosen({ kind: "html", mode: "preview" });
  fileViewerModeStore.trigger.htmlWidthChosen({ width });
  placeFile("docs/page.html");
}

/** Stands in for the OS tab strip: the only place that names the open file. */
function FilesWindowTab() {
  const label = useTopbarSlotValue()?.tabLabel ?? "Files";
  return (
    <div
      data-testid="files-story-tab"
      className="truncate px-4 py-2 text-body font-medium text-muted-foreground"
    >
      {label}
    </div>
  );
}

/** The Files window as the OS frame renders it: its tab, then the shared head row over the app body. */
function FilesWindowFrame({ width }: { width: number }) {
  return (
    <TopbarSlotProvider>
      <FilesWindowTab />
      <div
        className="flex h-[560px] flex-col overflow-hidden rounded-lg border border-line bg-canvas"
        style={{ width }}
      >
        <Topbar title="Files" />
        <div className="min-h-0 flex-1">
          <FilesAppWindow workspaceId={WORKSPACE_ID} onSwitchProject={() => {}} />
        </div>
      </div>
    </TopbarSlotProvider>
  );
}

/**
 * The Files OS app window (`_uiux.md` S6). One head row: the Files identity, then the project and
 * root pickers. Only the tab names the open file, else the project.
 */
const meta = {
  title: "systems/files/components/FilesAppWindow",
  component: FilesWindowFrame,
  parameters: { layout: "centered" },
  args: { width: 960 },
} satisfies Meta<typeof FilesWindowFrame>;

export default meta;
type Story = StoryObj<typeof meta>;

export const ProjectTitle: Story = {
  tags: ["play-fn"],
  beforeEach: () => placeFile(null),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await waitFor(() =>
      expect(canvas.getByTestId("files-story-tab")).toHaveTextContent(storyWorkspaceNames.hq)
    );
    await expect(canvas.getByTestId("topbar-title-text")).toHaveTextContent("Files");
    const context = canvasElement.querySelector('[data-slot="topbar-context"]');
    await expect(context?.querySelector('[data-testid="files-project-switcher"]')).not.toBeNull();
  },
};

export const OpenFileTitle: Story = {
  tags: ["play-fn"],
  beforeEach: () => placeFile("web/src/main.tsx"),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await waitFor(() =>
      expect(canvas.getByTestId("files-story-tab")).toHaveTextContent("main.tsx")
    );
    await expect(canvas.getByTestId("topbar-title-text")).toHaveTextContent("Files");
  },
};

export const OpenFileTitleLight: Story = {
  ...OpenFileTitle,
  globals: { theme: "light" },
};

export const Narrow: Story = {
  args: { width: 460 },
  beforeEach: () => placeFile("web/src/main.tsx"),
};

export const NarrowLight: Story = { ...Narrow, globals: { theme: "light" } };

/** Two or more open files show one quiet row of tabs. The lines under both heads meet. */
export const Tabs: Story = {
  tags: ["play-fn"],
  beforeEach: () => placeTabs("internal/projectfiles/reader.go", OPEN_TABS),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findAllByTestId("files-tab")).toHaveLength(4);
    const preview = canvas.getByRole("tab", { name: "main.tsx, preview" });
    await userEvent.dblClick(preview);
    await expect(canvas.getByRole("tab", { name: "main.tsx" })).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(canvas.getByTestId("files-story-tab")).toHaveTextContent("main.tsx");
    const tree = await canvas.findByTestId("files-tree");
    const header = canvas.getByTestId("file-viewer-header");
    await expect(
      Math.abs(tree.getBoundingClientRect().top - header.getBoundingClientRect().bottom)
    ).toBeLessThan(1);
    await userEvent.click(canvas.getByRole("button", { name: "Back" }));
    await expect(canvas.getByRole("tab", { name: "reader.go" })).toHaveAttribute(
      "aria-selected",
      "true"
    );
    await expect(canvas.getByRole("button", { name: "Forward" })).toBeEnabled();
  },
};

export const TabsLight: Story = { ...Tabs, globals: { theme: "light" } };

/** The tabs reach their minimum width, then the row scrolls and fades at its edges. */
export const TabsNarrow: Story = {
  args: { width: 420 },
  beforeEach: () => placeTabs("web/src/main.tsx", OPEN_TABS),
};

export const TabsNarrowLight: Story = { ...TabsNarrow, globals: { theme: "light" } };

/** A deleted file keeps its tab, and equal names show the folder that tells them apart. */
export const TabsMissingAndEqualNames: Story = {
  tags: ["play-fn"],
  beforeEach: () =>
    placeTabs("docs/deleted.md", [
      { path: "web/README.md", kept: true },
      { path: "docs/deleted.md", kept: true },
      { path: "README.md", kept: true },
    ]),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(
      await canvas.findByRole("tab", { name: "deleted.md, File not found" })
    ).toBeVisible();
    await expect(canvas.getByRole("tab", { name: /README.md, web/ })).toBeVisible();
  },
};

/**
 * The one file menu as the Files window gives it in the desktop app: a known root path, Add to
 * chat, tabs and the Open in targets.
 */
export const RowMenu: Story = {
  tags: ["play-fn"],
  decorators: [
    Story => (
      <FilesAddToChatContext value={fn()}>
        <Story />
      </FilesAddToChatContext>
    ),
  ],
  beforeEach: () => {
    placeFile("web/src/main.tsx");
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
    for (const name of [
      "Open in new tab",
      "Add to chat",
      /^Copy relative path/,
      /^Copy absolute path/,
    ]) {
      await expect(await within(menu).findByRole("menuitem", { name })).toBeVisible();
    }
  },
};

export const RowMenuLight: Story = { ...RowMenu, globals: { theme: "light" } };

/** No open file: the recent files, the changed files, and the way to any other file. */
export const Start: Story = {
  tags: ["play-fn"],
  beforeEach: () => {
    openRecentFiles();
    placeFile(null);
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const changed = await canvas.findByRole("region", { name: "Changed files" });
    await expect(await within(changed).findByRole("button", { name: /status.go/ })).toBeVisible();
    await expect(canvas.getByRole("region", { name: "Recent files" })).toBeVisible();
  },
};

export const StartLight: Story = { ...Start, globals: { theme: "light" } };

export const StartNarrow: Story = { ...Start, args: { width: 420 } };

/** #1605: Markdown opens rendered, with Source / Preview / Split in the viewer header. */
export const MarkdownPreview: Story = {
  tags: ["play-fn"],
  beforeEach: () => placeFile("docs/guide.md"),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const preview = await canvas.findByTestId("file-viewer-markdown-preview");
    await waitFor(() =>
      expect(within(preview).getByRole("heading", { name: "File explorer" })).toBeVisible()
    );
    await expect(preview.querySelector("table")).not.toBeNull();
    await expect(canvas.getByTestId("file-viewer-mode-preview")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
  },
};

export const MarkdownSplit: Story = {
  tags: ["play-fn"],
  beforeEach: () => placeFile("docs/guide.md"),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    (await canvas.findByTestId("file-viewer-mode-split")).click();
    await waitFor(() => expect(canvas.getByTestId("file-viewer-split")).toBeVisible());
    await expect(canvas.getByTestId("file-viewer-text")).toBeVisible();
    (await canvas.findByTestId("file-viewer-mode-preview")).click();
  },
};

export const CsvPreview: Story = {
  beforeEach: () => placeFile("docs/people.csv"),
};

export const LargeCsvPreview: Story = {
  beforeEach: () => placeFile("docs/metrics.csv"),
};

export const PdfPreview: Story = {
  tags: ["play-fn"],
  beforeEach: () => placeFile("docs/report.pdf"),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const pdf = await canvas.findByTestId("file-viewer-pdf", undefined, { timeout: 10_000 });
    await waitFor(() => expect(pdf).toHaveAttribute("data-page-count", "2"), { timeout: 10_000 });
  },
};

export const VideoPreview: Story = {
  tags: ["play-fn"],
  beforeEach: () => placeFile("docs/demo.webm"),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const video = await canvas.findByTestId("file-viewer-video");
    await waitFor(() => expect(video).toHaveTextContent("0:03"), { timeout: 10_000 });
  },
};

export const AudioPreview: Story = {
  beforeEach: () => placeFile("docs/chime.mp3"),
};

export const LargeImagePreview: Story = {
  beforeEach: () => placeFile("docs/skyline.png"),
};

/** An HTML file runs as a page, isolated from the app. */
export const HtmlPreview: Story = {
  tags: ["play-fn"],
  beforeEach: () => placePage("fit"),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const live = await canvas.findByTestId("file-html-live");
    await waitFor(() => expect(live).toHaveAttribute("aria-busy", "false"));
    await expect(live.querySelector("iframe")?.contentDocument).toBeNull();
  },
};

export const HtmlPreviewLight: Story = { ...HtmlPreview, globals: { theme: "light" } };

/** A device-width page, centered on the stage. */
export const HtmlPreviewPhoneWidth: Story = { beforeEach: () => placePage("390") };

export const HtmlPreviewPhoneWidthLight: Story = {
  ...HtmlPreviewPhoneWidth,
  globals: { theme: "light" },
};

/** A page wider than the window is drawn smaller, and the toolbar gives its scale. */
export const HtmlPreviewNarrow: Story = {
  args: { width: 420 },
  beforeEach: () => placePage("768"),
};

/** The daemon serves no page here, so the file shows without its scripts. */
export const HtmlPreviewStatic: Story = {
  tags: ["play-fn"],
  parameters: storybookMswParameters({
    files: [...workspaceFilesHandlers, ...filePreviewRefusedHandlers],
  }),
  beforeEach: () => placePage("fit"),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(await canvas.findByTestId("file-html-static-note")).toBeVisible();
    await expect(canvas.getByTestId("file-viewer-html-preview")).toBeVisible();
  },
};

export const HtmlPreviewError: Story = {
  parameters: storybookMswParameters({
    files: [...workspaceFilesHandlers, ...filePreviewFailedHandlers],
  }),
  beforeEach: () => placePage("fit"),
};

export const NotebookPreview: Story = {
  beforeEach: () => placeFile("docs/analysis.ipynb"),
};

export const MarkdownPreviewLight: Story = {
  ...MarkdownPreview,
  globals: { theme: "light" },
};

export const LongBranches: Story = {
  tags: ["play-fn"],
  render: () => (
    <div className="flex w-60">
      <FilesRootPicker
        options={[
          { label: "Project root", branch: "main", worktreeId: null },
          {
            label: "Preview",
            branch: "feature/customer-experience-internationalization",
            worktreeId: "preview",
          },
        ]}
        worktreeId={null}
        onSelect={fn()}
      />
    </div>
  ),
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByTestId("files-root-picker"));
    await within(canvasElement.ownerDocument.body).findByTestId("files-root-option-preview");
  },
};
