/** The request and the reply of one attempt. A missing one is said, never left blank (US-005). */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { useMinuteNow } from "../hooks/use-minute-now";
import { askedOf, awaitsReply, isLateReply } from "../lib/exchange";
import { duration } from "../lib/format";
import type { Attempt, Case } from "../types";
import { UntrustedText } from "./untrusted-text";

/** `label` names the field where the words are missing, as the label is not on screen there. */
function Missing({ label }: { label?: string }) {
  const locale = useLocale();
  const text = m.cases_not_recorded({}, { locale });
  return <span className="text-muted-foreground">{label ? `${label}: ${text}` : text}</span>;
}

export function AskedText({
  data,
  attempt,
  label,
}: {
  data: Case;
  attempt: Attempt;
  label?: string;
}) {
  const asked = askedOf(data, attempt);
  if (!asked) return <Missing label={label} />;
  return <UntrustedText className="whitespace-pre-wrap">{asked}</UntrustedText>;
}

function Waiting({ since }: { since: string | undefined }) {
  const locale = useLocale();
  const now = useMinuteNow();
  return (
    <span className="text-muted-foreground">
      {since
        ? m.cases_reply_waiting({ duration: duration(now - Date.parse(since), locale) }, { locale })
        : m.cases_reply_waiting_start({}, { locale })}
    </span>
  );
}

export function ReplyText({
  data,
  attempt,
  label,
}: {
  data: Case;
  attempt: Attempt;
  label?: string;
}) {
  const locale = useLocale();
  if (!attempt.returned) {
    return awaitsReply(attempt) ? (
      <Waiting since={attempt.started_at} />
    ) : (
      <Missing label={label} />
    );
  }
  return (
    <>
      <UntrustedText className="whitespace-pre-wrap">{attempt.returned}</UntrustedText>
      {isLateReply(data, attempt) ? (
        <span className="block text-xs text-warning">{m.cases_reply_late({}, { locale })}</span>
      ) : null}
    </>
  );
}
