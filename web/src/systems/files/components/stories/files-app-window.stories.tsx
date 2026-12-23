import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { Topbar, TopbarSlotProvider, useTopbarSlotValue } from "@compozy/ui";

import { storybookMswParameters } from "@/storybook/msw";
import { storyWorkspaceIds, storyWorkspaceNames } from "@/storybook/fintech-scenario";

import { fileViewerModeStore } from "../../hooks/use-file-viewer-mode";
import { filesAppPlaceStore } from "../../hooks/use-files-app-place";
import { filesTreePrefsStore, filesTreeRootKey } from "../../hooks/use-files-tree-prefs";
import type { HtmlPreviewWidth } from "../../lib/html-preview";
import {
  filePreviewFailedHandlers,
  filePreviewRefusedHandlers,
  workspaceFilesHandlers,
} from "../../mocks/files-handlers";
import { FilesRootPicker } from "../files-app-pickers";
import { FilesAppWindow } from "../files-app-window";

const WORKSPACE_ID = storyWorkspaceIds.hq;

function placeFile(path: string | null) {
  // The tree saves its open folders, so one story's reveal must not open them in the next.
  filesTreePrefsStore.trigger.changed({
    key: filesTreeRootKey({ kind: "workspace", workspaceId: WORKSPACE_ID }),
    patch: { expanded: [], showIgnored: true },
  });
  filesAppPlaceStore.trigger.placed({
    workspaceId: WORKSPACE_ID,
    place: { worktreeId: null, path },
  });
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
