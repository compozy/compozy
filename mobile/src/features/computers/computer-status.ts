import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_computers";

import type { BadgeTone } from "@/components/ui";
import { UPDATE_REQUIRED_CODE, type AccountComputer, type ComputerSnapshot } from "@/data/types";
import { formatRelativeTime } from "@/lib/time";

/**
 * Status of one computer for this phone (M10, US-009.AC-1). The first seven are
 * the statuses of the spec. The rest are states of a connection attempt
 * (US-009.EC-3, US-007.EC-2, US-011.EC-1/2, US-010.EC-1), so a row never says
 * "Online" when the phone could not reach the computer.
 */
export type ComputerStatus =
  | "online"
  | "offline"
  | "phone_access_off"
  | "not_allowed"
  | "needs_pro"
  | "waiting_for_approval"
  | "needs_update"
  | "connecting"
  | "route_starting"
  | "route_failed"
  | "cannot_connect"
  | "cannot_verify"
  | "access_unconfirmed"
  | "approval_denied"
  | "approval_expired";

/**
 * Derives the status from the cloud computer record and the phone's last
 * connection attempt. Account and configuration states win over connection
 * states: a computer the phone may not use never shows a connection error.
 */
export function deriveComputerStatus({ computer, connection }: ComputerSnapshot): ComputerStatus {
  if (computer.planLimited) return "needs_pro";
  if (!computer.remoteEnabled) return "phone_access_off";
  if (!computer.phoneAllowed) return "not_allowed";
  if (connection.state === "grant_error" && connection.code === UPDATE_REQUIRED_CODE)
    return "needs_update";
  if (!computer.online) return "offline";
  if (computer.hostedRoute === "starting") return "route_starting";
  if (computer.hostedRoute === "failed") return "route_failed";
  switch (connection.state) {
    case "connecting":
      return "connecting";
    case "grant_error":
      return "cannot_connect";
    case "pin_failed":
      return "cannot_verify";
    case "access_unconfirmed":
      return "access_unconfirmed";
    case "approval":
      if (connection.approval === "pending") return "waiting_for_approval";
      return connection.approval === "denied" ? "approval_denied" : "approval_expired";
    default:
      return "online";
  }
}

export interface ComputerStatusPresentation {
  status: ComputerStatus;
  /** Status name from US-009.AC-1. Screen readers and filters use it. */
  label: string;
  /** Badge text under the computer name: the label, plus "last seen" when offline. */
  line: string;
  tone: BadgeTone;
  /** What the user can do or must know, with the computer name. Null when the badge says everything. */
  detail: string | null;
  /** Online rows open the session list for this computer (US-009.AC-2). */
  canOpen: boolean;
  /** Shows "Try again" for states the phone can retry. */
  canRetry: boolean;
}

interface StatusCopy {
  label: string;
  line?: string;
  tone: BadgeTone;
  detail?: string;
  canOpen?: boolean;
  canRetry?: boolean;
}

function statusCopy(
  status: ComputerStatus,
  computer: AccountComputer,
  now: Date,
  locale: Locale
): StatusCopy {
  const { name } = computer;
  const options = { locale };
  switch (status) {
    case "online":
      return { label: m.mobile_computers_online({}, options), tone: "success", canOpen: true };
    case "offline":
      return {
        label: m.mobile_computers_offline({}, options),
        line: computer.lastSeenAt
          ? m.mobile_computers_offline_last_seen(
              { ago: formatRelativeTime(new Date(computer.lastSeenAt), now, locale) },
              options
            )
          : undefined,
        tone: "muted",
      };
    case "phone_access_off":
      return {
        label: m.mobile_computers_phone_access_off({}, options),
        tone: "warning",
        detail: m.mobile_computers_phone_access_off_detail({ name }, options),
      };
    case "not_allowed":
      return {
        label: m.mobile_computers_not_allowed({}, options),
        tone: "warning",
        detail: m.mobile_computers_not_allowed_detail({}, options),
      };
    case "needs_pro":
      return {
        label: m.mobile_computers_needs_pro({}, options),
        tone: "warning",
        detail: m.mobile_computers_needs_pro_detail({}, options),
      };
    case "waiting_for_approval":
      return {
        label: m.mobile_computers_waiting_for_approval({}, options),
        tone: "accent",
        detail: m.mobile_computers_waiting_for_approval_detail({ name }, options),
      };
    case "needs_update":
      return {
        label: m.mobile_computers_needs_update({}, options),
        tone: "warning",
        detail: m.mobile_computers_needs_update_detail({ name }, options),
      };
    case "connecting":
      return { label: m.mobile_computers_connecting({}, options), tone: "muted" };
    case "route_starting":
      return {
        label: m.mobile_computers_starting({}, options),
        tone: "accent",
        detail: m.mobile_computers_starting_detail({ name }, options),
      };
    case "route_failed":
      return {
        label: m.mobile_computers_access_failed({}, options),
        tone: "destructive",
        // The computer writes its own error text.
        detail:
          computer.hostedRouteError ?? m.mobile_computers_access_failed_detail({ name }, options),
      };
    case "cannot_connect":
      return {
        label: m.mobile_computers_cannot_connect({}, options),
        tone: "warning",
        detail: m.mobile_computers_cannot_connect_detail({ name }, options),
        canRetry: true,
      };
    case "cannot_verify":
      return {
        label: m.mobile_computers_cannot_verify({}, options),
        tone: "destructive",
        detail: m.mobile_computers_cannot_verify_detail({ name }, options),
      };
    case "access_unconfirmed":
      return {
        label: m.mobile_computers_access_unconfirmed({}, options),
        tone: "warning",
        detail: m.mobile_computers_access_unconfirmed_detail({ name }, options),
        canRetry: true,
      };
    case "approval_denied":
      return {
        label: m.mobile_computers_denied({}, options),
        tone: "destructive",
        detail: m.mobile_computers_denied_detail({ name }, options),
      };
    case "approval_expired":
      return {
        // The row shows the "Try again" button of US-011.EC-2 next to it.
        label: m.mobile_computers_approval_expired({}, options),
        tone: "warning",
        canRetry: true,
      };
  }
}

/** Status line, detail text, and actions for one computer row. */
export function presentComputerStatus(
  snapshot: ComputerSnapshot,
  now: Date,
  locale: Locale
): ComputerStatusPresentation {
  const status = deriveComputerStatus(snapshot);
  const copy = statusCopy(status, snapshot.computer, now, locale);
  return {
    status,
    label: copy.label,
    line: copy.line ?? copy.label,
    tone: copy.tone,
    detail: copy.detail ?? null,
    canOpen: copy.canOpen ?? false,
    canRetry: copy.canRetry ?? false,
  };
}
