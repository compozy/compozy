import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import {
  MOVE_FORK_BRANCH,
  MOVE_FORK_COMMITTED_CHILD,
  MOVE_FORK_PREVIEW,
  MOVE_SESSION_TITLE,
} from "../../mocks/session-move-fixtures";
import { SessionForkDialogView, type SessionForkMovedCopy } from "../session-fork-dialog-view";

const moved: SessionForkMovedCopy = {
  sourceName: "MacBook",
  targetName: "devbox",
  branch: MOVE_FORK_BRANCH,
  codeSource: "bundle",
};

const meta: Meta<typeof SessionForkDialogView> = {
  title: "systems/session/components/SessionForkDialogView/MovedCopy",
  component: SessionForkDialogView,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Fork of a moved copy (`_uiux.md` S9): the new branch, where the code comes from, and a note that the fork and the session on the target can diverge.",
      },
    },
  },
  args: {
    open: true,
    onOpenChange: fn(),
    agentName: "general",
    provider: "claude",
    previewView: MOVE_FORK_PREVIEW,
    nativeClone: false,
    previewRefusal: null,
    onRetryPreview: fn(),
    submitError: null,
    committedChild: MOVE_FORK_COMMITTED_CHILD,
    fenceConflict: false,
    isSubmitting: false,
    canSubmit: true,
    onSubmit: fn(),
    sourceTitle: MOVE_SESSION_TITLE,
    moved,
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** `bundle` or `retained_matching`: the changes as of the move. */
export const ChangesAsOfMove: Story = {};

/** `retained_changed`: the kept checkout changed after the move. */
export const CurrentCheckout: Story = {
  args: { moved: { ...moved, codeSource: "retained_changed" } },
};

/** `branch_tip`: the saved changes expired and the worktree is gone. */
export const BranchTipOnly: Story = { args: { moved: { ...moved, codeSource: "branch_tip" } } };

/** Committed, but devbox has not started the session. */
export const MoveNotFinished: Story = { args: { moved: { ...moved, waiting: true } } };
