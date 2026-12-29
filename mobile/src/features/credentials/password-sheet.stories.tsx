import type { Meta, StoryObj } from "@storybook/react-native";

import { fixtureApprovingPhone } from "@/data/fixture-credentials";
import { FIXTURE_NOW } from "@/data/fixtures";
import { SheetFrame } from "@/gallery/screen-frames";

import { PasswordSheet } from "./password-sheet";
import { storyPassword, sudoRequest } from "./story-passwords";

const noop = () => undefined;

const meta = {
  title: "Screens/Password requests of a session",
  component: PasswordSheet,
  args: {
    requests: [storyPassword(), storyPassword(sudoRequest)],
    phone: fixtureApprovingPhone,
    now: FIXTURE_NOW,
    onApprove: noop,
    onDeny: noop,
    onRevoke: async () => undefined,
    onSetUp: noop,
  },
  parameters: { gallery: "screen" },
  decorators: [
    Story => (
      <SheetFrame>
        <Story />
      </SheetFrame>
    ),
  ],
} satisfies Meta<typeof PasswordSheet>;

export default meta;
type Story = StoryObj<typeof meta>;

export const SeveralRequests: Story = {};

export const OneRequest: Story = { args: { requests: [storyPassword()] } };
