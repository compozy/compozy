import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

import { MessageClampToggle } from "./message-clamp-toggle";
import { MESSAGE_CLAMPED_CLASS, useMessageClamp } from "./use-message-clamp";
import { USER_MESSAGE_BUBBLE_CLASS } from "./user-message-bubble-class";

/**
 * The one message surface in the transcript: a right-aligned, borderless,
 * softly rounded block on the 4.5% ink wash. No avatar, no role label, no
 * shadow. Long messages clamp behind a fade mask with a quiet "Show more"
 * toggle; the message's actions remain visible below it (see `MessageActions`).
 */
export function UserMessageBubble({
  children,
  subdued = false,
}: {
  children: ReactNode;
  /** Guidance superseded by a later steer: one ink step quieter, never removed (US-001.EC-3). */
  subdued?: boolean;
}) {
  const { contentRef, clampable, clamped, expanded, toggle } = useMessageClamp();

  return (
    <>
      <div
        ref={contentRef}
        data-testid="user-message-bubble"
        data-clamped={clamped || undefined}
        data-subdued={subdued || undefined}
        className={cn(
          USER_MESSAGE_BUBBLE_CLASS,
          subdued ? "text-subtle" : "text-fg",
          clamped ? MESSAGE_CLAMPED_CLASS : null
        )}
      >
        {children}
      </div>
      <MessageClampToggle
        clampable={clampable}
        expanded={expanded}
        onToggle={toggle}
        testId="user-message-clamp-toggle"
      />
    </>
  );
}
