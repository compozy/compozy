import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { DesignSystemShowcase } from "@/components/design-system-showcase";

const meta: Meta<typeof DesignSystemShowcase> = {
  title: "systems/design-system/components/DesignSystemShowcase",
  component: DesignSystemShowcase,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Full `/design-system` page shot: token swatch wall + nine primitive-group sections. Rendered without the authenticated app shell (the route lives outside `_app/`).",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/**
 * The default showcase state for the `/design-system` route outer frame.
 */
export const Default: Story = {
  args: {},
};

function NarrowShowcase() {
  return (
    <div className="w-80 max-w-full">
      <DesignSystemShowcase />
    </div>
  );
}

export const NarrowMotion: Story = {
  tags: ["play-fn"],
  render: NarrowShowcase,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Motion" }));
    await expect(canvas.getByTestId("token-group-motion")).toBeVisible();
    await expect(canvas.queryByTestId("token-group-backgrounds")).not.toBeInTheDocument();
    await expect(canvas.getByTestId("section-status")).toBeVisible();
    await expect(canvas.queryByTestId("section-inputs")).not.toBeInTheDocument();
  },
};

export const NarrowTokenSearch: Story = {
  tags: ["play-fn"],
  render: NarrowShowcase,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const search = canvas.getByRole("searchbox", { name: "Search primitives" });
    await userEvent.type(search, "--COLOR-CANVAS");
    await expect(canvas.getByTestId("token---color-canvas")).toBeVisible();
    await expect(canvas.queryByTestId("token---color-rail")).not.toBeInTheDocument();
    await expect(canvas.queryByTestId("section-buttons")).not.toBeInTheDocument();
  },
};

export const NoMatches: Story = {
  tags: ["play-fn"],
  render: NarrowShowcase,
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: "Surfaces" }));
    await userEvent.keyboard("/");
    const search = canvas.getByRole("searchbox", { name: "Search primitives" });
    await expect(search).toHaveFocus();
    await userEvent.type(search, "switch");
    await expect(canvas.getByRole("heading", { name: "No matching sections" })).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Clear filters" }));
    await expect(search).toHaveFocus();
    await expect(search).toHaveValue("");
    await expect(canvas.getByRole("button", { name: "All" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    await expect(canvas.getByTestId("section-listing-row")).toBeVisible();
    await userEvent.type(search, "switch");
    await expect(canvas.getByTestId("section-inputs")).toBeVisible();
    await userEvent.click(canvas.getByRole("button", { name: "Surfaces" }));
    await expect(canvas.getByRole("button", { name: "Clear filters" })).toBeVisible();
  },
};
