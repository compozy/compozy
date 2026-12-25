import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_attachments";
import { ComposerPrimitive, useAui, useAuiState } from "@assistant-ui/react";
import { use } from "react";
import { SessionMessageEditContext } from "./session-message-edit-context";
import { ArrowUp } from "@compozy/ui/icons";

import { InputGroupButton } from "@compozy/ui";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { SessionPromptCapability } from "@/systems/session/lib/session-prompt-capability";
import { sessionRowKey } from "@/systems/session/lib/session-row-ref";

import {
  discardSessionTerminalQuote,
  peekSessionTerminalQuote,
} from "@/systems/session/lib/session-terminal-quote";
import { composeQuotedPrompt } from "@/systems/session/lib/session-terminal-quote-prompt";

import { sessionComposerSendBlocker } from "./hooks/use-session-composer-send-gate";
import { sessionAttachmentTileState } from "./session-attachment-tile-model";

// The session surface's one deliberate stroke override: the send arrow (like the
// transcript's small check / × receipt marks) draws at 2 so it holds its weight
// inside the filled disc; every other glyph takes the global 1.75.
export function SessionComposerSendButton({
  canPrompt,
  hasStagedQuote = false,
  onDisconnectedSend,
  onInterceptedSend,
  sessionId,
  promptEmbeddedContextCapability,
  promptImageCapability,
}: {
  canPrompt: boolean;
  hasStagedQuote?: boolean;
  /** While the live stream is down the press answers with the guard note; nothing leaves. */
  onDisconnectedSend?: () => void;
  /** The composer's interceptor claims the text (`/side`): the press goes there, not to this session. */
  onInterceptedSend?: () => void;
  sessionId: string;
  promptEmbeddedContextCapability: SessionPromptCapability;
  promptImageCapability: SessionPromptCapability;
}) {
  const locale = useLocale();
  const aui = useAui();
  const sessionKey = sessionRowKey({ sessionId, computerId: useCurrentComputerId() });
  const edit = use(SessionMessageEditContext);
  const attachments = useAuiState(state => state.composer.attachments);
  const text = useAuiState(state => state.composer.text);
  const blocker = sessionComposerSendBlocker({
    locale,
    attachments,
    promptEmbeddedContextCapability,
    promptImageCapability,
  });
  const { disabled, quoteOnly } = sessionComposerSendState({
    attachments,
    blocker,
    canPrompt,
    hasStagedQuote,
    text,
  });

  if (edit?.active) {
    return (
      <InputGroupButton
        aria-label={m.web_attachments_send({}, { locale })}
        data-testid="composer-send-button"
        disabled={disabled || edit.pending || edit.loadingFiles}
        onClick={() => {
          void edit.submit();
        }}
        size="send"
        title={blocker ?? undefined}
      >
        <ArrowUp strokeWidth={2} />
      </InputGroupButton>
    );
  }

  if (onInterceptedSend) {
    return (
      <InputGroupButton
        aria-label={m.web_attachments_send({}, { locale })}
        data-testid="composer-send-button"
        disabled={disabled}
        onClick={onInterceptedSend}
        size="send"
        title={blocker ?? undefined}
      >
        <ArrowUp strokeWidth={2} />
      </InputGroupButton>
    );
  }

  if (onDisconnectedSend) {
    // The send button stays a send button (US-018.AC-3): the guard answers the press.
    return (
      <InputGroupButton
        aria-label={m.web_attachments_send({}, { locale })}
        data-testid="composer-send-button"
        data-transport="disconnected"
        disabled={disabled}
        onClick={onDisconnectedSend}
        size="send"
        title={blocker ?? undefined}
      >
        <ArrowUp strokeWidth={2} />
      </InputGroupButton>
    );
  }

  if (quoteOnly) {
    return (
      <InputGroupButton
        aria-label={m.web_attachments_send({}, { locale })}
        data-testid="composer-send-button"
        disabled={disabled}
        onClick={() => {
          aui.thread.append(composeQuotedPrompt("", peekSessionTerminalQuote(sessionKey)));
          discardSessionTerminalQuote(sessionKey);
        }}
        size="send"
        title={blocker ?? undefined}
      >
        <ArrowUp strokeWidth={2} />
      </InputGroupButton>
    );
  }

  return (
    <ComposerPrimitive.Send
      aria-label={m.web_attachments_send({}, { locale })}
      disabled={disabled}
      title={blocker ?? undefined}
      data-testid="composer-send-button"
      render={<InputGroupButton size="send" />}
    >
      <ArrowUp strokeWidth={2} />
    </ComposerPrimitive.Send>
  );
}

/** Whether the send button is disabled, and whether a press sends only the staged terminal quote. */
function sessionComposerSendState({
  attachments,
  blocker,
  canPrompt,
  hasStagedQuote,
  text,
}: {
  attachments: readonly Parameters<typeof sessionAttachmentTileState>[0][];
  blocker: string | null | undefined;
  canPrompt: boolean;
  hasStagedQuote: boolean;
  text: string;
}): { disabled: boolean; quoteOnly: boolean } {
  const hasReadyAttachment = attachments.some(
    attachment => sessionAttachmentTileState(attachment) === "ready"
  );
  const empty = text.trim().length === 0 && !hasReadyAttachment;
  return {
    disabled: !canPrompt || Boolean(blocker) || (empty && !hasStagedQuote),
    quoteOnly: hasStagedQuote && empty,
  };
}
