import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import { MOVE_DEVBOX_COMPUTER, MOVE_STUDIO_COMPUTER } from "../../mocks/session-move-fixtures";
import { SessionMovedBanner } from "../session-moved-banner";

const devbox = { ...MOVE_DEVBOX_COMPUTER, status: "connected" as const };

const meta: Meta<typeof SessionMovedBanner> = {
  title: "systems/session/components/SessionMovedBanner",
  component: SessionMovedBanner,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "The moved copy's composer slot (`_uiux.md` S5): the session runs on another computer, this copy is read-only. Open on the target, Fork here, and Remove worktree when the worktree was kept.",
      },
    },
  },
  args: { target: devbox, sourceName: "MacBook", onOpen: fn(), onFork: fn() },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** devbox is reachable: Open on devbox. */
export const TargetReachable: Story = {};

/** devbox is offline: Open waits, Fork stays. */
export const TargetOffline: Story = {
  args: { target: { ...devbox, status: "offline", lastSeenLabel: "Last seen 12 minutes ago" } },
};

/** devbox is no longer linked: Fork is the only action. */
export const TargetUnlinked: Story = { args: { target: { ...devbox, status: "unlinked" } } };

/** The session moved on to studio: Open goes to where the chain ends now. */
export const ChainResolved: Story = {
  args: { target: { ...devbox, openOn: MOVE_STUDIO_COMPUTER } },
};

/** The chain stopped after studio: studio is the last location the resolver verified. */
export const ChainUnresolved: Story = {
  args: { target: { ...devbox, openOn: MOVE_STUDIO_COMPUTER, lastSeen: MOVE_STUDIO_COMPUTER } },
};

/** The worktree was kept because files changed after the move. */
export const WorktreeKept: Story = {
  args: { worktree: { reason: "changed_after_move", onRemove: fn() } },
};

/** "Release and move": the worktree changed after the operator reviewed it, so it stayed. */
export const WorktreeChangedAfterReview: Story = {
  args: { worktree: { reason: "changed_after_release_preview", onRemove: fn() } },
};

/** Another session uses the worktree. */
export const WorktreeShared: Story = {
  args: { worktree: { reason: "shared", onRemove: fn() } },
};

/** Committed, not yet active on devbox: Fork only. */
export const WaitingForTarget: Story = { args: { waiting: true } };

/** The saved changes expired: Fork starts from the branch tip. */
export const BundleExpired: Story = {
  args: {
    forkNote: "Fork starts from the branch tip. Uncommitted changes are not available anymore.",
  },
};
