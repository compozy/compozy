import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";

import {
  DEFAULT_FILES_SEARCH_OPTIONS,
  filesRootKey,
  filesSearchPrefsStore,
} from "../../hooks/use-files-search-prefs";
import { filesRootFixture, sessionFilesHandlers } from "../../mocks/files-handlers";
import { GoToFileBox } from "../go-to-file-box";
import { ExplorerStoryHarness } from "./files-explorer-story-harness";
import { ROOT, treePrefs } from "./files-story-helpers";

/** The two ways to find a file or a text in the explorer: the Search pane and Go to file. */
const meta = {
  title: "systems/files/components/FilesSearch",
  component: ExplorerStoryHarness,
  parameters: { layout: "fullscreen", ...storybookMswParameters({ files: sessionFilesHandlers }) },
  args: { initial: null },
  beforeEach: () => treePrefs([]),
} satisfies Meta<typeof ExplorerStoryHarness>;

export default meta;
type Story = StoryObj<typeof meta>;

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
