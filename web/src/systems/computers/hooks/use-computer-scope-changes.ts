import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useQueryClient } from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { patchAccountDevice } from "@/systems/account";

import { computerRegistryKeys } from "../lib/query-keys";
import type { ComputerListResponse } from "../types";
import { useScopeChanges, type ScopeChange } from "./use-scope-changes";

/** The device of the click. The account can lose its device while the change waits in the queue. */
interface ComputerScopeChange extends ScopeChange {
  deviceId: string;
}

/** What this device can do on each computer of the account. */
export function useComputerScopeChanges(currentDeviceId: string | null) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const { changeScope, shownScopes } = useScopeChanges<ComputerListResponse, ComputerScopeChange>({
    queryKey: computerRegistryKeys.list(),
    rowsOf: ({ computers }) => computers,
    withScopes: (data, id, scopes) => ({
      ...data,
      computers: data.computers.map(computer =>
        computer.id === id ? { ...computer, scopes } : computer
      ),
    }),
    send: ({ id, deviceId }, scopes) => patchAccountDevice(deviceId, { scopes: { [id]: scopes } }),
    onSaved: ({ name, scope, next }) => {
      void queryClient.invalidateQueries({ queryKey: computerRegistryKeys.all });
      toast.message(
        next
          ? m.computers_allowed_scope_on_name({ scope, name }, { locale })
          : m.computers_turned_off_scope_on_name({ scope, name }, { locale })
      );
    },
    onError: err =>
      toast.error(err.message || m.computers_failed_to_update_permissions({}, { locale })),
  });
  return {
    shownScopes,
    changeScope: (change: ScopeChange) => {
      if (currentDeviceId) changeScope({ ...change, deviceId: currentDeviceId });
    },
  };
}
