import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";

import { useSessionCreateActions } from "@/systems/session";
import { Button, buttonVariants } from "@compozy/ui";

/** The three live starts: a session (dialog), a Loop (/loops), and an Always-on agent (/agents). */
export function HomeStartActions() {
  const locale = useLocale();
  const sessionCreate = useSessionCreateActions();
  return (
    <div className="flex flex-wrap items-center justify-center gap-2">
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
    </div>
  );
}
