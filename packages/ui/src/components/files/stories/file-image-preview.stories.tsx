import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, waitFor, within } from "storybook/test";

import { FileImagePreview } from "../file-image-preview";
import { PNG_BASE64, SVG_WITH_SCRIPT } from "./files-fixtures";

const meta: Meta<typeof FileImagePreview> = {
  title: "components/files/FileImagePreview",
  component: FileImagePreview,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          'Image preview for png, jpeg, gif, webp, and svg. Every type renders through `<img src="data:…">`, so SVG markup is never inlined and its scripts never run.',
      },
    },
  },
  decorators: [
    Story => (
      <div className="flex h-[320px] flex-col">
        <Story />
      </div>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Png: Story = {
  tags: ["play-fn"],
  args: { data: PNG_BASE64, mimeType: "image/png", alt: "checker.png", meta: "86 B" },
  play: async ({ canvasElement }) => {
    const image = canvasElement.querySelector("img");
    await waitFor(() =>
      expect(
        canvasElement.querySelector('[data-slot="file-image-preview-caption"]')
      ).toHaveTextContent(`${image?.naturalWidth} × ${image?.naturalHeight} · 86 B`)
    );
  },
};

export const SvgAsImage: Story = {
  name: "SVG as image only",
  tags: ["play-fn"],
  args: { data: btoa(SVG_WITH_SCRIPT), mimeType: "image/svg+xml", alt: "logo.svg" },
  play: async ({ canvasElement }) => {
    await expect(canvasElement.querySelector("img")?.getAttribute("src")).toMatch(
      /^data:image\/svg\+xml;base64,/
    );
    await expect(canvasElement.querySelector("svg script")).toBeNull();
  },
};

/** Wider than the pane, with transparent areas that show the grid. */
const TRANSPARENT_SVG =
  '<svg xmlns="http://www.w3.org/2000/svg" width="1600" height="900"><circle cx="500" cy="450" r="320" fill="#e8572a"/><circle cx="1050" cy="450" r="320" fill="#3a7bd5" fill-opacity="0.6"/></svg>';

export const TransparentFit: Story = {
  name: "Transparent, fitted",
  args: { data: btoa(TRANSPARENT_SVG), mimeType: "image/svg+xml", alt: "badge.svg", meta: "248 B" },
};

export const ActualSize: Story = {
  name: "Actual size, pans",
  tags: ["play-fn"],
  args: TransparentFit.args,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByRole("button", { name: "100%" }));
    const viewport = canvas.getByRole("region", { name: "Image viewer: badge.svg" });
    await expect(canvas.getByRole("img", { name: "badge.svg" }).getBoundingClientRect().width).toBe(
      1600
    );
    await expect(viewport.scrollWidth).toBeGreaterThan(viewport.clientWidth);
    // Zoom from the fitted view keeps the centre of the image in the centre of the pane.
    await expect(viewport.scrollLeft).toBeGreaterThan(0);
  },
};

export const NarrowLight: Story = {
  name: "Narrow, light",
  args: TransparentFit.args,
  globals: { theme: "light" },
  decorators: [
    Story => (
      <div className="flex w-[280px] flex-col">
        <Story />
      </div>
    ),
  ],
};

export const Unsupported: Story = {
  args: {
    data: "AAAA",
    mimeType: "image/tiff",
    alt: "scan.tiff",
    fallback: <p className="p-6 text-small-body text-muted-foreground">No preview</p>,
  },
};
