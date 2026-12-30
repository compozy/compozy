import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_background";
import { localeFormatter } from "@compozy/ui";

import type { AgentInstancePayload } from "@/systems/agent";

type Month = NonNullable<AgentInstancePayload["monthly_budget"]>;
const usd = localeFormatter(Intl.NumberFormat, { style: "currency", currency: "USD" });
const tokens = localeFormatter(Intl.NumberFormat);

export function monthlyUsage(budget: Month | null | undefined, locale: Locale) {
  if (!budget || !(budget.usd > 0 || budget.tokens > 0)) return null;
  const amount = usd(locale).format(budget.used_usd);
  const known = budget.has_unpriced_usage
    ? m.session_background_month_lower_bound({ amount }, { locale })
    : amount;
  const count = tokens(locale).format(budget.used_tokens);
  return {
    amount: budget.usd > 0 ? known + " / " + usd(locale).format(budget.usd) : known,
    tokens:
      budget.tokens > 0
        ? m.session_background_used_limit_tokens(
            { used: count, limit: tokens(locale).format(budget.tokens) },
            { locale }
          )
        : m.session_background_month_tokens({ count }, { locale }),
    ratio: Math.min(
      1,
      Math.max(
        budget.usd > 0 ? budget.used_usd / budget.usd : 0,
        budget.tokens > 0 ? budget.used_tokens / budget.tokens : 0
      )
    ),
  };
}

// The daemon keeps a hold over a month boundary. Zero usage does not imply a resume.
export function monthlyHolds(local?: Month | null, global?: Month | null) {
  const all = Boolean(global?.paused);
  return { all, agent: Boolean(local?.paused || (all && !local?.resumed)) };
}
