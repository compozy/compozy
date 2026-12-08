/**
 * The session row's `…` menu from the production `sessionMenuTree`, so the draft cannot drift
 * from the shipped verbs. The host passes `onMoveToComputer`, which adds "Continue on another
 * computer…" under Move ▸ after "Move to profile".
 */
import { Ellipsis } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import { sessionMenuTree } from "@/systems/session/lib/session-menu-tree";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";
import { MOVE_SESSION_TITLE } from "@/systems/session/mocks/session-move-fixtures";
import type { SessionPayload } from "@/systems/session/types";

import { SessionDropdownMenu } from "../session-menus/session-menu";
import { HANDOFF_SESSION_ID } from "./handoff-fixtures";

const ignore = () => undefined;

export const HANDOFF_SESSION_PAYLOAD: SessionPayload = {
  ...primarySessionFixture,
  id: HANDOFF_SESSION_ID,
  name: MOVE_SESSION_TITLE,
  type: "user",
  state: "active",
  archived_at: null,
  pinned_at: null,
  lineage: undefined,
};

export interface HandoffSessionMenuProps {
  /** Starts expanded, with Move ▸ open, for the gallery state. */
  open?: boolean;
  onMoveToComputer: () => void;
}

export function HandoffSessionMenu({ open = false, onMoveToComputer }: HandoffSessionMenuProps) {
  const nodes = sessionMenuTree({
    session: HANDOFF_SESSION_PAYLOAD,
    actions: {
      pendingAction: null,
      onRename: ignore,
      onStop: ignore,
      onArchive: ignore,
      onUnarchive: ignore,
      onDelete: ignore,
      onMoveToLater: ignore,
      onPin: ignore,
    },
    testIdPrefix: "session-row",
    onContinue: ignore,
    onFork: ignore,
    onSameSetup: ignore,
    onMoveUnder: ignore,
    profileTargets: [{ id: "prof-personal", name: "Personal" }],
    onMoveToProfile: ignore,
    onMoveToComputer,
    onCopy: ignore,
  });
  return (
    <SessionDropdownMenu
      align="start"
      nodes={nodes}
      open={open}
      openSubs={open ? ["move"] : undefined}
      trigger={
        <Button
          aria-label="Session actions"
          className="relative z-10 -my-1"
          size="icon-xs"
          type="button"
          variant="quiet"
        >
          <Ellipsis aria-hidden="true" className="size-3.5" />
        </Button>
      }
    />
  );
}
