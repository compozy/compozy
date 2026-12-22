import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_computers";

import type { ComputerSnapshot } from "@/data/types";
import { LINKS } from "@/lib/links";

/** What the phone-access guide shows (M11, US-010). */
export type PhoneAccess =
  /** A computer has phone access on. The guide closes. */
  | { status: "ready" }
  /** The user has not turned on "Hosted route" on any computer. */
  | { status: "waiting" }
  | { status: "starting"; computerName: string }
  /** `diagnosis` is the text of the computer. Null when it gave no cause. */
  | { status: "failed"; computerName: string; diagnosis: string | null };

/**
 * Reads the hosted route of every computer. One ready computer closes the guide. Otherwise a route
 * that starts wins over a failed one, because it can still succeed.
 */
export function phoneAccess(snapshots: readonly ComputerSnapshot[]): PhoneAccess {
  const enabled = snapshots.map(entry => entry.computer).filter(entry => entry.remoteEnabled);
  if (enabled.some(computer => computer.hostedRoute === "ready")) return { status: "ready" };
  const starting = enabled.find(computer => computer.hostedRoute === "starting");
  if (starting) return { status: "starting", computerName: starting.name };
  const failed = enabled.find(computer => computer.hostedRoute === "failed");
  if (failed) {
    return {
      status: "failed",
      computerName: failed.name,
      diagnosis: failed.hostedRouteError ?? null,
    };
  }
  return { status: "waiting" };
}

export interface SetupStep {
  id: "install" | "sign_in" | "open_settings" | "hosted_route";
  title: string;
  detail?: string;
}

/** The steps on the computer. "Hosted route" is the label that the desktop app shows. */
export function setupSteps(
  account: { email: string; provider: string | null },
  locale: Locale
): SetupStep[] {
  const { email, provider } = account;
  const options = { locale };
  return [
    {
      id: "install",
      title: m.mobile_computers_step_install({}, options),
      detail: m.mobile_computers_step_install_detail({}, options),
    },
    {
      id: "sign_in",
      title: provider
        ? m.mobile_computers_step_sign_in_with({ provider }, options)
        : m.mobile_computers_step_sign_in({}, options),
      detail: email,
    },
    { id: "open_settings", title: m.mobile_computers_step_open_settings({}, options) },
    { id: "hosted_route", title: m.mobile_computers_step_hosted_route({}, options) },
  ];
}

/** Text of "Send setup link" (US-010.AC-3). It leaves out the email: the share can go anywhere. */
export function setupMessage(provider: string | null, locale: Locale): string {
  const url = LINKS.download;
  return provider
    ? m.mobile_computers_share_message_with({ url, provider }, { locale })
    : m.mobile_computers_share_message({ url }, { locale });
}
