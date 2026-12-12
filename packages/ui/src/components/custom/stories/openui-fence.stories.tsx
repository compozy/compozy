import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, within } from "storybook/test";

import { OpenUIFence } from "../component-block/openui-fence";
import { StreamMarkdown } from "../stream-markdown";
import {
  BAR_ALIGNMENT_FENCE,
  INACTIVE_HOST,
  MALFORMED_FENCE,
  PENDING_HOST,
  POSITIONAL_TABLE_FENCE,
  RELEASE_FENCE,
  RENDER_FAILURE_HOST,
  SETTLED_HOST,
} from "./openui-fence-fixtures";

const meta: Meta<typeof OpenUIFence> = {
  title: "components/custom/OpenUIFence",
  component: OpenUIFence,
  args: { code: RELEASE_FENCE, host: SETTLED_HOST, fenceIndex: 0, complete: true },
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "An agent-authored `openui` fence rendered as a `ComponentBlock`. Built-in nodes render while the fence streams; extension nodes replay their snapshot or resolve once through the host.",
      },
    },
  },
  render: args => (
    <div className="w-[640px] max-w-full">
      <OpenUIFence {...args} />
    </div>
  ),
};

export default meta;
type Story = StoryObj<typeof OpenUIFence>;

export const Settled: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await expect(canvas.getByRole("heading", { name: "Release v0.9.4" })).toBeVisible();
    await expect(
      canvas.getByRole("heading", { name: "COMP-2481 Checkout retry backoff" })
    ).toBeVisible();
  },
};

export const ExtensionPending: Story = {
  args: { host: PENDING_HOST },
};

export const Streaming: Story = {
  args: {
    host: PENDING_HOST,
    complete: false,
    code: RELEASE_FENCE.split("\n").slice(0, 2).join("\n"),
  },
};

export const ExtensionDisabled: Story = {
  args: { host: INACTIVE_HOST },
};

export const ParseFailure: Story = {
  args: { code: MALFORMED_FENCE },
};

export const PositionalTable: Story = {
  args: { code: POSITIONAL_TABLE_FENCE },
};

export const BarAlignment: Story = {
  args: { code: BAR_ALIGNMENT_FENCE },
  render: args => (
    <div className="flex w-[640px] max-w-full flex-col gap-4">
      <section aria-label="Left-to-right table" dir="ltr">
        <OpenUIFence {...args} />
      </section>
      <section aria-label="Right-to-left table" dir="rtl">
        <OpenUIFence {...args} />
      </section>
    </div>
  ),
};

export const RenderFailure: Story = {
  args: { host: RENDER_FAILURE_HOST, code: 'root = Card("Release summary")' },
  render: ({ host, code }) => (
    <div className="w-[640px] max-w-full">
      <StreamMarkdown openUI={host}>
        {[
          "The release is ready for review.",
          "",
          "```openui",
          code,
          "```",
          "",
          "The change list is available in the pull request.",
        ].join("\n")}
      </StreamMarkdown>
    </div>
  ),
};
