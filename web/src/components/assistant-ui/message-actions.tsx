import * as m from "@compozy/i18n/messages/web_chat";
import { useLocale } from "@compozy/i18n/react";
import { useAuiState } from "@assistant-ui/react";
import { use, useMemo, type ReactNode } from "react";

import { cn } from "@/lib/utils";
import {
  formatMessageTimestamp,
  formatMessageTimestampFull,
} from "@/systems/session/lib/format-timestamp";
import {
  SessionForkMessageAction,
  SessionRewindMessageAction,
  SessionRewindToHereAction,
  SessionSendToMainAction,
  useSessionMessageActionGate,
} from "@/systems/session";
import { CopyIconButton } from "@compozy/ui";
import { SessionSpeechAction } from "@/systems/session/components/session-speech";
import { SpeechContext } from "@/systems/session/lib/session-speech-context";
import { prepareAssistantSpeech } from "./session-speech-markdown";
import { deriveMessageActions } from "./message-actions.logic";
import { useSessionThreadReadOnly } from "./hooks/use-session-thread-read-only";

const ACTIONS_CLASS_NAME =
  "flex min-w-0 flex-wrap items-center gap-1.5 text-transcript-meta text-muted-foreground tabular-nums";

export interface MessageActionsProps {
  /** `start` aligns the row under a flat assistant message; `end` under the right-aligned user bubble. */
  align: "start" | "end";
  copyLabel: string;
  testId: string;
  speechEligible?: boolean;
}

interface ActionMessage {
  id: string;
  role: string;
  content?: unknown;
  status?: { type?: string };
}

function AssistantReadAloudAction({ message }: { message: ActionMessage }) {
  const hasScope = use(SpeechContext) !== null;
  const { id, content } = message;
  const prepared = useMemo(
    () => (hasScope ? prepareAssistantSpeech({ id, content }) : ({ kind: "empty" } as const)),
    [id, content, hasScope]
  );
  return <SessionSpeechAction messageId={id} prepared={prepared} />;
}

function AssistantActionItems({
  copy,
  timestamp,
  source,
  message,
  speechEligible,
  streaming,
}: {
  copy: ReactNode;
  timestamp: ReactNode;
  source: string;
  message: ActionMessage;
  speechEligible: boolean;
  streaming: boolean;
}) {
  return (
    <>
      {copy}
      {speechEligible && !streaming && message.role === "assistant" ? (
        <AssistantReadAloudAction message={message} />
      ) : null}
      {streaming ? null : <SessionSendToMainAction text={source} />}
      {timestamp ? (
        <>
          <span aria-hidden="true" className="size-[3px] rounded-full bg-line-strong" />
          {timestamp}
        </>
      ) : null}
    </>
  );
}

export function MessageActions({
  align,
  copyLabel,
  testId,
  speechEligible = false,
}: MessageActionsProps) {
  const locale = useLocale();

  const message = useAuiState(state => state.message as ActionMessage);
  const { source, timestampMs, streaming, visible } = deriveMessageActions(message);
  const readOnly = useSessionThreadReadOnly();
  const gate = useSessionMessageActionGate();
  const hasCopy = source.length > 0;
  // Attachment-only durable user messages have empty text but still expose Fork and Rewind to here.
  const hasDurableUserActions = align === "end" && !readOnly && gate.durable;

  if (!visible && !hasDurableUserActions) {
    return null;
  }

  const timestamp =
    timestampMs !== null ? (
      <time
        data-testid={`${testId}-timestamp`}
        dateTime={new Date(timestampMs).toISOString()}
        title={formatMessageTimestampFull(timestampMs, locale)}
        className="text-subtle tabular-nums"
      >
        {formatMessageTimestamp(timestampMs, locale)}
      </time>
    ) : null;

  const copy = hasCopy ? (
    <CopyIconButton
      value={source}
      copyLabel={copyLabel}
      copiedLabel={m.web_chat_copied({}, { locale })}
      copiedToastLabel={m.web_chat_message_copied({}, { locale })}
      copyFailedToastLabel={m.web_chat_couldnt_copy_message({}, { locale })}
      disabled={streaming && source.length === 0}
      variant="quiet"
      data-testid={`${testId}-copy`}
    />
  ) : null;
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
              <SessionRewindToHereAction />
            </>
          )}
        </>
      ) : (
        <AssistantActionItems
          copy={copy}
          timestamp={timestamp}
          source={source}
          message={message}
          speechEligible={speechEligible}
          streaming={streaming}
        />
      )}
    </div>
  );
}
