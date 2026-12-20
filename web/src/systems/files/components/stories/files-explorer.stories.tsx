import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { useState } from "react";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { CodeHighlightPoolProvider } from "@compozy/ui";
import { createCodeHighlightWorker } from "@compozy/ui/lib/code-highlight-worker";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

import type { FilesRootRef } from "../../adapters/files-api";
import {
  DEFAULT_FILES_SEARCH_OPTIONS,
  filesRootKey,
  filesSearchPrefsStore,
} from "../../hooks/use-files-search-prefs";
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
} satisfies Meta<typeof Explorer>;

export default meta;
type Story = StoryObj<typeof meta>;

export const NoSelection: Story = {};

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
    const directory = header.getByText("docs/").getBoundingClientRect();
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
