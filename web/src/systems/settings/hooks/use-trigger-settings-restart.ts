import { useMutation, useQueryClient } from "@tanstack/react-query";

import { triggerSettingsRestart } from "../adapters/settings-api";
import { settingsKeys } from "../lib/query-keys";
import { settingsRestartStore } from "../stores/settings-restart-store";

/** Restarts CompozyOS at once. The key is shared, so each notice shows the one request. */
export function useTriggerSettingsRestart() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationKey: settingsKeys.restartTrigger(),
    mutationFn: () => triggerSettingsRestart(),
    onSuccess: response => {
      settingsRestartStore.trigger.restartOperationStarted({
        operationId: response.operation_id,
        startedAt: Date.now(),
      });
      void queryClient.invalidateQueries({
        queryKey: settingsKeys.restartStatus(response.operation_id),
      });
    },
  });
}
