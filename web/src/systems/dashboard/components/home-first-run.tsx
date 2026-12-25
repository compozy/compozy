import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { LayoutDashboard } from "@compozy/ui/icons";

import { CatalogEmptyState } from "@/components/catalog-empty-state";
import { useSessionCreateActions } from "@/systems/session";
import { Button, buttonVariants } from "@compozy/ui";

export interface HomeFirstRunProps {
  workspaceName?: string | null;
}

/**
 * Zero-inventory Home. Replaces the seven zero-filled zones when the overview
 * reports no work at all, offering the three live starts:
 * a session (dialog), a Loop (/loops), and an Always-on agent (/agents).
 */
export function HomeFirstRun({ workspaceName }: HomeFirstRunProps) {
  const locale = useLocale();

  const sessionCreate = useSessionCreateActions();

  return (
    <CatalogEmptyState
      action={
        <>
          <Button
            data-testid="home-first-run-session"
            onClick={() => sessionCreate.openForAgent("")}
            type="button"
            variant="primary"
          >
            {m.dashboard_start_a_session({}, { locale })}
          </Button>
          <Link
            className={buttonVariants({ variant: "ghost" })}
            data-testid="home-first-run-loop"
            to="/loops"
          >
            {m.dashboard_run_a_loop({}, { locale })}
          </Link>
          <Link
            className={buttonVariants({ variant: "ghost" })}
            data-testid="home-first-run-always-on"
            to="/agents"
          >
            {m.dashboard_set_up_an_always_on_agent({}, { locale })}
          </Link>
        </>
      }
      data-testid="home-first-run"
      icon={LayoutDashboard}
      support={m.dashboard_start_a_session_with_an_agent_run_a({}, { locale })}
      title={
        workspaceName
          ? m.dashboard_no_agent_work_yet_in_workspace_name(
              { workspace_name: workspaceName },
              { locale }
            )
          : m.dashboard_no_agent_work_yet({}, { locale })
      }
    />
  );
}
