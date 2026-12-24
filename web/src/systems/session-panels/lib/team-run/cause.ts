/** Plain text for the cause of a stop (R7). The raw provider text never goes here. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_overview";

import { formatTeamClock } from "./format";
import type { TeamCause } from "./types";

export function teamCauseText(cause: TeamCause, locale: Locale): string {
  switch (cause.code) {
    case "rate_limited":
      return cause.until === undefined
        ? m.swarm_overview_cause_rate_limited({}, { locale })
        : m.swarm_overview_cause_rate_limited_until(
            { time: formatTeamClock(cause.until, locale) },
            { locale }
          );
    case "sign_in":
      return m.swarm_overview_cause_sign_in({}, { locale });
    case "crashed":
      return m.swarm_overview_cause_crashed({}, { locale });
    case "stopped_by_you":
      return m.swarm_overview_cause_stopped_by_you({}, { locale });
    case "stopped_by_lead":
      return m.swarm_overview_cause_stopped_by_lead({}, { locale });
    case "unknown":
      return m.swarm_overview_cause_unknown({}, { locale });
  }
}
