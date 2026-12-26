import * as m from "@compozy/i18n/messages/composer_states";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { RotateCcw } from "@compozy/ui/icons";
import { useState } from "react";

import { SessionSentMessage } from "@/components/assistant-ui/session-sent-message";
import { createClientId } from "@/lib/client-id";
import { type SessionPayload, SessionSideQuestionNotice } from "@/systems/session";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import { SESSION_ATTACHMENT_DATA_TYPE } from "@/systems/session/lib/attachment-kinds";

type FirstMessage = NonNullable<NonNullable<SessionPayload["derivation"]>["first_message"]>;

/** `requested` waits for its answer, and `accepted` for the turn it started. */
type Resend = "none" | "requested" | "accepted";

/**
 * The question that opened a side chat, until its agent gets it. While the agent starts it reads as
 * a sent message. If the turn ended first, it says so and offers to send the question again.
 */
export function SessionSideFirstQuestion({
  side,
  workspaceId,
  message,
  running,
  canSend,
}: {
  side: SessionPayload;
  workspaceId: string;
  message: FirstMessage;
  running: boolean;
  canSend: boolean;
}) {
  const locale = useLocale();
  const runtime = useSessionRuntimeRenderContext();
  const [resend, setResend] = useState<Resend>("none");
  // The new turn is visible: its end decides the notice again.
  if (running && resend === "accepted") setResend("none");
  const waiting = running || side.state === "starting" || resend !== "none";
  const text = message.text ?? "";
  const attachments = message.attachments ?? [];
  const sendDetachedPrompt = runtime?.sendDetachedPrompt;

  const sendAgain = () => {
    if (!sendDetachedPrompt) return;
    setResend("requested");
    sendDetachedPrompt({
      id: createClientId(),
      role: "user",
      parts: [
        ...(text ? [{ type: "text" as const, text }] : []),
        ...attachments.map(ref => ({ type: SESSION_ATTACHMENT_DATA_TYPE, data: ref })),
      ],
    }).then(
      () => setResend("accepted"),
      // The runtime reports a refused or failed send in the composer.
      () => setResend("none")
    );
  };

  return (
    <SessionSentMessage
      attachments={attachments.map(({ id, name, mime_type, bytes }) => ({
        id,
        name,
        mimeType: mime_type,
        bytes,
      }))}
      computerId={side.computerId}
      notice={
        waiting ? null : (
          <SessionSideQuestionNotice
            actions={
              canSend && sendDetachedPrompt ? (
                <Button
                  data-testid="side-chat-send-again"
                  onClick={sendAgain}
                  size="sm"
                  type="button"
                  variant="outline"
                >
                  <RotateCcw aria-hidden="true" data-icon="inline-start" />
                  {m.composer_states_side_send_again({}, { locale })}
                </Button>
              ) : null
            }
            detail={side.runtime.failure}
            message={m.composer_states_side_question_undelivered({}, { locale })}
          />
        )
      }
      sessionId={side.id}
      text={text}
      workspaceId={workspaceId}
    />
  );
}
