import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/credentials";

import type { SetupOffer, SystemCheckName } from "./credential-device";

type Words = Record<
  SystemCheckName,
  (inputs: Record<string, never>, options: { locale: Locale }) => string
>;

const SYSTEM_CHECK: Words = {
  mac: m.credentials_check_mac,
  windows: m.credentials_check_windows,
  other: m.credentials_check_other,
};
const SETUP_TITLE: Words = {
  mac: m.credentials_setup_title_mac,
  windows: m.credentials_setup_title_windows,
  other: m.credentials_setup_title_other,
};
const SETUP_READY: Words = {
  mac: m.credentials_setup_ready_mac,
  windows: m.credentials_setup_ready_windows,
  other: m.credentials_setup_ready_other,
};
const SETUP_FIRST: Words = {
  mac: m.credentials_setup_first_mac,
  windows: m.credentials_setup_first_windows,
  other: m.credentials_setup_first_other,
};

export const systemCheckText = (check: SystemCheckName, locale: Locale) =>
  SYSTEM_CHECK[check]({}, { locale });
export const setupTitle = (check: SystemCheckName, locale: Locale) =>
  SETUP_TITLE[check]({}, { locale });
export const setupReadyText = (check: SystemCheckName, locale: Locale) =>
  SETUP_READY[check]({}, { locale });

/** Names another way to approve, because this page can't keep a key. */
export const noDeviceKeyText = (app: boolean, locale: Locale) =>
  (app ? m.credentials_no_device_key_app : m.credentials_no_device_key)({}, { locale });

/** What an offer says. Only `set-up` has an action in the dialog. */
export function setupOfferText(
  offer: SetupOffer,
  { check, computer, locale }: { check: SystemCheckName; computer: string; locale: Locale }
): string {
  switch (offer.kind) {
    case "connect-first":
      return offer.ownComputer
        ? m.credentials_connect_first({}, { locale })
        : m.credentials_connect_first_on({ computer }, { locale });
    case "wrong-address":
      return m.credentials_open_at_localhost({}, { locale });
    case "no-device-key":
      return noDeviceKeyText(offer.app, locale);
    case "start-again":
      return offer.ownComputer
        ? m.credentials_start_again({}, { locale })
        : m.credentials_start_again_on({ computer }, { locale });
    case "set-up":
      return offer.confirm === "first"
        ? SETUP_FIRST[check]({}, { locale })
        : m.credentials_setup_next({}, { locale });
  }
}

export function setupCodeText(
  confirm: "computer" | "device",
  computer: string,
  locale: Locale
): string {
  return confirm === "computer"
    ? m.credentials_confirm_code_on({ computer }, { locale })
    : m.credentials_confirm_code_on_device({}, { locale });
}
