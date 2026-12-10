import type { ComputerId } from "@/lib/computer-scope";

import { useSessionMovedSlot } from "../hooks/use-session-moved-slot";
import type { SessionPayload } from "../types";
import { SessionMovedBanner } from "./session-moved-banner";
import { SessionReleaseCheckoutDialog } from "./session-release-checkout-dialog";

export interface SessionMoveComposerSlotProps {
  session: SessionPayload;
  computerId: ComputerId;
  /** Retargets the window to the new copy ("Open on {B}"). */
  openInThisWindow?: (session: SessionPayload) => void;
}

/**
 * Takes the composer's place on a sealed copy (`_uiux.md` S5): the window keeps the transcript
 * readable and offers "Open on {B}", Fork, and "Remove worktree" when the source kept one.
 */
export function SessionMoveComposerSlot({
  session,
  computerId,
  openInThisWindow,
}: SessionMoveComposerSlotProps) {
  const slot = useSessionMovedSlot(session, computerId, openInThisWindow);
  if (!slot) return null;
  return (
    <>
      <SessionMovedBanner
        onFork={slot.onFork}
        onOpen={slot.onOpen}
        sourceName={slot.sourceName}
        target={slot.target}
        waiting={slot.waiting}
        worktree={slot.worktree}
      />
      {slot.release.open ? (
        <SessionReleaseCheckoutDialog
          computerId={computerId}
          onOpenChange={slot.release.setOpen}
          open
          session={session}
          targetName={slot.target.name}
        />
      ) : null}
    </>
  );
}
