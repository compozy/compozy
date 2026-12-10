import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, userEvent, within } from "storybook/test";

import { MediaStrip, type MediaStripItem } from "../media-strip";

function frame(heading: string, accent: string): string {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="320" height="200" viewBox="0 0 320 200"><rect width="100%" height="100%" fill="#f6f6f4"/><rect width="100%" height="22" fill="#ffffff"/><rect x="0" y="22" width="56" height="178" fill="#efefeb"/><text x="72" y="56" font-family="sans-serif" font-size="16" fill="#1d1d1b">${heading}</text><rect x="72" y="72" width="224" height="96" rx="6" fill="${accent}"/></svg>`;
  return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`;
}

const PAGES = ["Overview", "Invoices", "Payments", "Ledger", "Webhooks", "Runbooks", "Settings"];
const ACCENTS = ["#d7dde8", "#cfe3d2", "#ead9cc", "#dcd3e6", "#d2e4e6", "#e6e1c9", "#d9d9d4"];

const ITEMS: readonly MediaStripItem[] = PAGES.map((page, index) => ({
  id: `capture-${index}`,
  src: frame(page, ACCENTS[index] ?? "#d9d9d4"),
  alt: `${page} page capture`,
  caption: page,
  timestamp: `2026-12-09T14:${String(index * 7).padStart(2, "0")}:00Z`,
  width: 320,
  height: 200,
}));

const meta: Meta<typeof MediaStrip> = {
  title: "components/custom/MediaStrip",
  component: MediaStrip,
  parameters: {
    layout: "padded",
    docs: {
      description: {
        component:
          "A horizontal filmstrip of thumbnails with one selection and one tab stop. Arrows, Home and End move the selection; Enter, Space or double-click activates it. Overflow edges fade, and loading, unavailable and failed images show hatched plates.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="w-[440px] bg-background p-4">
        <Story />
      </div>
    ),
  ],
  args: { ariaLabel: "Page captures", items: ITEMS },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Overflowing: Story = {};

export const FeaturedNewest: Story = {
  args: { items: ITEMS.slice(0, 4), featureLast: true },
};

export const BeforeAndAfterTags: Story = {
  args: {
    items: ITEMS.slice(0, 2).map((item, index) => ({
      ...item,
      tag: index === 0 ? "Before" : "After",
    })),
    pairedIndex: 0,
  },
};

export const LifecycleStates: Story = {
  args: {
    items: [
      ITEMS[0] as MediaStripItem,
      { id: "loading", alt: "Capture in progress", state: "loading" },
      { id: "missing", alt: "Capture not kept" },
      { id: "failed", src: "data:image/png;base64,broken", alt: "Broken capture", state: "error" },
    ],
    onRetryItem: () => undefined,
  },
};

export const KeyboardSelection: Story = {
  tags: ["play-fn"],
  render: args => {
    const [selected, setSelected] = useState(ITEMS.length - 1);
    return (
      <div className="flex flex-col gap-2">
        <MediaStrip {...args} onSelectIndex={setSelected} selectedIndex={selected} />
        <p className="text-micro text-muted-foreground">Selected: {ITEMS[selected]?.caption}</p>
      </div>
    );
  },
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    canvas.getByRole("button", { name: /Settings, 7 of 7/ }).focus();
    await userEvent.keyboard("{Home}");
    await expect(canvas.getByText("Selected: Overview")).toBeVisible();
    await userEvent.keyboard("{ArrowRight}");
    await expect(canvas.getByRole("button", { name: /Invoices, 2 of 7/ })).toHaveFocus();
  },
};
