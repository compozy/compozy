import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, within } from "storybook/test";

import {
  sessionMoveDialogModel,
  type SessionMoveDialogModelInput,
} from "../../lib/session-move-dialog-model";
import type { SessionMoveTargetRow } from "../../lib/session-move-view";
import {
  MOVE_BLOCKING_CHILDREN,
  MOVE_CAPTURE,
  MOVE_IGNORED_WORKSPACE_ROOT,
  MOVE_IGNORED_WORKTREE,
  MOVE_MACBOOK,
  MOVE_PROFILES,
  MOVE_RELEASE_FILES_STALE,
  MOVE_STEPS_COPYING,
  MOVE_STEPS_FAILED,
  MOVE_STEPS_FREEZING,
  MOVE_STEPS_OVERSIZE,
  MOVE_STEPS_PREPARING,
  MOVE_STEPS_WAITING,
  MOVE_TARGET_DEVBOX_CLONE,
  MOVE_TARGET_DEVBOX_DEFAULT,
  MOVE_TARGET_DEVBOX_DERIVED,
  MOVE_TARGET_DEVBOX_FALLBACK,
  MOVE_TARGET_DEVBOX_RELEASE,
  MOVE_TARGET_STUDIO,
  MOVE_TARGETS_FLEET,
  MOVE_TARGETS_REFUSED,
  MOVE_WRITERS_CHANGED,
  MOVE_WRITERS_WITH_TERMINAL,
} from "../../mocks/session-move-fixtures";
import { SessionMoveChildrenView } from "@/systems/session/components/session-move-children-view";
import { SessionMoveReleaseBlock } from "../session-move-release-block";
import { SessionMoveToComputerDialogView } from "../session-move-to-computer-dialog-view";

const DEVBOX_ID = MOVE_TARGET_DEVBOX_DEFAULT.computerId;

const meta: Meta<typeof SessionMoveToComputerDialogView> = {
  title: "systems/session/components/SessionMoveToComputerDialogView",
  component: SessionMoveToComputerDialogView,
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          "Continue on another computer (`_uiux.md` S2, S3). The operator picks a linked computer; the dialog shows what moves, what stops and the notes that are true for that computer, then stays open with the step list while the move runs.",
      },
    },
  },
  args: {
    open: true,
    onOpenChange: fn(),
    onSelect: fn(),
    onSubmit: fn(),
    onCancelMove: fn(),
    onOpenComputers: fn(),
    onMessageChange: fn(),
    message: "",
    source: MOVE_MACBOOK,
    phase: "choose",
    capture: MOVE_CAPTURE,
    writers: MOVE_WRITERS_WITH_TERMINAL,
    profile: { value: "prof_work", options: MOVE_PROFILES, onChange: fn() },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The args a `choose` state gets from the same view model the container uses. */
function choose(
  target: SessionMoveTargetRow,
  input: Partial<SessionMoveDialogModelInput> = {},
  targets: readonly SessionMoveTargetRow[] = [target, MOVE_TARGET_STUDIO]
) {
  const model = sessionMoveDialogModel({
    targets,
    selectedId: target.computerId,
    ignored: MOVE_IGNORED_WORKTREE,
    pullRequestLabel: "PR #412",
    ...input,
  });
  return {
    targets,
    selectedId: target.computerId,
    notes: model.notes,
    primaryLabel: model.primaryLabel,
    releaseBlock: model.releaseHold ? (
      <SessionMoveReleaseBlock
        branch={model.releaseHold.branch}
        files={model.releaseHold.files}
        ignoredCount={model.releaseHold.ignoredCount}
        targetName={target.name}
      />
    ) : null,
  };
}

/** Loading preflight: skeleton rows while the computers answer. */
export const LoadingPreflight: Story = {
  args: { loading: true, targets: [], selectedId: null, primaryLabel: "Move", capture: null },
};

/** Eligible: devbox chosen; the ignored-files warning applies to this managed worktree (Q19). */
export const Eligible: Story = { args: choose(MOVE_TARGET_DEVBOX_DEFAULT) };

/** Eligible from the project root: no warning, the checkout keeps its changes. */
export const EligibleWorkspaceRoot: Story = {
  args: choose(MOVE_TARGET_DEVBOX_DEFAULT, { ignored: MOVE_IGNORED_WORKSPACE_ROOT }),
};

/** The ignored-items size is a lower bound: "at least 312 MB". */
export const IgnoredFilesPartialSize: Story = {
  args: choose(MOVE_TARGET_DEVBOX_DEFAULT, {
    ignored: { ...MOVE_IGNORED_WORKTREE, partial: true },
  }),
};

/** Q20: the branch is checked out in devbox's project root, so the session uses a new name. */
export const DerivedBranch: Story = { args: choose(MOVE_TARGET_DEVBOX_DERIVED) };

/** The session's model is not on devbox: the default model takes over. */
export const RuntimeFallback: Story = { args: choose(MOVE_TARGET_DEVBOX_FALLBACK) };

/** The operator picked another profile on devbox. */
export const ProfilePicked: Story = {
  args: {
    ...choose(MOVE_TARGET_DEVBOX_DEFAULT),
    profile: { value: "prof_personal", options: MOVE_PROFILES, onChange: fn() },
  },
};

/** No other computer is linked: empty state with Open Computers. */
export const NoLinkedComputer: Story = {
  tags: ["play-fn"],
  args: { targets: [], selectedId: null, primaryLabel: "Move" },
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await expect(await body.findByTestId("session-move-empty")).toHaveTextContent(
      "No other computer"
    );
    await expect(body.getByTestId("session-move-submit")).toBeDisabled();
  },
};

/**
 * Unavailable computers stay visible with their reason: offline, an old version, a link without
 * the scope, no agents, not admitting, a diverged branch and a held branch.
 */
export const UnavailableComputers: Story = {
  args: {
    ...choose(MOVE_TARGET_DEVBOX_DEFAULT, {}, MOVE_TARGETS_REFUSED),
    defaultPickerOpen: true,
    defaultUnavailableOpen: true,
  },
};

/** A large account: the searchable picker with eligible computers first. */
export const ManyComputers: Story = {
  args: { ...choose(MOVE_TARGET_DEVBOX_DEFAULT, {}, MOVE_TARGETS_FLEET), defaultPickerOpen: true },
};

/** US-008: devbox has no copy of the project and clones the origin. */
export const ProjectMissing: Story = { args: choose(MOVE_TARGET_DEVBOX_CLONE) };

/** US-009.EC-2: this session's kept worktree on devbox holds the branch. */
export const ReleaseAndMove: Story = { args: choose(MOVE_TARGET_DEVBOX_RELEASE) };

/** Start answered `409 release_preview_stale`: the fresh list, the same selection. */
export const ReleasePreviewStale: Story = {
  args: {
    ...choose(MOVE_TARGET_DEVBOX_RELEASE),
    releaseBlock: (
      <SessionMoveReleaseBlock
        branch={MOVE_TARGET_DEVBOX_RELEASE.releaseHold!.branch}
        files={MOVE_RELEASE_FILES_STALE}
        ignoredCount={5}
        stale
        targetName="devbox"
      />
    ),
  },
};

/** The whole session cannot move: one reason from `_dx.md` §Errors. */
export const SessionRefusal: Story = {
  args: {
    targets: [MOVE_TARGET_DEVBOX_DEFAULT],
    selectedId: null,
    primaryLabel: "Move",
    sessionRefusal: {
      message: "Answer the pending question first.",
      actionLabel: "Open session",
      onAction: fn(),
    },
  },
};

export const ChildRecovery: Story = {
  args: {
    targets: [],
    selectedId: null,
    primaryLabel: "Move",
    sessionRefusal: {
      message:
        "Close open side chats and stop this session’s subagents or child sessions, then try again.",
    },
    onRetryPreflight: fn(),
  },
  render: args => (
    <SessionMoveToComputerDialogView
      {...args}
      refusalDetails={
        <SessionMoveChildrenView
          items={MOVE_BLOCKING_CHILDREN}
          fetching={false}
          failed={false}
          pending={false}
          error={null}
          onClose={fn()}
        />
      }
    />
  ),
};

export const PreflightRetry: Story = {
  args: {
    targets: [],
    selectedId: null,
    capture: null,
    profile: null,
    writers: [],
    primaryLabel: "Move",
    sessionRefusal: {
      message: "Couldn't check the computers: 503",
      actionLabel: "Try again",
      onAction: fn(),
    },
  },
};

/** A turn runs: the move waits for it. */
export const RunningTurn: Story = {
  args: choose(MOVE_TARGET_DEVBOX_DEFAULT, { turnRunning: true }),
};

/** Start answered `409 move_writers_changed`: the fresh list, the same selection. */
export const WritersChangedAtStart: Story = {
  args: {
    ...choose(MOVE_TARGET_DEVBOX_DEFAULT),
    writers: MOVE_WRITERS_CHANGED,
    writersNotice: "changed",
  },
};

/** Submitting: the controls lock while the start request runs. */
export const Submitting: Story = {
  args: { ...choose(MOVE_TARGET_DEVBOX_DEFAULT), pending: true },
};

/** Q21: new processes started after the confirm. Nothing has stopped yet. */
export const WritersReview: Story = {
  args: {
    targets: [MOVE_TARGET_DEVBOX_DEFAULT],
    selectedId: DEVBOX_ID,
    phase: "writers-changed",
    writers: MOVE_WRITERS_CHANGED,
    primaryLabel: "Stop and move",
  },
};

/** The confirm found yet another list: review again. */
export const WritersReviewChangedAgain: Story = {
  args: { ...WritersReview.args, writersNotice: "changed-again" },
};

const running = {
  targets: [MOVE_TARGET_DEVBOX_DEFAULT],
  selectedId: DEVBOX_ID,
  phase: "progress" as const,
  primaryLabel: "Move to devbox",
};

/** Freezing: the writers stop before the copy. */
export const Freezing: Story = { args: { ...running, steps: MOVE_STEPS_FREEZING } };

/** Exporting with the bytes copied so far. */
export const Exporting: Story = { args: { ...running, steps: MOVE_STEPS_COPYING } };

/** Preparing on devbox, with the long project setup running. */
export const SetupRunning: Story = { args: { ...running, steps: MOVE_STEPS_PREPARING } };

/** Committed: it cannot be cancelled and waits for devbox to start the session. */
export const CommittedWaiting: Story = {
  args: {
    ...running,
    steps: MOVE_STEPS_WAITING,
    committed: true,
    stepsNote: "Waiting for devbox to start the session.",
  },
};

/** Failed before the commit: the session stays on the MacBook with all its changes. */
export const Failed: Story = {
  args: {
    ...running,
    phase: "failed",
    steps: MOVE_STEPS_FAILED,
    primaryLabel: "Try again",
    stepsNote:
      "The session stays on MacBook with all its changes. Stopped: dev server. It was not restarted.",
  },
};

/** Post-freeze oversize: the changes grew past the limit during the copy. */
export const FailedOversize: Story = {
  args: {
    ...running,
    phase: "failed",
    steps: MOVE_STEPS_OVERSIZE,
    primaryLabel: "Try again",
    stepsNote:
      "Stopped: dev server, Terminal 2. They were not restarted. Commit and push, or raise the limit.",
  },
};
