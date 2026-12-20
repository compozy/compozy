import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, RefreshCw } from "@compozy/ui/icons";

import { Button, Empty, ListingPage } from "@compozy/ui";

import { agentFleetListStatus, isAgentsErrorEmpty } from "./agents-catalog-view";
import { useAgentsFleetPage } from "./use-agents-catalog";
import { useAgentsCatalogTopbar } from "./use-agents-catalog-topbar";
import { AgentTeamPage, type AgentsFleetSearch } from "@/systems/agent";

function AgentFleetErrorState({ onRetry }: { onRetry: () => void }) {
  const locale = useLocale();
  return (
    <div
      className="flex min-h-0 flex-1 items-center justify-center py-10"
      data-testid="agent-fleet-error"
    >
      <Empty
        action={
          <Button
            data-testid="agent-fleet-error-retry"
            onClick={onRetry}
            size="sm"
            type="button"
            variant="secondary"
          >
            <RefreshCw aria-hidden="true" />
            {m.shell_apps_retry({}, { locale })}
          </Button>
        }
        description={m.shell_apps_couldnt_load_your_agents_check_that_compozy_os({}, { locale })}
        icon={AlertCircle}
        title={m.shell_apps_couldnt_load_agents({}, { locale })}
      />
    </div>
  );
}

export function AgentsCatalogLocation({ search }: { search: AgentsFleetSearch }) {
  const page = useAgentsFleetPage(search);
  useAgentsCatalogTopbar(page);

  return (
    <ListingPage data-testid="agent-fleet-page">
      {isAgentsErrorEmpty(page) ? (
        <AgentFleetErrorState onRetry={page.retryAgents} />
      ) : (
        <AgentTeamPage
          actions={page.actions}
          members={page.members}
          onClearFilters={page.clearFilters}
          onCreate={page.openCreate}
          status={agentFleetListStatus(page)}
          unfiltered={page.unfiltered}
          view={page.view}
        />
      )}
    </ListingPage>
  );
}
