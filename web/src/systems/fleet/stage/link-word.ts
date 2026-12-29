import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/fleet_stage";

import type { Detail, FleetMessage } from "../contract";
import type { PlaceLink } from "../layout/links";

const WORD: Readonly<Record<FleetMessage["kind"], (locale: Locale) => string>> = {
  started: locale => m.fleet_stage_link_started({}, { locale }),
  message: locale => m.fleet_stage_link_message({}, { locale }),
  file: locale => m.fleet_stage_link_file({}, { locale }),
  answer: locale => m.fleet_stage_link_answer({}, { locale }),
};

/** Far away only the number of messages stays. One message needs no text there. */
export function wordOf(link: PlaceLink, detail: Detail, locale: Locale): string {
  const { count, kind } = link;
  if (detail === "far") return count > 1 ? String(count) : "";
  return count > 1 ? m.fleet_stage_link_messages({ count }, { locale }) : WORD[kind](locale);
}
