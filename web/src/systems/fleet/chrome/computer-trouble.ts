/**
 * What is wrong with one computer, in short words, and what the owner can do about it. The label of
 * the place, its measured width and the question card use the same words.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet";

import type { FleetComputer, FleetComputerLink } from "../contract";

export interface ComputerTrouble {
  status: string;
  /** The word of the button. Null when nothing on the map helps. */
  action: string | null;
}

/** Null for a computer that answers and whose sessions loaded. */
export function troubleOf(
  { link, catalogFailed }: Pick<FleetComputer, "link" | "catalogFailed">,
  locale: Locale
): ComputerTrouble | null {
  switch (link) {
    case "online":
      return catalogFailed
        ? {
            status: m.fleet_catalog_failed({}, { locale }),
            action: m.fleet_action_retry({}, { locale }),
          }
        : null;
    case "connecting":
    case "reconnecting":
      return { status: m.fleet_link_connecting({}, { locale }), action: null };
    case "offline":
      return {
        status: m.fleet_link_offline({}, { locale }),
        action: m.fleet_action_reconnect({}, { locale }),
      };
    case "failed":
      return {
        status: m.fleet_link_failed({}, { locale }),
        action: m.fleet_action_retry({}, { locale }),
      };
    case "incompatible":
      return {
        status: m.fleet_link_incompatible({}, { locale }),
        action: m.fleet_action_update({}, { locale }),
      };
    case "needs_pro":
      return {
        status: m.fleet_link_needs_pro({}, { locale }),
        action: m.fleet_action_upgrade({}, { locale }),
      };
    case "disabled":
      return { status: m.fleet_link_disabled({}, { locale }), action: null };
  }
}

type WaitMessage = (inputs: { computer: string }, options: { locale: Locale }) => string;

const WAIT: Readonly<Record<Exclude<FleetComputerLink, "online">, WaitMessage>> = {
  connecting: m.fleet_answer_wait_connecting,
  reconnecting: m.fleet_answer_wait_connecting,
  offline: m.fleet_answer_wait_offline,
  failed: m.fleet_answer_wait_failed,
  incompatible: m.fleet_answer_wait_incompatible,
  needs_pro: m.fleet_answer_wait_needs_pro,
  disabled: m.fleet_answer_wait_disabled,
};

/** Why an answer cannot reach this computer now, or null. */
export function answerBlockOf(
  { link, name }: Pick<FleetComputer, "link" | "name">,
  locale: Locale
): string | null {
  return link === "online" ? null : WAIT[link]({ computer: name }, { locale });
}
