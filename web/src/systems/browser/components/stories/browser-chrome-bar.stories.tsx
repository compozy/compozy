import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import {
  addressFixtures,
  chipFixtures,
  popupFixtures,
  windowChrome,
} from "../../mocks/browser-window-fixtures";
import { BrowserChromeBar } from "../browser-chrome-bar";

const meta: Meta<typeof BrowserChromeBar> = {
  title: "systems/browser/components/BrowserChromeBar",
  component: BrowserChromeBar,
  args: { ...windowChrome, places: addressFixtures, navigate: fn(), onOpenTab: fn() },
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The toolbar of a page. The address field offers open tabs, servers and visits, and keeps an address that cannot open.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const Ready: Story = {};

/** An open tab is a suggestion. It moves to the tab and starts no navigation. */
export const SwitchToTab: Story = {
  play: async ({ canvasElement, args }) => {
    const input = await within(canvasElement).findByRole("combobox");
    await userEvent.click(input);
    await userEvent.clear(input);
    await userEvent.type(input, "contrast");
    const page = within(canvasElement.ownerDocument.body);
    await expect(await page.findByRole("option", { name: /Switch to tab/ })).toBeVisible();
    await expect(args.navigate).not.toHaveBeenCalled();
  },
};

export const AddressCannotOpen: Story = {
  play: async ({ canvasElement }) => {
    const input = await within(canvasElement).findByRole("combobox");
    await userEvent.click(input);
    await userEvent.clear(input);
    await userEvent.type(input, "ftp://files.example{Enter}");
    const page = within(canvasElement.ownerDocument.body);
    await expect(await page.findByRole("alert")).toBeVisible();
    await expect(input).toHaveValue("ftp://files.example");
  },
};

export const BlockedPopups: Story = {
  args: { popups: popupFixtures, onOpenPopup: fn() },
  play: async ({ canvasElement }) => {
    await userEvent.click(await within(canvasElement).findByRole("button", { name: /blocked/ }));
    const page = within(canvasElement.ownerDocument.body);
    const menu = await page.findByRole("menu");
    await waitFor(() => expect(menu).toBeVisible());
  },
};

export const Loading: Story = { args: { loading: true } };

/** The load takes more than 10 seconds. The page stays on screen. */
export const SlowLoad: Story = {
  args: { loading: true, load: { stage: "stalled", host: "shop.example", onStop: fn() } },
};

/** The first item is the visited host. The field shows the rest of its name as selected text. */
export const CompletesAHost: Story = {
  play: async ({ canvasElement }) => {
    const input = await within(canvasElement).findByRole("combobox");
    await userEvent.click(input);
    await userEvent.clear(input);
    await userEvent.type(input, "weba");
    const page = within(canvasElement.ownerDocument.body);
    await expect(await page.findByRole("option", { name: /webaim\.org Open/ })).toBeVisible();
  },
};

export const AgentHasControl: Story = {
  args: { locked: true, passive: true, control: chipFixtures.passive },
};

/** On a phone, Forward is in the menu and the return action says who has control. */
export const YouHaveControlNarrow: Story = {
  args: { control: chipFixtures.you },
  render: args => (
    <div className="w-92">
      <BrowserChromeBar {...args} />
    </div>
  ),
};

/** A viewer reads the address and cannot change the page. */
export const ReadOnly: Story = {
  args: { viewer: true, locked: true, control: chipFixtures.viewer },
};
