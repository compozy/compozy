import { useWindowQuery } from "@/hooks/use-window-query";
import { useMutation, useQueryClient } from "@tanstack/react-query";

import { providerKeys } from "@/systems/providers";

import { updateSettingsProviderAdapters } from "../adapters/settings-api";
import { settingsKeys } from "../lib/query-keys";
import { settingsProviderAdaptersOptions } from "../lib/query-options";
import { withExpectedRevision } from "../lib/revision";
import {
  invalidateSettingsApplyRecords,
  recordSettingsMutation,
} from "./settings-mutation-helpers";

export function useSettingsProviderAdapters() {
  return useWindowQuery(settingsProviderAdaptersOptions());
}

/** Saves the automatic update choice. Each managed adapter reports it, so providers reread too. */
export function useUpdateSettingsProviderAdapters() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (autoUpdate: boolean) =>
      updateSettingsProviderAdapters(
        withExpectedRevision(
          { config: { auto_update: autoUpdate } },
          queryClient.getQueryData(settingsProviderAdaptersOptions().queryKey)?.revision
        )
      ),
    onSuccess: recordSettingsMutation,
    onSettled: () =>
      Promise.all([
        queryClient.invalidateQueries({ queryKey: settingsKeys.section("provider-adapters") }),
        queryClient.invalidateQueries({ queryKey: providerKeys.all }),
        invalidateSettingsApplyRecords(queryClient),
      ]),
  });
}
