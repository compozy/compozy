import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, within } from "storybook/test";

import { cn } from "@compozy/ui";

import { CenteredSurface } from "@/storybook/story-layout";

import { NewTabWindowSkeleton } from "../new-tab-window-skeleton";

const meta = {
  title: "systems/os/components/NewTabWindowSkeleton",
  component: NewTabWindowSkeleton,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The New tab window before its code has loaded: the empty-tab line, the destination button and the palette chord line as blocks, in the centered column the loaded window uses. One busy status; no store.",
      },
    },
  },
  decorators: [
    (Story, { parameters }) => (
      <CenteredSurface>
        <div
          className={cn(
            "flex overflow-hidden rounded-lg border border-line-strong bg-canvas",
            parameters.shortPane ? "h-28 w-80" : "h-[360px] w-[640px]"
          )}
        >
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
} satisfies Meta<typeof NewTabWindowSkeleton>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {};

export const ShortPane: Story = {
  parameters: { shortPane: true },
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const status = within(canvasElement).getByRole("status", { busy: true });
    const shapes = status.querySelectorAll<HTMLElement>('[data-slot="skeleton"]');
    await expect(shapes).toHaveLength(3);
    for (const shape of shapes) {
      await expect(shape.clientHeight).toBeGreaterThan(0);
    }
    await expect(status.scrollHeight).toBeLessThanOrEqual(status.clientHeight);
  },
};
