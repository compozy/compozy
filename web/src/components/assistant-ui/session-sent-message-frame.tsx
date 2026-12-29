import type { ReactNode } from "react";

/** The place of a sent message in the transcript: right-aligned, with the row spacing of `UserMessage`. */
export function SessionSentMessageFrame({ children }: { children: ReactNode }) {
  return (
    <div
      className="flex w-full min-w-0 justify-end pt-1 pb-transcript-turn-gap"
      data-testid="session-sent-message"
    >
      <div className="flex max-w-[80%] min-w-0 flex-col items-end gap-transcript-meta-gap">
        {children}
      </div>
    </div>
  );
}
