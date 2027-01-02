import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Dock, useRelativeTick } from "@compozy/ui";
import { useState } from "react";

import {
  credentialExpiryText,
  credentialItemsText,
  visibleText,
  type ApprovalDevice,
  type ApprovalScope,
} from "@/systems/credentials";

import type { SessionCredentialItem } from "../lib/session-credential-requests";
import { SessionCredentialActions } from "./session-credential-actions";
import { CredentialFields, CredentialUse } from "./session-credential-request-parts";
import { SessionCredentialStatus } from "./session-credential-status";

export interface SessionCredentialRequestProps {
  item: SessionCredentialItem;
  sessionId: string;
  device: Pick<ApprovalDevice, "context" | "key" | "offer">;
  offline: boolean;
  canAnswer: boolean;
  onApprove: (item: SessionCredentialItem, scope: ApprovalScope) => void;
  onDeny: (item: SessionCredentialItem) => void;
  onSetUp: () => void;
}

/**
 * The open request: the complete text of what an approval signs, then the decision. The text
 * scrolls and the decision stays on the screen.
 */
export function SessionCredentialRequest(props: SessionCredentialRequestProps) {
  const { item, sessionId, canAnswer } = props;
  const locale = useLocale();
  const [seconds, setSeconds] = useState(0);
  // The daemon withdrew the chosen time. It does not come back when the daemon offers it again.
  if (seconds > 0 && !item.request.offered_seconds?.includes(seconds)) setSeconds(0);
  const now = useRelativeTick(item.request.expires_at);
  return (
    <div
      className="flex min-h-0 flex-col"
      data-state={item.state.kind}
      data-testid={`session-credential-request-${item.request.request_id}`}
    >
      <div className="flex min-h-0 flex-col gap-2.5 overflow-y-auto overscroll-contain px-3 pt-2.5 pb-3">
        <div className="flex items-baseline gap-3">
          <Dock.Title className="min-w-0 wrap-anywhere">
            {item.subject
              ? m.credentials_use_question(
                  { what: credentialItemsText(item.subject.value, locale) },
                  { locale }
                )
              : m.credentials_unknown_request({}, { locale })}
          </Dock.Title>
          <Dock.Deadline className="shrink-0">
            {credentialExpiryText(item.request.expires_at, now, locale)}
          </Dock.Deadline>
        </div>
        <RequestText item={item} sessionId={sessionId} />
      </div>
      <SessionCredentialStatus {...props} now={now} seconds={seconds} />
      {canAnswer ? (
        <SessionCredentialActions {...props} onSecondsChange={setSeconds} seconds={seconds} />
      ) : null}
    </div>
  );
}

function RequestText({ item, sessionId }: { item: SessionCredentialItem; sessionId: string }) {
  const locale = useLocale();
  const { request, subject } = item;
  const agent = visibleText(subject?.value.agent ?? request.agent);
  const byOperator = subject?.value.requested_by === "operator";
  const asked =
    request.session_id === sessionId ? null : (
      <Dock.Meta className="mt-0">
        {byOperator
          ? m.credentials_asked_by_you({}, { locale })
          : m.credentials_asked_by_agent({ agent }, { locale })}
      </Dock.Meta>
    );
  if (!subject) return asked;
  const { fields, use, computer, purpose } = subject.value;
  return (
    <>
      {asked}
      <CredentialFields fields={fields} />
      <CredentialUse computer={visibleText(computer)} use={use} />
      <Dock.Body className="text-form-input leading-normal wrap-anywhere text-fg-2">
        {byOperator
          ? m.credentials_you_ran_again({}, { locale })
          : m.credentials_agent_says({ purpose: visibleText(purpose) }, { locale })}
      </Dock.Body>
    </>
  );
}
