import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Dock } from "@compozy/ui";

import {
  approvalTimeText,
  clockText,
  currentSystemCheck,
  noDeviceKeyText,
  systemCheckText,
  visibleText,
} from "@/systems/credentials";

import type { SessionCredentialItem } from "../lib/session-credential-requests";
import type { SessionCredentialRequestProps } from "./session-credential-request";

export interface SessionCredentialStatusProps extends Pick<
  SessionCredentialRequestProps,
  "item" | "device" | "offline" | "canAnswer"
> {
  /** The time that the person chose. Zero is one use. */
  seconds: number;
  now: number;
}

function noticeText({ state }: SessionCredentialItem, locale: Locale): string | null {
  if (state.kind !== "ready" || !state.notice) return null;
  switch (state.notice.kind) {
    case "clock":
      return m.credentials_clock_wrong({}, { locale });
    case "mismatch":
      return m.credentials_approval_mismatch({}, { locale });
    case "unsent":
      return m.credentials_nothing_approved({}, { locale });
    case "refused":
      return state.notice.message;
  }
}

/** What stands between the person and a decision now, or null when nothing does. */
function progressText(
  { item, device, offline, canAnswer }: SessionCredentialStatusProps,
  locale: Locale
): string | null {
  if (item.state.kind === "checking") return systemCheckText(currentSystemCheck(), locale);
  if (item.state.kind === "unknown") return m.credentials_checking_result({}, { locale });
  if (!item.subject) return m.credentials_update_to_answer({}, { locale });
  if (offline && item.state.kind === "ready")
    return m.credentials_computer_offline(
      {
        computer: visibleText(device.context?.computer_name ?? item.subject.value.computer),
      },
      { locale }
    );
  if (!canAnswer || !device.offer) return null;
  if (device.offer.kind === "no-device-key") return noDeviceKeyText(device.offer.app, locale);
  return device.context?.active_approvers === 0
    ? m.credentials_no_device_yet({}, { locale })
    : m.credentials_this_device_not_yet({}, { locale });
}

/** The lines between the text of a request and its buttons. */
export function SessionCredentialStatus(props: SessionCredentialStatusProps) {
  const { item, seconds, now } = props;
  const locale = useLocale();
  const progress = progressText(props, locale);
  const notice = noticeText(item, locale);
  const asked = item.subject?.value.asked_seconds ?? 0;
  const lines = [
    asked > 0
      ? m.credentials_asked_for({ time: approvalTimeText(asked, locale) }, { locale })
      : null,
    seconds > 0
      ? m.credentials_session_scope_note(
          { until: clockText(now + seconds * 1000, locale) },
          { locale }
        )
      : null,
  ].filter(line => line !== null);
  if (!progress && !notice && lines.length === 0) return null;
  return (
    <div className="flex shrink-0 flex-col gap-1 px-3 pb-2">
      {lines.map(line => (
        <Dock.Meta className="mt-0" key={line}>
          {line}
        </Dock.Meta>
      ))}
      {progress ? <Dock.Status role="status">{progress}</Dock.Status> : null}
      {notice ? (
        <Dock.Status role="alert" tone="destructive">
          {notice}
        </Dock.Status>
      ) : null}
    </div>
  );
}
