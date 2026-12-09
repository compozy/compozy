import { Link } from "@tanstack/react-router";
import { Home } from "@compozy/ui/icons";

import { CatalogEmptyState } from "@/components/catalog-empty-state";
import { useSessionCreateActions } from "@/systems/session";
import { Button } from "@compozy/ui";

export interface HomeFirstRunProps {
  workspaceName?: string | null;
}

/**
 * Zero-inventory Home. Replaces the seven zero-filled zones when the overview
 * reports no work at all, offering the three live starts:
 * a session (dialog), a Loop (/loops), and an Always-on agent (/agents).
 */
export function HomeFirstRun({ workspaceName }: HomeFirstRunProps) {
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
            Start a session
          </Button>
          <Button
            data-testid="home-first-run-loop"
            nativeButton={false}
            render={<Link to="/loops" />}
            variant="ghost"
          >
            Run a Loop
          </Button>
          <Button
            data-testid="home-first-run-always-on"
            nativeButton={false}
            render={<Link to="/agents" />}
            variant="ghost"
          >
            Set up an Always-on agent
          </Button>
        </>
      }
      data-testid="home-first-run"
      icon={Home}
      support="Start a session with an agent, run a Loop, or set up an Always-on agent that checks in on its own."
      title={workspaceName ? `No agent work yet in ${workspaceName}` : "No agent work yet"}
    />
  );
}
