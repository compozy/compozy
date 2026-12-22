import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fireEvent, userEvent, waitFor, within } from "storybook/test";

import { browserTabsFixture } from "../../mocks/browser-tabs";
import { BrowserWindowPreview } from "../../mocks/browser-window-preview";

const meta: Meta<typeof BrowserWindowPreview> = {
  title: "systems/browser/components/BrowserTabStrip",
  component: BrowserWindowPreview,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The pages of one Browser in the window head: pinned tabs, the operator's own tabs, then one tinted group for each agent.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Groups: Story = { args: { fixture: browserTabsFixture("groups") } };

/** A collapsed group shows its count and the strongest mark of its tabs. */
export const CollapsedNeedsYou: Story = {
  args: { fixture: browserTabsFixture("collapsed-attention") },
};

/** Pinned, sound, not viewed, an agent at work, asleep, loading and muted. */
export const Marks: Story = { args: { fixture: browserTabsFixture("marks") } };

export const Overflow: Story = { args: { fixture: browserTabsFixture("overflow") } };

export const AllTabs: Story = { args: { fixture: browserTabsFixture("list") } };

export const ReadOnly: Story = { args: { fixture: browserTabsFixture("read-only") } };

/** The tab leaves at once. The daemon refuses the close, and the tab returns to its place. */
export const CloseFails: Story = {
  args: { fixture: browserTabsFixture("close-failed") },
  play: async ({ canvasElement }) => {
    const strip = within(canvasElement);
    const name = /^Order confirmed/;
    strip.getByRole("tab", { name }).focus();
    await userEvent.keyboard("{Delete}");
    await expect(strip.queryByRole("tab", { name })).toBeNull();
    await waitFor(() => expect(strip.getByRole("tab", { name })).toBeVisible(), { timeout: 2000 });
  },
};

/** A tab moves inside its group. The strip shows the new order before the drop. */
export const Drag: Story = {
  args: { fixture: browserTabsFixture("groups") },
  play: async ({ canvasElement }) => {
    const strip = within(canvasElement);
    const from = strip.getByRole("tab", { name: /^Order confirmed/ }).getBoundingClientRect();
    const to = strip.getByRole("tab", { name: /^Style the Payment/ }).getBoundingClientRect();
    const y = from.top + from.height / 2;
    const pointer = { pointerId: 1, pointerType: "mouse", button: 0, buttons: 1, clientY: y };
    const tab = strip.getByRole("tab", { name: /^Order confirmed/ });
    await fireEvent.pointerDown(tab, { ...pointer, clientX: from.left + 40 });
    await fireEvent.pointerMove(tab, { ...pointer, clientX: to.left + 8 });
    await waitFor(() =>
      expect(
        strip.getAllByRole("tab").findIndex(item => item.textContent.startsWith("Order confirmed"))
      ).toBe(2)
    );
  },
};
