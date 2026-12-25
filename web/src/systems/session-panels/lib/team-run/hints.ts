/** Facts of a run in a few words, for a closed fold. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/swarm_overview";

import { formatTeamTokens, memberCount } from "./format";
import type { TeamRun } from "./types";

/** Says that the real total can be higher. */
export function withPartial(usage: string, partial: boolean | undefined, locale: Locale): string {
  return partial ? m.swarm_overview_usage_partial({ usage }, { locale }) : usage;
}

export function usageHint(run: TeamRun, locale: Locale): string | undefined {
  if (!run.usage) return undefined;
  const { tokens, limit, partial } = run.usage;
  const used = formatTeamTokens(tokens, locale);
  const usage =
    limit === null
      ? m.swarm_overview_tokens_used({ used }, { locale })
      : m.swarm_overview_tokens_used_of(
          { used, limit: formatTeamTokens(limit, locale) },
          { locale }
        );
  return withPartial(usage, partial, locale);
}

export function memberLimitHint(run: TeamRun, locale: Locale): string | undefined {
  return run.memberLimit === undefined
    ? undefined
    : m.swarm_overview_at_once({ members: memberCount(run.memberLimit, locale) }, { locale });
}
