import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { LayoutDashboard } from "@compozy/ui/icons";

import { CatalogEmptyState } from "@/components/catalog-empty-state";

import { firstRunScopeKey, useFirstRunProgress } from "../hooks/first-run-progress-store";
import type { FirstRunTarget } from "../hooks/use-first-run-target";
import { FirstRunJourney } from "./first-run/first-run-journey";
import { HomeStartActions } from "./home-start-actions";

export interface HomeFirstRunProps {
  /** The project of the first task. `null` shows only the start buttons. */
  target: FirstRunTarget | null;
  workspaceName?: string | null;
  onAddProject?: () => void;
}

/**
 * Home without work. It replaces the seven zero-filled zones with one small task that an agent can
 * do now. A person who skips it gets the three live starts.
 */
export function HomeFirstRun({ target, workspaceName, onAddProject }: HomeFirstRunProps) {
  const scopeKey = target ? firstRunScopeKey(target.scope) : null;
  const { skipped } = useFirstRunProgress(scopeKey);
  return (
    <div
      className="mx-auto flex w-full min-w-0 max-w-3xl flex-col sm:pt-4"
      data-testid="home-first-run"
    >
      {target && !skipped ? (
        <FirstRunJourney key={scopeKey} onAddProject={onAddProject} target={target} />
      ) : (
        <HomeStartScreen workspaceName={workspaceName} />
      )}
    </div>
  );
}

function HomeStartScreen({ workspaceName }: { workspaceName?: string | null }) {
  const locale = useLocale();
  return (
    <CatalogEmptyState
      action={<HomeStartActions />}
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
