import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/shell_commands";
import { session_status_back_from_later } from "@compozy/i18n/messages/session_status";
import * as transcript from "@compozy/i18n/messages/transcript";

import type { AttentionNotification } from "@/systems/notifications";
import { sessionBadgeSignal, type OperatorNotificationEventPayload } from "@/systems/session";
import { isRestartNotice } from "@/systems/settings/lib/restart-notice-target";
import { restartNoticeCountsText } from "@/systems/settings/lib/restart-report-text";
import { browserLoginNoticeText } from "./browser-login-notice";

export function sessionNoticeReason(item: AttentionNotification, locale: Locale) {
  if (
    item.detail_source === "later_return" ||
    (!item.detail_source && item.detail === "Back from Later")
  ) {
    return session_status_back_from_later({}, { locale });
  }
  if (
    item.detail_source === "badge" ||
    (!item.detail_source && (!item.detail || item.detail === item.badge))
  ) {
    return sessionBadgeSignal(item.badge, undefined, locale).displayLabel;
  }
  return item.detail;
}

/** Only the daemon assigns a detail source. Agent notices may quote any text verbatim. */
export function liveOperatorNoticeText(notice: OperatorNotificationEventPayload, locale: Locale) {
  const text = operatorNoticeText(
    {
      detail_source: notice.kind,
      detail: notice.body ?? "",
      action: notice.action,
      resource: notice.resource,
    },
    locale
  );
  return text ? { title: text.title, body: text.reason } : notice;
}

function restartNoticeText(
  { action, detail }: Pick<AttentionNotification, "action" | "detail">,
  locale: Locale
) {
  const counts = restartNoticeCountsText(detail, locale);
  if (action === "restart_report") {
    return { title: m.shell_commands_restart_report({}, { locale }), reason: counts ?? detail };
  }
  return {
    title: m.shell_commands_restart_paused({}, { locale }),
    reason: [counts, m.shell_commands_restart_paused_reason({}, { locale })]
      .filter(Boolean)
      .join(" "),
  };
}

export function operatorNoticeText(
  item: Pick<AttentionNotification, "detail_source" | "detail" | "action" | "resource">,
  locale: Locale
) {
  if (item.detail_source && isRestartNotice(item)) return restartNoticeText(item, locale);
  switch (item.detail_source) {
    case "later_return":
      return { title: session_status_back_from_later({}, { locale }), reason: item.detail };
    case "warning":
      if (item.action === "review_restart") {
        return {
          title: transcript.transcript_interrupted_by_compozy_os_restart({}, { locale }),
          reason: transcript.transcript_automatic_continuation_paused_review_this_session(
            {},
            { locale }
          ),
        };
      }
      if (item.action === "review_monthly_budget") {
        return {
          title: m.shell_commands_monthly_budget_title({}, { locale }),
          reason:
            item.resource === "profile"
              ? m.shell_commands_monthly_budget_global({}, { locale })
              : m.shell_commands_monthly_budget_instance({}, { locale }),
        };
      }
      break;
    case "suspicious_content":
      return {
        title: m.shell_commands_held_item_title({}, { locale }),
        reason: m.shell_commands_held_item_review({}, { locale }),
      };
    case "heartbeat_authority_unapproved": {
      const match = /^Review the check-in authority block for (.+)\.$/u.exec(item.detail);
      if (match?.[1])
        return {
          title: m.shell_commands_authority_title({}, { locale }),
          reason: m.shell_commands_authority_review({ agent: match[1] }, { locale }),
        };
      break;
    }
    case "heartbeat_source_unapproved": {
      const match = /^Review and approve source script (.+) for (.+)\.$/u.exec(item.detail);
      if (match?.[1] && match[2])
        return {
          title: m.shell_commands_source_title({}, { locale }),
          reason: m.shell_commands_source_review({ script: match[1], agent: match[2] }, { locale }),
        };
      break;
    }
  }
  return browserLoginNoticeText(item, locale);
}

export function layoutNoticeText(item: AttentionNotification, locale: Locale) {
  const floating = item.floating_to_tabs ?? 0;
  const minimized = item.minimized_to_tabs ?? 0;
  const format = new Intl.NumberFormat(locale);
  const windows =
    floating || minimized
      ? m.shell_commands_layout_counts(
          { floating: format.format(floating), minimized: format.format(minimized) },
          { locale }
        )
      : m.shell_commands_layout_windows({}, { locale });
  const pins = item.pins_dropped
    ? m.shell_commands_layout_pins({ pins: format.format(item.pins_dropped) }, { locale })
    : "";
  return {
    title: m.shell_commands_layout_title({}, { locale }),
    reason: [windows, pins].filter(Boolean).join(" "),
  };
}

export function retiredHookText(item: AttentionNotification, locale: Locale) {
  if (item.source_id !== "retired_task_pre_claim_hook") return undefined;
  return {
    title: m.shell_commands_hook_retired({}, { locale }),
    reason: item.retired_hook_count
      ? m.shell_commands_hook_count(
          { count: new Intl.NumberFormat(locale).format(item.retired_hook_count) },
          { locale }
        )
      : m.shell_commands_hook_migration({}, { locale }),
  };
}
