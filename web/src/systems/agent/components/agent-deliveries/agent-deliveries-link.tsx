/** How many things the agent delivered, as a link to them. Absent when there are none. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { buttonVariants } from "@compozy/ui";
import { ArrowRight } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import { isSingular } from "@/lib/plural";

import { useAgentDeliveriesCount } from "../../hooks/use-agent-deliveries";
import { useAgentWindowScope } from "../../hooks/use-agent-window-scope";

export function AgentDeliveriesLink({ agentName }: { agentName: string }) {
  const locale = useLocale();
  const { bindingSearch } = useAgentWindowScope();
  const total = useAgentDeliveriesCount(agentName);
  if (!total) return null;
  const count = total.toLocaleString(locale);
  return (
    <Link
      className={buttonVariants({ size: "sm", variant: "secondary", className: "self-start" })}
      data-testid="agent-deliveries-link"
      params={{ name: agentName, page: "deliveries" }}
      search={bindingSearch}
      to="/agents/$name/$page"
    >
      {isSingular(total, locale)
        ? m.agent_deliveries_count_one({ count }, { locale })
        : m.agent_deliveries_count_many({ count }, { locale })}
      <ArrowRight aria-hidden="true" />
    </Link>
  );
}
