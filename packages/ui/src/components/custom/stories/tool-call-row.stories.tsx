import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { CodeBlock } from "../code-block";
import { ToolCallRow, type ToolCallStatus } from "../tool-call-row";

const meta: Meta<typeof ToolCallRow> = {
  title: "components/custom/ToolCallRow",
  component: ToolCallRow,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "A compact transcript row shows the tool, preview and status. Open it with a tap, click, Enter or Space to read the full name, up to three lines of preview and the input or output. Names on static rows wrap in place.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-full max-w-[720px] bg-background p-3 sm:p-6">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

const INPUT_JSON = `{
  "path": "internal/api/handlers/sessions.go",
  "encoding": "utf-8"
}`;

const SHORT_OUTPUT = `package handlers

func ListSessions(w http.ResponseWriter, r *http.Request) { /* … */ }`;

const LONG_OUTPUT = Array.from({ length: 240 }, (_, index) => `line ${index + 1}`).join("\n");

const STATUSES: ToolCallStatus[] = [
  "pending",
  "running",
  "failed",
  "absorbed",
  "stopped",
  "success",
  "empty",
];

export const Running: Story = {
  args: {
    toolName: "Bash",
    preview: "compozy agent validate ./agent.toml",
    status: "running",
  },
};

export const Done: Story = {
  args: {
    toolName: "Read",
    preview: "internal/api/handlers/sessions.go",
    status: "success",
  },
};

export const DiffStat: Story = {
  args: {
    toolName: "Edit",
    preview: "src/session.tsx",
    status: "success",
    statLabel: "28 additions, 104 deletions",
    stat: (
      <>
        <span className="font-medium text-success">+28</span>
        <span className="font-medium text-destructive">−104</span>
      </>
    ),
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Output source="updated" format="code" />
    </ToolCallRow>
  ),
};

export const FailureWithError: Story = {
  args: {
    toolName: "Read",
    preview: "internal/api/handlers/sessions.go",
    status: "failed",
    errorMessage: "ENOENT: no such file or directory",
  },
};

// Geometry fixture for #2213: an absorbed failure carries the mono "failed"
// word and a subtle ×, plus the same hover-revealed copy action and expand
// chevron the session card passes. The × must sit directly after the word at
// rest instead of being pushed right by the opacity-0 controls.
export const AbsorbedFailureWithActions: Story = {
  args: {
    toolName: "Used",
    preview: "Issue COMP-9999 was not found",
    status: "absorbed",
    stat: <span className="font-mono text-transcript-caption">failed</span>,
    actions: (
      <button
        type="button"
        aria-label="Copy tool details"
        className="flex size-6 items-center justify-center rounded-xs text-subtle"
      >
        <svg
          width="12"
          height="12"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
        >
          <rect x="9" y="9" width="13" height="13" rx="2" />
          <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
        </svg>
      </button>
    ),
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Output source="Issue COMP-9999 was not found" format="markdown" />
    </ToolCallRow>
  ),
};

export const Expandable: Story = {
  args: {
    toolName: "Read",
    preview: "internal/api/handlers/sessions.go",
    status: "success",
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Input source={INPUT_JSON} format="code" language="json" />
      <ToolCallRow.Output source={SHORT_OUTPUT} format="code" language="go" />
    </ToolCallRow>
  ),
};

export const ExpandedByDefault: Story = {
  args: {
    toolName: "Read",
    preview: "internal/api/handlers/sessions.go",
    status: "success",
    defaultExpanded: true,
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Input source={INPUT_JSON} format="code" language="json" />
      <ToolCallRow.Output source={SHORT_OUTPUT} format="code" language="go" />
    </ToolCallRow>
  ),
};

export const LargeOutputScrolls: Story = {
  args: {
    toolName: "Read",
    preview: "internal/api/handlers/sessions.go",
    status: "success",
    defaultExpanded: true,
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Input source={INPUT_JSON} format="code" language="json" />
      <ToolCallRow.Output source={LONG_OUTPUT} format="code" language="plaintext" />
    </ToolCallRow>
  ),
};

export const MarkdownInput: Story = {
  args: {
    toolName: "review.summarize",
    status: "success",
    defaultExpanded: true,
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Input
        format="markdown"
        source={[
          "Summarize **only** the failing checks and ignore passing rows.",
          "",
          "- Highlight regressions vs main",
          "- Suggest a one-line revert candidate",
        ].join("\n")}
      />
      <ToolCallRow.Output
        format="markdown"
        source="_No regressions vs `main` — all 12 checks green._"
      />
    </ToolCallRow>
  ),
};

/**
 * A shiki-highlighted `<CodeBlock>` mounted directly as children — mirrors the
 * web session adapter's explicit-CodeBlock composition through the body slot.
 */
export const CodeBlockChild: Story = {
  args: {
    toolName: "Read",
    preview: "internal/api/handlers/sessions.go",
    status: "success",
    defaultExpanded: true,
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Input>
        <CodeBlock language="json" code={INPUT_JSON} density="compact" />
      </ToolCallRow.Input>
    </ToolCallRow>
  ),
};

const LONG_PREVIEW =
  'compozy tool invoke compozy__tool_info --input \'{"tool_id":"compozy__skill_view","workspace_id":"ws-demo"}\' -o json';

export const LongPreviewTruncates: Story = {
  args: {
    toolName: "Bash",
    preview: LONG_PREVIEW,
    status: "success",
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Input source={LONG_PREVIEW} format="code" language="bash" />
      <ToolCallRow.Output source="ok" format="code" language="plaintext" />
    </ToolCallRow>
  ),
};

export const AllStatuses: Story = {
  render: () => (
    <div className="flex flex-col gap-0.5" data-testid="all-statuses">
      {STATUSES.map(status => (
        <ToolCallRow
          key={status}
          toolName="Read"
          preview="packages/runtime/src/session/stream.ts"
          status={status}
          data-status-key={status}
        />
      ))}
    </div>
  ),
};

/**
 * The density win: a whole tool-heavy turn as a stack of ~26px lines instead of
 * a wall of 44px cards.
 */
export const LiveStack: Story = {
  render: () => (
    <div className="flex flex-col gap-0.5" data-testid="live-stack">
      <ToolCallRow toolName="Bash" preview="compozy agent validate ./agent.toml" status="success">
        <ToolCallRow.Output
          source="✓ schema valid\n✓ tools resolved (4)"
          format="code"
          language="plaintext"
        />
      </ToolCallRow>
      <ToolCallRow toolName="Read" preview="compozy.config.toml" status="success">
        <ToolCallRow.Output source={"[runtime]\nmode = local"} format="code" language="toml" />
      </ToolCallRow>
      <ToolCallRow toolName="Grep" preview='pattern: "INPUT|OUTPUT"' status="success">
        <ToolCallRow.Output
          source="internal/api/core/handlers.go"
          format="code"
          language="plaintext"
        />
      </ToolCallRow>
      <ToolCallRow toolName="Write" preview="internal/api/core/session_recap.go" status="running" />
      <ToolCallRow
        toolName="Read"
        preview="internal/store/sessiondb/session_db.go"
        status="pending"
      />
    </div>
  ),
};

export const LongToolName: Story = {
  args: {
    toolName: "compozy__session_transcript_search",
    preview: "workspace event history",
    status: "success",
  },
  render: args => (
    <ToolCallRow {...args}>
      <ToolCallRow.Output source={SHORT_OUTPUT} format="code" language="go" />
    </ToolCallRow>
  ),
};

const narrowRow: Story["decorators"] = [
  Story => (
    <div className="w-64 max-w-full">
      <Story />
    </div>
  ),
];

export const OpenLongToolName: Story = {
  ...LongToolName,
  decorators: narrowRow,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const trigger = canvas.getByRole("button", { name: /compozy__session_transcript_search/ });
    const name = canvas.getByText("compozy__session_transcript_search");
    const preview = canvas.getByText("workspace event history");
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
    await expect(trigger).toHaveAccessibleName(
      "compozy__session_transcript_search Toggle tool call (success)"
    );
    await expect(trigger).toHaveAccessibleDescription("workspace event history");
    await expect(name.scrollWidth).toBeGreaterThan(name.clientWidth);
    await userEvent.click(trigger);
    await expect(trigger).toHaveAttribute("aria-expanded", "true");
    await expect(trigger).toHaveAccessibleName(
      "compozy__session_transcript_search Toggle tool call (success)"
    );
    await expect(trigger).toHaveAccessibleDescription("workspace event history");
    for (const part of [name, preview]) {
      await expect(part.scrollWidth).toBeLessThanOrEqual(part.clientWidth);
      await expect(part.scrollHeight).toBeLessThanOrEqual(part.clientHeight);
      await expect(part).toHaveAttribute("title", part.textContent);
    }
  },
};

export const StaticLongToolName: Story = {
  args: { ...LongToolName.args, status: "running" },
  decorators: narrowRow,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const name = canvas.getByText("compozy__session_transcript_search");
    await expect(canvas.queryByRole("button")).not.toBeInTheDocument();
    await expect(name.textContent).toBe("compozy__session_transcript_search");
    await expect(name).toHaveAttribute("title", name.textContent);
    await expect(name.scrollWidth).toBeLessThanOrEqual(name.clientWidth);
    await expect(name.scrollHeight).toBeLessThanOrEqual(name.clientHeight);

    // The last segment fits on one line, even when the entire identifier does not.
    const suffix = name.lastChild!;
    const word = name.ownerDocument.createRange();
    word.selectNodeContents(suffix);
    word.setStart(suffix, word.toString().length - "search".length);
    await expect(word.getClientRects()).toHaveLength(1);
  },
};

export const BoundedCommandPreview: Story = {
  ...LongPreviewTruncates,
  args: { ...LongPreviewTruncates.args, defaultExpanded: true },
  decorators: narrowRow,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const preview = canvasElement.querySelector<HTMLElement>(
      '[data-slot="tool-call-row-preview"]'
    )!;
    const lineHeight = Number.parseFloat(getComputedStyle(preview).lineHeight);
    await expect(preview).toHaveAttribute("title", LONG_PREVIEW);
    await expect(preview.scrollWidth).toBeLessThanOrEqual(preview.clientWidth);
    await expect(preview.clientHeight).toBeLessThanOrEqual(Math.ceil(lineHeight * 3));
    await expect(preview.scrollHeight).toBeGreaterThan(preview.clientHeight);
  },
};

export const ComposedName: Story = {
  ...LongToolName,
  args: {
    ...LongToolName.args,
    toolName: (
      <span>
        Read <strong>workspace configuration and project defaults</strong>
      </span>
    ),
    preview: "src/settings/workspaces/example/workspace-config.json",
  },
  decorators: narrowRow,
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const trigger = within(canvasElement).getByRole("button", {
      name: /Read workspace configuration and project defaults/,
    });
    const label = canvasElement.querySelector<HTMLElement>('[data-slot="tool-call-row-tool"]')!;
    await expect(label.scrollWidth).toBeLessThanOrEqual(label.clientWidth);
    await expect(label.scrollHeight).toBeLessThanOrEqual(label.clientHeight);
    await expect(trigger).toHaveAttribute("aria-expanded", "false");
  },
};
