import type { Meta, StoryObj } from "@storybook/react-vite";

import { createCodeHighlightWorker } from "../../../lib/code-highlight-worker";
import { CodeHighlightPoolProvider } from "../code-highlight-pool";
import { CodeViewer } from "../code-viewer";
import { longText, SAMPLE_GO } from "./files-fixtures";

const meta: Meta<typeof CodeViewer> = {
  title: "components/files/CodeViewer",
  component: CodeViewer,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Read-only, virtualized, highlighted file view over `@pierre/diffs` `CodeView`. `targetLine` scrolls into view and highlights; a target past the end clamps to the last line with a notice. The `header` and `notice` slots carry the caller's chrome and states.",
      },
    },
  },
  decorators: [
    Story => (
      <CodeHighlightPoolProvider workerFactory={createCodeHighlightWorker}>
        <div className="flex h-[480px] flex-col">
          <Story />
        </div>
      </CodeHighlightPoolProvider>
    ),
  ],
  args: { className: "h-full" },
};

export default meta;
type Story = StoryObj<typeof meta>;

function Header({ path, size }: { path: string; size: string }) {
  return (
    <div className="flex h-9 shrink-0 items-center gap-2 border-b border-line-soft px-3 text-small-body">
      <span className="truncate font-mono text-fg">{path}</span>
      <span className="text-muted-foreground">{size}</span>
    </div>
  );
}

export const Text: Story = {
  args: {
    path: "internal/projectfiles/reader.go",
    text: SAMPLE_GO,
    header: <Header path="internal/projectfiles/reader.go" size="1.9 KB" />,
  },
};

export const JumpedToLine: Story = {
  name: "Jumped to line",
  args: {
    path: "internal/projectfiles/reader.go",
    text: SAMPLE_GO,
    targetLine: 42,
    header: <Header path="internal/projectfiles/reader.go" size="1.9 KB" />,
  },
};

export const LinePastTheEnd: Story = {
  name: "Line past the end",
  args: {
    path: "internal/projectfiles/reader.go",
    text: SAMPLE_GO,
    targetLine: 420,
    header: <Header path="internal/projectfiles/reader.go" size="1.9 KB" />,
  },
};

const LONG_LINES = [
  "// Generated: one short line, then lines wider than any pane.",
  `export const palette = [${Array.from({ length: 90 }, (_, index) => `"tone-${index}"`).join(", ")}];`,
  "export const short = 1;",
  `export const sentence = "${"A long sentence that has to wrap inside the viewer. ".repeat(14)}";`,
].join("\n");

export const WordWrap: Story = {
  name: "Word wrap",
  args: {
    path: "src/generated/palette.ts",
    text: LONG_LINES,
    targetLine: 3,
    wrap: true,
    header: <Header path="src/generated/palette.ts" size="2.1 KB" />,
  },
};

/** The current match sits far to the right, so the line scrolls sideways to show it. */
export const MatchInLongLine: Story = {
  name: "Match deep in a long line",
  args: {
    path: "src/generated/palette.ts",
    text: LONG_LINES,
    findMatches: matchesOf(LONG_LINES, "tone-80"),
    activeFindMatch: 0,
    header: <Header path="src/generated/palette.ts" size="2.1 KB" />,
  },
};

export const Truncated: Story = {
  args: {
    path: "internal/generated/catalog.go",
    text: longText(SAMPLE_GO, 60),
    header: <Header path="internal/generated/catalog.go" size="3.4 MB" />,
    notice: (
      <p className="border-b border-line-soft px-3 py-1.5 text-xs text-muted-foreground">
        Showing the first 1 MB of 3.4 MB.
      </p>
    ),
  },
};

/** Literal matches of `query` by 1-based line, as a caller computes them for Find in file. */
function matchesOf(text: string, query: string) {
  return text.split("\n").flatMap((line, index) => {
    const found = [];
    for (let at = line.indexOf(query); at >= 0; at = line.indexOf(query, at + query.length)) {
      found.push({ line: index + 1, start: at, end: at + query.length });
    }
    return found;
  });
}

export const FindMatches: Story = {
  name: "Find matches",
  args: {
    path: "internal/projectfiles/reader.go",
    text: SAMPLE_GO,
    findMatches: matchesOf(SAMPLE_GO, "err"),
    activeFindMatch: 2,
    header: <Header path="internal/projectfiles/reader.go" size="1.9 KB" />,
  },
};
