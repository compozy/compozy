import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, userEvent, within } from "storybook/test";

import { TooltipProvider } from "@compozy/ui";

import { OsLanguageMenu } from "../os-language-menu";

const meta: Meta<typeof OsLanguageMenu> = {
  title: "systems/os/components/OsLanguageMenu",
  component: OsLanguageMenu,
  decorators: [
    Story => (
      <TooltipProvider delay={0}>
        <div className="flex min-h-80 items-end bg-rail p-4">
          <Story />
        </div>
      </TooltipProvider>
    ),
  ],
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "Rail-foot language switcher: a 40px rail item displaying the active display locale's country flag (US or Brazil), opening a searchable flag combobox.",
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

export const RailTrigger: Story = {
  args: { side: "right" },
};

export const OpenCombobox: Story = {
  args: { side: "right" },
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByRole("button", { name: /^(Language|Idioma)$/ }));
    await expect(within(document.body).getByTestId("os-rail-language-menu")).toBeInTheDocument();
  },
};
