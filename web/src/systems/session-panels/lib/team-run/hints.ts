/** Facts of a run in a few words, for a closed fold. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_overview";

import { formatTeamTokens, memberCount } from "./format";
import type { TeamRun } from "./types";

export function usageHint(run: TeamRun, locale: Locale): string | undefined {
  if (!run.usage) return undefined;
  const used = formatTeamTokens(run.usage.tokens, locale);
  return run.usage.limit === null
    ? m.swarm_overview_tokens_used({ used }, { locale })
    : m.swarm_overview_tokens_used_of(
        { used, limit: formatTeamTokens(run.usage.limit, locale) },
        { locale }
      );
}

export function memberLimitHint(run: TeamRun, locale: Locale): string | undefined {
  return run.memberLimit === undefined
    ? undefined
    : m.swarm_overview_at_once({ members: memberCount(run.memberLimit, locale) }, { locale });
}
