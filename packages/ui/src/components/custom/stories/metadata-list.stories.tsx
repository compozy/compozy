import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, within } from "storybook/test";

import { MetadataList } from "../metadata-list";

const meta: Meta<typeof MetadataList> = {
  title: "components/custom/MetadataList",
  component: MetadataList,
  parameters: {
    layout: "centered",
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

const panel = "max-w-[calc(100vw-2rem)] rounded-md border border-line bg-canvas-soft p-4";

export const Short: Story = {
  args: {},
  render: () => (
    <MetadataList className={`${panel} w-[420px]`}>
      <MetadataList.Row>
        <MetadataList.Term>session</MetadataList.Term>
        <MetadataList.Value className="font-mono">sess_123</MetadataList.Value>
      </MetadataList.Row>
      <MetadataList.Row>
        <MetadataList.Term>agent</MetadataList.Term>
        <MetadataList.Value>Claude Code</MetadataList.Value>
      </MetadataList.Row>
    </MetadataList>
  ),
};

export const LongValues: Story = {
  args: {},
  render: () => (
    <MetadataList className={`${panel} w-[420px]`}>
      <MetadataList.Row className="items-baseline justify-between">
        <MetadataList.Term>path</MetadataList.Term>
        <MetadataList.Value className="break-all text-right font-mono">
          /Users/operator/projects/compozy/.compozy/sessions/sess_123/ledger.json
        </MetadataList.Value>
      </MetadataList.Row>
      <MetadataList.Row className="items-baseline justify-between">
        <MetadataList.Term>checksum</MetadataList.Term>
        <MetadataList.Value className="break-all text-right font-mono">
          b8d8a62c9c2f4a6cb2a4ce7b4c95e9f7
        </MetadataList.Value>
      </MetadataList.Row>
    </MetadataList>
  ),
};

const sessionId = "sess_5f3a9117cd8044b98299822c";

export const Narrow: Story = {
  tags: ["play-fn"],
  render: () => (
    <MetadataList className={`${panel} w-72`}>
      <MetadataList.Row>
        <MetadataList.Term>session</MetadataList.Term>
        <MetadataList.Value className="font-mono">{sessionId}</MetadataList.Value>
      </MetadataList.Row>
      <MetadataList.Row>
        <MetadataList.Term>agent</MetadataList.Term>
        <MetadataList.Value className="font-mono">claude</MetadataList.Value>
      </MetadataList.Row>
      <MetadataList.Row dir="rtl">
        <MetadataList.Term>DEPLOYMENT_ENVIRONMENT_REVISION_FINGERPRINT</MetadataList.Term>
        <MetadataList.Value dir="auto" className="font-mono">
          b8d8a62c9c2f4a6cb2a4ce7b4c95e9f71e7c4379de87cdbf
        </MetadataList.Value>
      </MetadataList.Row>
    </MetadataList>
  ),
  play: async ({ canvasElement }) => {
    await canvasElement.ownerDocument.fonts.ready;
    const canvas = within(canvasElement);
    const term = canvas.getByText("session");
    const value = canvas.getByText(sessionId);
    await expect(term.clientHeight).toBe(canvas.getByText("agent").clientHeight);
    await expect(value.clientHeight).toBe(canvas.getByText("claude").clientHeight);
    await expect(value.getBoundingClientRect().top).toBeGreaterThanOrEqual(
      term.getBoundingClientRect().bottom
    );
    for (const item of [...canvas.getAllByRole("term"), ...canvas.getAllByRole("definition")]) {
      await expect(item.scrollWidth).toBeLessThanOrEqual(item.clientWidth);
    }
  },
};
