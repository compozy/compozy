import type { ReactNode } from "react";

import { definePrototype, type PrototypeProps } from "@protohq/cli";

import type { ComputerStatus } from "@/systems/computers/mocks/remote-computers-types";
import type { SessionForkCodeSource } from "@/systems/session/components/session-fork-dialog-view";
import { SessionMoveDivider } from "@/systems/session/components/session-move-divider";
import {
  SessionMovedBanner,
  type SessionMovedBannerProps,
} from "@/systems/session/components/session-moved-banner";
import { SessionReleaseCheckoutDialogView } from "@/systems/session/components/session-release-checkout-dialog-view";
import {
  MOVE_MACBOOK,
  MOVE_RELEASE_DIGEST,
  MOVE_RELEASE_DIGEST_STALE,
  MOVE_RELEASE_FILES,
  MOVE_RELEASE_FILES_STALE,
  MOVE_RELEASE_IGNORED,
  MOVE_RELEASE_IGNORED_STALE,
  MOVE_RELEASE_PATH,
  MOVE_RELEASE_REGENERABLE,
  MOVE_RELEASE_SIZE,
  MOVE_STUDIO_COMPUTER,
  MOVE_TARGET_DEVBOX,
} from "@/systems/session/mocks/session-move-fixtures";

import { goToState } from "../always-on-agents-shared/go-to-state";
import { HandoffTranscript } from "../session-machine-handoff-shared/handoff-transcript";
import { HandoffWindow } from "../session-machine-handoff-shared/handoff-window";
import { SOURCE_TURNS_SETTLED } from "../session-machine-handoff-shared/handoff-fixtures";
import { ForkEarlierConversation, MovedForkDialog } from "./moved-copy-parts";
import {
  ARCHIVED_SHELF,
  FORK_TURNS,
  FORKED,
  forkedSidebar,
  MOVED_COPY,
  movedSidebar,
  type MovedSidebar,
} from "./moved-copy-scenes";

export const meta = definePrototype({
  title: "Moved copy on the MacBook",
  spec: "session-machine-handoff",
  surface: "S5 S8 S9 S10",
  route: "/sessions/$id",
  states: [
    { id: "moved", label: "Read-only copy · This session moved to devbox" },
    { id: "target-offline", label: "devbox is offline · Open waits, Fork stays" },
    { id: "target-unlinked", label: "devbox is no longer linked" },
    { id: "moved-again", label: "Moved on from devbox to studio · Open follows" },
    { id: "worktree-kept", label: "Worktree kept on MacBook · files changed after the move" },
    { id: "remove-worktree", label: "Remove worktree · files that devbox does not have" },
    { id: "remove-worktree-stale", label: "Remove worktree · changed while open, review again" },
    { id: "fork-dialog", label: "Fork · changes as of the move, new branch" },
    { id: "fork-dialog-changed", label: "Fork · only the changed worktree is left" },
    { id: "forked", label: "Forked session on the MacBook" },
    { id: "archived-list", label: "Sessions · Archived shelf with Moved to devbox" },
    { id: "write-refused", label: "Session menu · read-only actions (Open on devbox, Fork)" },
  ],
});

interface MovedScene {
  sidebar: MovedSidebar;
  status: ComputerStatus | "unlinked";
  lastSeenLabel?: string;
  chain?: boolean;
  worktree?: boolean;
}

const BASE: MovedScene = { sidebar: "reachable", status: "connected" };

const SCENES: Record<string, MovedScene> = {
  moved: BASE,
  "target-offline": {
    sidebar: "offline",
    status: "offline",
    lastSeenLabel: "Last seen 12 minutes ago",
  },
  "target-unlinked": { sidebar: "unlinked", status: "unlinked" },
  "moved-again": { sidebar: "chain", status: "connected", chain: true },
  "worktree-kept": { ...BASE, worktree: true },
  "remove-worktree": { ...BASE, worktree: true },
  "remove-worktree-stale": { ...BASE, worktree: true },
  "fork-dialog": BASE,
  "fork-dialog-changed": { ...BASE, worktree: true },
  "archived-list": BASE,
  "write-refused": BASE,
};

const FORK_SOURCE: Record<string, SessionForkCodeSource> = {
  "fork-dialog": "bundle",
  "fork-dialog-changed": "retained_changed",
};

const openOnTarget = () => undefined;

function movedBanner(scene: MovedScene): ReactNode {
  const target: SessionMovedBannerProps["target"] = {
    ...MOVE_TARGET_DEVBOX,
    status: scene.status,
    lastSeen: scene.chain ? MOVE_STUDIO_COMPUTER : null,
    lastSeenLabel: scene.lastSeenLabel ?? null,
  };
  return (
    <SessionMovedBanner
      onFork={() => goToState(scene.worktree ? "fork-dialog-changed" : "fork-dialog")}
      onOpen={openOnTarget}
      sourceName="MacBook"
      target={target}
      worktree={
        scene.worktree
          ? { reason: "changed_after_move", onRemove: () => goToState("remove-worktree") }
          : null
      }
    />
  );
}

function movedTranscript(scene: MovedScene): ReactNode {
  const reachable = scene.status === "connected";
  return (
    <HandoffTranscript
      tail={
        <SessionMoveDivider
          from={MOVE_MACBOOK}
          onOpen={openOnTarget}
          reachable={{ from: false, to: reachable }}
          to={MOVE_TARGET_DEVBOX}
        />
      }
      turns={SOURCE_TURNS_SETTLED}
    />
  );
}

function ReleaseDialog({ stale }: { stale: boolean }) {
  return (
    <SessionReleaseCheckoutDialogView
      differingFiles={stale ? MOVE_RELEASE_FILES_STALE : MOVE_RELEASE_FILES}
      ignoredCount={stale ? MOVE_RELEASE_IGNORED_STALE.length : MOVE_RELEASE_IGNORED.length}
      ignoredItems={stale ? MOVE_RELEASE_IGNORED_STALE : MOVE_RELEASE_IGNORED}
      onConfirm={() => goToState("moved")}
      onOpenChange={open => {
        if (!open) goToState("worktree-kept");
      }}
      open
      path={MOVE_RELEASE_PATH}
      pending={false}
      previewDigest={stale ? MOVE_RELEASE_DIGEST_STALE : MOVE_RELEASE_DIGEST}
      regenerableFolders={MOVE_RELEASE_REGENERABLE}
      sizeLabel={MOVE_RELEASE_SIZE}
      state={stale ? "stale" : "differs"}
      targetName="devbox"
    />
  );
}

export default function MovedCopyPrototype({ state }: PrototypeProps) {
  if (state === "forked") return <ForkedSessionWithHistory />;
  const scene = SCENES[state] ?? BASE;
  const archivedView = state === "archived-list" || state === "write-refused";
  const forkSource = FORK_SOURCE[state];

  let overlay: ReactNode = null;
  if (state === "remove-worktree") overlay = <ReleaseDialog stale={false} />;
  else if (state === "remove-worktree-stale") overlay = <ReleaseDialog stale />;
  else if (forkSource) {
    overlay = (
      <MovedForkDialog
        codeSource={forkSource}
        onClose={() => goToState(scene.worktree ? "worktree-kept" : "moved")}
        onFork={() => goToState("forked")}
      />
    );
  }

  return (
    <HandoffWindow
      active={MOVED_COPY}
      composer={{ replace: movedBanner(scene) }}
      key={state}
      movedTo="devbox"
      overlay={overlay}
      rowMenu={
        archivedView
          ? {
              open: state === "write-refused",
              onMoveToComputer: () => undefined,
              moved: { targetName: "devbox", onOpen: openOnTarget },
              onFork: () => goToState("fork-dialog"),
            }
          : null
      }
      sessions={archivedView ? ARCHIVED_SHELF : movedSidebar(scene.sidebar)}
      sidebarShelf={archivedView ? "archive" : "active"}
      transcript={movedTranscript(scene)}
    />
  );
}

/** The fork: the inherited conversation and the fork divider, then its own turns. */
function ForkedSessionWithHistory() {
  return (
    <HandoffWindow
      active={FORKED}
      composer={{ processControl: undefined }}
      sessions={forkedSidebar()}
      transcript={
        <HandoffTranscript
          head={<ForkEarlierConversation />}
          turns={FORK_TURNS}
          workingLabel="Claude on MacBook"
        />
      }
    />
  );
}
