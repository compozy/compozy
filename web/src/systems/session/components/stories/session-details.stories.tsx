import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { Sheet } from "@compozy/ui";

import { ComputerChip } from "@/systems/computers";
import { COMPUTERS_PRO } from "@/systems/computers/mocks/remote-computers-fixtures";

import type { UseSessionTopbarSlotInput } from "../../hooks/session-topbar-actions";
import { linkCount } from "../../lib/session-linked-work";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionPayload } from "../../types";
import { SessionDetails } from "../session-actions-menu";

const DEVBOX = COMPUTERS_PRO.find(computer => computer.name === "devbox")!;

function detailsInput(session: SessionPayload): UseSessionTopbarSlotInput {
  return {
    session,
    isStopping: false,
    isUnarchiving: false,
    inspectorOpen: false,
    reviewOpen: false,
    sidebarOpen: false,
    linkedWork: {
      items: [],
      lead: null,
      count: linkCount([]),
      refreshing: false,
      clipped: false,
      setClipped: fn(),
      refresh: fn(),
      unlink: fn(),
    },
    onInspectorToggle: fn(),
    onReviewToggle: fn(),
    onSidebarToggle: fn(),
    onStop: fn(),
    onUnarchive: fn(),
  };
}

const meta = {
  title: "systems/session/components/SessionDetails",
  component: SessionDetails,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <Sheet open>
        <Story />
      </Sheet>
    ),
  ],
  args: {
    title: "Fix the webhook retry order",
    project: "api",
    agent: "General",
    computer: <ComputerChip computer={DEVBOX} />,
    linkedWork: null,
    input: detailsInput(primarySessionFixture),
  },
} satisfies Meta<typeof SessionDetails>;
export default meta;
type Story = StoryObj<typeof meta>;

/** Auto sent the session to another computer, which could not fetch origin first. */
export const PlacedByAuto: Story = {
  args: {
    input: detailsInput({
      ...primarySessionFixture,
      placement: {
        reason: "local_full",
        message: "This computer is at its automatic limit (12 of 12 agents).",
        occupied: 12,
        limit: 12,
        from_computer: "office-mac",
        starting_commit: "a1b2c3d4e5f60718293a4b5c6d7e8f9012345678",
        fetch_warning: "Could not update from origin.",
      },
    }),
  },
};

/** The operator selected the computer, so there is no reason to show. */
export const NotPlacedByAuto: Story = {};
