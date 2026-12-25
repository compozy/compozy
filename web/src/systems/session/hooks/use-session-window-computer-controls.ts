import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { QueryClientContext } from "@tanstack/react-query";
import { useContext, useState } from "react";

import { toast } from "@compozy/ui";

import { useOptionalUpgradeSheetActions } from "@/systems/account";
import { computerRegistryKeys, patchComputer } from "@/systems/computers";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useActiveWorkspace } from "@/systems/workspace";

import { useComputerSessionsSources } from "./use-computer-sessions-sources";
import { useSessionComputerScope } from "./use-session-computer-scope";
import { useSessionSidebarState } from "./use-session-sidebar-state";
import { computerFilterParams, effectiveSessionListFilters } from "../lib/session-list-filter";

export function useSessionWindowComputerControls() {
  const locale = useLocale();

  const queryClient = useContext(QueryClientContext);
  const upgradeSheet = useOptionalUpgradeSheetActions();
  const { dataScope } = useActiveWorkspace();
  const lens = useProfileReadScopeParams();
  const sidebar = useSessionSidebarState();
  const [reconnectingIds, setReconnectingIds] = useState<string[]>([]);

  const computerSources = useComputerSessionsSources({
    scope: dataScope,
    lens,
    shelf: sidebar.shelf,
    showAutomation: sidebar.showAutomation,
    filterParams: computerFilterParams(
      {
        listFilters: effectiveSessionListFilters(sidebar.filters, {
          allProjects: dataScope?.kind === "all",
        }),
      },
      true
    ),
    disableDenialRecoveryProbe: true,
  });
  const scopeState = useSessionComputerScope();

  const handleReconnect = (computerId: string) => {
    setReconnectingIds(prev => (prev.includes(computerId) ? prev : [...prev, computerId]));
    void patchComputer(computerId, { enabled: true })
      .then(() => queryClient?.invalidateQueries({ queryKey: computerRegistryKeys.all }))
      .catch(err => {
        toast.error(
          err instanceof Error
            ? err.message
            : m.session_actions_failed_to_reconnect_computer({}, { locale })
        );
      })
      .finally(() => {
        setReconnectingIds(prev => prev.filter(id => id !== computerId));
      });
  };

  return { computerSources, handleReconnect, reconnectingIds, scopeState, upgradeSheet };
}
