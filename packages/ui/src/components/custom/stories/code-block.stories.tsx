import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { CodeBlock, CopyIconButton } from "../code-block";

const meta: Meta<typeof CodeBlock> = {
  title: "components/custom/CodeBlock",
  component: CodeBlock,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Code block per DESIGN.md §4. Canvas-deep container, Geist Mono body at 14px/1.6, Vitesse syntax highlighting via Shiki, optional language eyebrow, and a ghost copy button with success/failure feedback. Plain code by default; `showPrompt` opts into the accent `$ ` shell prompt for real terminal transcripts.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const ShellCommand: Story = {
  args: {
    code: "compozy start",
    showPrompt: true,
  },
  parameters: {
    docs: {
      description: {
        story: "Opt-in shell prompt: a real terminal transcript with the accent `$ ` prompt.",
      },
    },
  },
};

export const MultilineWithoutPrompt: Story = {
  args: {
    language: "typescript",
    themeMode: "dark",
    code: `export function greet(name: string) {
  return \`Hello, \${name}\`;
}`,
  },
  parameters: {
    docs: {
      description: {
        story: "The default read: source code rendered plainly, with no shell prompt injected.",
      },
    },
  },
};

export const LanguageLabel: Story = {
  args: {
    caption: "compozy task",
    language: "bash",
    showPrompt: true,
    code: `# inspect status and start one task
compozy status
compozy task list
compozy task start task-102 \\
    --idempotency-key review-482`,
  },
  parameters: {
    docs: {
      description: {
        story:
          "Language eyebrow in the top-left. Comment (`#`) and indented continuation lines skip the prompt.",
      },
    },
  },
};

export const UnknownLanguageFallback: Story = {
  args: {
    language: "not-a-language",
    code: ['<unsafe-tag data-value="render as text">', "  escaped: true", "</unsafe-tag>"].join(
      "\n"
    ),
  },
  parameters: {
    docs: {
      description: {
        story:
          "Unsupported language labels remain visible, but the body falls back to escaped plain text.",
      },
    },
  },
};

export const PrerenderedLines: Story = {
  tags: ["play-fn"],
  args: {
    code: "compozy daemon start",
    language: "bash",
    highlighted: (
      <code>
        <span style={{ color: "#4d9375" }}>compozy</span>{" "}
        <span style={{ color: "#c98a7d" }}>daemon start</span>
      </code>
    ),
  },
  parameters: {
    docs: {
      description: {
        story:
          "Lines highlighted by the caller at build time (the site's MDX pipeline) render inside the frame as given; the client highlighter does not run.",
      },
    },
  },
  play: async ({ canvasElement }) => {
    const root = canvasElement.querySelector('[data-slot="code-block"]');
    await expect(root).toHaveAttribute("data-highlight-state", "highlighted");
    await expect(within(canvasElement).getByText("compozy")).toBeVisible();
  },
};

export const LineNumbersAndHighlights: Story = {
  args: {
    showLineNumbers: true,
    highlightLines: [2, 4],
    language: "typescript",
    code: [
      "type AgentState = 'idle' | 'running' | 'blocked';",
      "const state: AgentState = 'running';",
      "const canResume = state !== 'blocked';",
      "console.log({ state, canResume });",
    ].join("\n"),
  },
};

export const WrappedLongLine: Story = {
  args: {
    wrapLines: true,
    language: "json",
    code: JSON.stringify(
      {
        event: "task_completed",
        task_id: "task-102",
        summary:
          "This deliberately long value wraps inside the block without forcing a horizontal scroll.",
      },
      null,
      2
    ),
  },
};

export const CopyDisabled: Story = {
  args: {
    copyable: false,
    code: "compozy start",
  },
  parameters: {
    docs: {
      description: {
        story: "Static code block with the copy affordance hidden.",
      },
    },
  },
};

export const CopyInteraction: Story = {
  args: {
    code: "compozy status",
  },
  parameters: {
    docs: {
      description: {
        story: "Interaction test: click copy, assert checkmark appears, assert revert after 1.5s.",
      },
    },
  },
  play: async ({ canvasElement, step }) => {
    const canvas = within(canvasElement);
    const writeText = fn(async (_value: string) => undefined);
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    try {
      await step("Copy button renders with the copy glyph", async () => {
        const root = canvasElement.querySelector<HTMLElement>('[data-slot="code-block"]');
        await expect(root).not.toBeNull();
        const button = await canvas.findByRole("button", { name: "Copy to clipboard" });
        await expect(button.querySelector('[data-slot="copy-idle-icon"]')).not.toBeNull();
      });
      await step("Clicking copy invokes navigator.clipboard.writeText", async () => {
        const button = await canvas.findByRole("button", { name: "Copy to clipboard" });
        await userEvent.click(button);
        await waitFor(() => expect(writeText).toHaveBeenCalledWith("compozy status"));
      });
      await step("Button swaps to the check glyph", async () => {
        const success = await canvas.findByRole("button", { name: "Copied" });
        await expect(success.getAttribute("data-copied")).toBe("true");
        await expect(success.querySelector('[data-slot="copy-success-icon"]')).not.toBeNull();
      });
      await step("Button reverts to copy glyph after ~1.5s", async () => {
        await waitFor(
          async () => {
            const reverted = await canvas.findByRole("button", { name: "Copy to clipboard" });
            await expect(reverted.getAttribute("data-copied")).toBeNull();
            await expect(reverted.querySelector('[data-slot="copy-idle-icon"]')).not.toBeNull();
          },
          { timeout: 2500 }
        );
      });
    } finally {
      if (original) {
        Object.defineProperty(navigator, "clipboard", original);
      } else {
        Reflect.deleteProperty(navigator as unknown as { clipboard?: unknown }, "clipboard");
      }
    }
  },
};

export const Truncated: Story = {
  args: {
    code: ["First line", "Second line", "Third line", "Fourth line"].join("\n"),
    truncateLines: 2,
  },
};

export const CopyFailure: Story = {
  args: {
    code: "compozy status",
  },
  play: async ({ canvasElement, step }) => {
    const canvas = within(canvasElement);
    const original = Object.getOwnPropertyDescriptor(navigator, "clipboard");
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: {
        writeText: fn(async (_value: string) => {
          throw new Error("blocked");
        }),
      },
    });
    try {
      await step("Clicking copy exposes failure feedback", async () => {
        const button = await canvas.findByRole("button", { name: "Copy to clipboard" });
        await userEvent.click(button);
        const failed = await canvas.findByRole("button", { name: "Copy failed" });
        await expect(failed.getAttribute("data-copy-state")).toBe("failed");
      });
    } finally {
      if (original) {
        Object.defineProperty(navigator, "clipboard", original);
      } else {
        Reflect.deleteProperty(navigator as unknown as { clipboard?: unknown }, "clipboard");
      }
    }
  },
};

export const StreamingCode: Story = {
  args: {
    language: "typescript",
    streaming: true,
    themeMode: "dark",
    code: [
      "export async function streamResult(chunks: AsyncIterable<string>) {",
      "  let output = '';",
      "  for await (const chunk of chunks) {",
      "    output += chunk;",
      "  }",
      "  return output;",
      "}",
    ].join("\n"),
  },
  parameters: {
    docs: {
      description: {
        story:
          "Streaming mode throttles Shiki re-tokenization while retaining previously highlighted prefix lines across incoming chunks.",
      },
    },
  },
};

export const StandaloneCopyButton: Story = {
  args: {
    code: "compozy status",
  },
  render: args => (
    <div className="flex items-center gap-3 rounded-md border border-line bg-canvas-soft p-3">
      <span className="font-mono text-small-body text-muted-foreground">{args.code}</span>
      <CopyIconButton value={args.code} />
    </div>
  ),
};

/** `value` as a function: the text is built only when the button is pressed. */
export const StandaloneCopyOnDemand: Story = {
  args: {
    code: "compozy status -o json",
  },
  render: args => (
    <div className="flex items-center gap-3 rounded-md border border-line bg-canvas-soft p-3">
      <span className="font-mono text-small-body text-muted-foreground">{args.code}</span>
      <CopyIconButton value={() => JSON.stringify({ command: args.code }, null, 2)} />
    </div>
  ),
};

export const LongCaption: Story = {
  args: {
    caption:
      "web/src/systems/session/components/assistant-ui/session-thread-composer-toolbar.stories.tsx",
    language: "tsx",
    code: "export const Toolbar = () => <ComposerToolbar session={activeSession} />;",
    wrapLines: true,
  },
};

export const RightToLeft: Story = {
  args: LongCaption.args,
  tags: ["play-fn"],
  render: args => (
    <div className="grid min-w-0 gap-3">
      <CodeBlock {...args} />
      <CodeBlock code={args.code} density="compact" />
    </div>
  ),
  play: async ({ canvasElement }) => {
    const sources = canvasElement.querySelectorAll("pre");
    await expect(sources).toHaveLength(2);
    const full = sources[0]!;
    const clipped = sources[1]!;
    await expect(full.scrollWidth).toBeLessThanOrEqual(full.clientWidth);
    await expect(clipped.scrollWidth).toBeGreaterThan(clipped.clientWidth);
    await expect(full).not.toHaveAttribute("tabindex");
    await waitFor(() => expect(clipped).toHaveAttribute("tabindex", "0"));
    await expect(clipped.textContent).toBe(full.textContent);
    for (const source of [full, clipped]) {
      await expect(getComputedStyle(source).direction).toBe("ltr");
    }
  },
  decorators: [
    Story => (
      <div dir="rtl" className="w-72 max-w-full">
        <Story />
      </div>
    ),
  ],
};

export const DeferredCopy: Story = {
  args: { code: "compozy status" },
  render: args => (
    <CopyIconButton
      value={() =>
        new Promise<string>(resolve => {
          window.setTimeout(() => resolve(args.code), 1500);
        })
      }
    />
  ),
};
