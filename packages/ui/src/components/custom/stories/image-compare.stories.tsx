import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { ImageCompare, type ImageCompareSide } from "../image-compare";

/** A plain page mock as an SVG data URL, so the story needs no network asset. */
function pageFrame(width: number, height: number, heading: string, accent: string): string {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="${width}" height="${height}" viewBox="0 0 ${width} ${height}"><rect width="100%" height="100%" fill="#f6f6f4"/><rect width="100%" height="56" fill="#ffffff"/><rect x="24" y="18" width="120" height="20" rx="4" fill="#d9d9d4"/><rect x="0" y="56" width="200" height="${height - 56}" fill="#efefeb"/><text x="240" y="120" font-family="sans-serif" font-size="32" fill="#1d1d1b">${heading}</text><rect x="240" y="160" width="${width - 300}" height="${Math.round(height / 3)}" rx="8" fill="${accent}"/></svg>`;
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

const EARLIER: ImageCompareSide = {
  src: pageFrame(1440, 900, "Invoices", "#d7dde8"),
  alt: "Invoices page before the change",
  label: "Earlier",
  caption: "Invoices list",
  timestamp: "2026-12-09T14:02:00Z",
  width: 1440,
  height: 900,
};

const LATER: ImageCompareSide = {
  src: pageFrame(1440, 900, "Invoices · filtered", "#cfe3d2"),
  alt: "Invoices page after the change",
  label: "Later",
  caption: "Invoices with filters",
  timestamp: "2026-12-09T14:31:00Z",
  width: 1440,
  height: 900,
};

const meta: Meta<typeof ImageCompare> = {
  title: "components/custom/ImageCompare",
  component: ImageCompare,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "Two images in one stage with a draggable divider. The divider is a `Slider`: arrows step, Page keys take large steps, Home and End reach the ends, and double-click recenters. Different sizes share one box aligned top left, with a size notice.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[560px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: { before: EARLIER, after: LATER },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const SameSize: Story = {};

export const DifferentSizes: Story = {
  args: {
    after: {
      ...LATER,
      src: pageFrame(1280, 800, "Invoices · narrow", "#cfe3d2"),
      width: 1280,
      height: 800,
    },
  },
  parameters: {
    docs: {
      description: {
        story: "The smaller image keeps its proportional size at the top-left corner of the box.",
      },
    },
  },
};

export const FailedSide: Story = {
  args: { before: { ...EARLIER, state: "error" } },
};

export const KeyboardDivider: Story = {
  tags: ["play-fn"],
  args: { defaultValue: 40 },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const divider = canvas.getByLabelText("Image comparison divider");
    const trackWidth = () => divider.closest('[data-slot="slider"]')!.getBoundingClientRect().width;
    const width = trackWidth();
    await expect(divider).toHaveAttribute("aria-valuetext", "Showing 40% of the earlier image");
    divider.focus();
    await userEvent.keyboard("{End}");
    await expect(divider).toHaveAttribute("aria-valuetext", "Showing 100% of the earlier image");
    await userEvent.click(canvas.getByRole("button", { name: "Center comparison divider" }));
    await expect(divider).toHaveAttribute("aria-valuetext", "Showing 50% of the earlier image");
    // The reset button is absent at the center, and the track keeps its length.
    await expect(canvas.queryByRole("button", { name: "Center comparison divider" })).toBeNull();
    await expect(trackWidth()).toBe(width);
  },
};
