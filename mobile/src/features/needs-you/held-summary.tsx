import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";

import { Text, useAnnouncement } from "@/components/ui";
import type { Approval, HeldAction } from "@/data/held-actions";
import { formatElapsed, formatShortTime } from "@/lib/time";
import { permissionTitle } from "./permission-request";
import { permissionToolName } from "./terminal-request";

function heldTitle({ operation, approval }: HeldAction, locale: ReturnType<typeof useLocale>) {
  return operation?.tool_id
    ? permissionTitle(permissionToolName(null, operation.tool_id), null, locale)
    : (approval?.title ?? approval?.tool_id ?? m.mobile_needs_you_held_request({}, { locale }));
}

function ApprovalTiming({
  approval,
  now,
  receipt,
}: {
  approval: Approval;
  now: Date;
  receipt: string | null;
}) {
  const locale = useLocale();
  const l = { locale };
  const expiry = approval.expires_at ? new Date(approval.expires_at) : null;
  const expired =
    approval.approval_status === "timeout" ||
    (approval.approval_status === "pending" && expiry && +expiry <= +now);
  const duration = (from: Date, to: Date) =>
    +to - +from < 60000 ? formatElapsed(+to - +from, locale) : formatShortTime(from, to, locale);
  return (
    <>
      {expiry && expired && (
        <Text variant="meta" tone="muted">
          {m.mobile_needs_you_held_expired_at(
            { time: expiry.toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" }) },
            l
          )}
        </Text>
      )}
      {!!expiry && approval.requested_at && !receipt && (
        <Text variant="meta" tone={+expiry - +now < 3600000 ? "warning" : "muted"}>
          {m.mobile_needs_you_held_waiting(
            {
              age: duration(new Date(approval.requested_at), now),
              left: duration(now, expiry),
            },
            l
          )}
        </Text>
      )}
    </>
  );
}

export function HeldSummary({
  docked,
  action,
  now,
  receipt,
}: {
  docked: boolean;
  action: HeldAction;
  now: Date;
  receipt: string | null;
}) {
  const locale = useLocale();
  const l = { locale };
  const { approval, operation } = action;
  const title = heldTitle(action, locale);
  const announce = docked && !receipt;
  useAnnouncement(announce ? title : null, { interrupt: true });
  return (
    <>
      <Text
        variant="heading"
        tone="strong"
        accessibilityLiveRegion={announce ? "assertive" : "none"}
      >
        {title}
      </Text>
      {!!approval?.reason && <Text tone="secondary">{approval.reason}</Text>}
      {approval && <ApprovalTiming approval={approval} now={now} receipt={receipt} />}
      {operation && (
        <>
          {!!operation.target && <Text weight="medium">{operation.target}</Text>}
          {!!operation.content && <Text>{operation.content}</Text>}
          {!receipt && (
            <Text variant="heading" tone="destructive">
              {m.mobile_needs_you_held_unknown({}, l)}
            </Text>
          )}
        </>
      )}
    </>
  );
}
