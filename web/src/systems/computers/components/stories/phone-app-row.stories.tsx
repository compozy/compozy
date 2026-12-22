import type { Meta, StoryObj } from "@storybook/react-vite";

import { CenteredSurface } from "@/storybook/story-layout";

import { phoneAppLinks } from "../../lib/phone-app-links";
import { PhoneAppRow } from "../phone-app-row";

const meta = {
  title: "systems/computers/components/PhoneAppRow",
  component: PhoneAppRow,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <CenteredSurface className="p-2">
        <div className="w-full max-w-xl border-y border-line-soft">
          <Story />
        </div>
      </CenteredSurface>
    ),
  ],
} satisfies Meta<typeof PhoneAppRow>;

export default meta;
type Story = StoryObj<typeof meta>;

export const InBothStores: Story = {
  args: {
    links: phoneAppLinks({ appStoreId: "1234567890", googlePlayPackage: "com.compozy.app" }),
  },
};

/** The row does not render before a store has the app. */
export const NotPublished: Story = {
  args: { links: phoneAppLinks({ appStoreId: null, googlePlayPackage: null }) },
};
