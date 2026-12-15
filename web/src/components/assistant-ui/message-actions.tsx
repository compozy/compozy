import { useAuiState } from "@assistant-ui/react";

import { cn } from "@/lib/utils";
import {
  formatMessageTimestamp,
  formatMessageTimestampFull,
} from "@/systems/session/lib/format-timestamp";
import { SessionForkMessageAction, SessionRewindMessageAction } from "@/systems/session";
import { CopyIconButton } from "@compozy/ui";
import { deriveMessageActions } from "./message-actions.logic";
import { useSessionThreadReadOnly } from "./hooks/use-session-thread-read-only";

const ACTIONS_CLASS_NAME =
  "flex min-w-0 flex-wrap items-center gap-1.5 text-transcript-meta text-muted-foreground tabular-nums";

export interface MessageActionsProps {
  /** `start` aligns the row under a flat assistant message; `end` under the right-aligned user bubble. */
  align: "start" | "end";
  copyLabel: string;
  testId: string;
}

export function MessageActions({ align, copyLabel, testId }: MessageActionsProps) {
  const message = useAuiState(
    state => state.message as { content?: unknown; status?: { type?: string } }
  );
  const { source, timestampMs, streaming, visible } = deriveMessageActions(message);
  const readOnly = useSessionThreadReadOnly();

  if (!visible) {
    return null;
  }

  const timestamp =
    timestampMs !== null ? (
      <time
        data-testid={`${testId}-timestamp`}
        dateTime={new Date(timestampMs).toISOString()}
        title={formatMessageTimestampFull(timestampMs)}
        className="text-subtle tabular-nums"
      >
        {formatMessageTimestamp(timestampMs)}
      </time>
    ) : null;

  const copy = (
    <CopyIconButton
      value={source}
      copyLabel={copyLabel}
      copiedLabel="Copied"
      copiedToastLabel="Message copied"
      copyFailedToastLabel="Couldn't copy message"
      disabled={streaming && source.length === 0}
      variant="quiet"
      data-testid={`${testId}-copy`}
    />
  );
  return (
    <div
      data-testid={testId}
      className={cn(ACTIONS_CLASS_NAME, align === "end" ? "justify-end" : "justify-start")}
    >
      {align === "end" ? (
        <>
          {timestamp}
          {copy}
          {readOnly ? null : (
            <>
              <SessionForkMessageAction />
              <SessionRewindMessageAction />
            </>
          )}
        </>
      ) : (
        <>
          {copy}
          {timestamp ? (
            <>
              <span aria-hidden="true" className="size-[3px] rounded-full bg-line-strong" />
              {timestamp}
            </>
          ) : null}
        </>
      )}
    </div>
  );
}
