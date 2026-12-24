/**
 * How many cases an always-on agent worked on, as a link to them. Absent when there are none. It
 * reads its own count, so it does not wait for the activity of the agent.
 */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { ArrowUpRight } from "@compozy/ui/icons";

import { buttonVariants } from "@compozy/ui";

import { usePinIsForeign, usePinnedProfile, useProfileReadScope } from "@/systems/profiles";

import { plural } from "../lib/format";
import { casesCountOptions } from "../lib/query-options";

export function AgentCasesLink({ agentName }: { agentName: string }) {
  const locale = useLocale();
  const { params } = useProfileReadScope();
  // The list opens outside the pin of this window, so the address carries the counted profile.
  const pinned = usePinnedProfile();
  const foreign = usePinIsForeign();
  const { data } = useQuery(casesCountOptions({ ...params, agent: [agentName], stage: "worked" }));
  if (!data || data.total === 0) return null;
  const label = plural(data.total, m.cases_list_total_one, m.cases_list_total_other, locale);
  // The list shows one other profile, so a link would open cases that this count does not mean.
  if (foreign) {
    return (
      <span className="text-small-body text-muted-foreground" data-testid="agent-cases-count">
        {label}
      </span>
    );
  }
  return (
    <Link
      className={buttonVariants({ size: "sm", variant: "secondary", className: "self-start" })}
      data-testid="agent-cases-link"
      search={{ agent: [agentName], ...(pinned ? { profile: pinned } : {}) }}
      to="/cases"
    >
      {label}
      <ArrowUpRight aria-hidden="true" />
    </Link>
  );
}
