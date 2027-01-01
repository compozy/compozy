import { useWindowQuery } from "@/hooks/use-window-query";
import { useMutationState, useQueryClient, type Mutation } from "@tanstack/react-query";
import { useEffect } from "react";

import { statusOptions, type StatusPayload } from "@/systems/status";

import { settingsKeys } from "../lib/query-keys";
import {
  isRestartStatusUnreachable,
  isTerminalRestartError,
  settingsApplyRecordsOptions,
  settingsRestartStatusOptions,
} from "../lib/query-options";
import { isTerminalRestartStatus } from "../lib/restart-status";
import { useSettingsRestartState } from "../stores/use-settings-restart-store";
import { settingsRestartStore } from "../stores/settings-restart-store";
import type { SettingsRestartResponse } from "../types";
import { invalidateSettingsApplyRecords } from "./settings-mutation-helpers";

type TriggerMutation = Mutation<SettingsRestartResponse, Error, void>;

const RESTART_OUTAGE_GUIDANCE_MS = 30_000;

function selectRestartReadiness(status: StatusPayload) {
  return {
    activeSessionCount: status.daemon.active_sessions,
    isRestartRequired: status.config.restart_required,
  };
}

export interface UseSettingsRestartOptions {
  pollIntervalMs?: number;
}

export function useSettingsRestart(options: UseSettingsRestartOptions = {}) {
  const queryClient = useQueryClient();
  const operationId = useSettingsRestartState(state => state.operationId);
  const operationStartedAt = useSettingsRestartState(state => state.operationStartedAt);
  const lastMutation = useSettingsRestartState(state => state.lastMutation);
  const mutationGeneration = useSettingsRestartState(state => state.mutationGeneration);
  const snoozedMutationGeneration = useSettingsRestartState(
    state => state.snoozedMutationGeneration
  );
  const snoozedApplyRecordId = useSettingsRestartState(state => state.snoozedApplyRecordId);
  // The restart dialog starts the request, and each notice shows how it goes.
  const latestTrigger = useMutationState({
    filters: { mutationKey: settingsKeys.restartTrigger(), exact: true },
    select: (mutation: TriggerMutation) => mutation.state,
  }).at(-1);

  const statusQuery = useWindowQuery(
    settingsRestartStatusOptions(operationId, true, options.pollIntervalMs)
  );
  const daemonStatusQuery = useWindowQuery({ ...statusOptions(), select: selectRestartReadiness });
  const applyRecordsQuery = useWindowQuery(settingsApplyRecordsOptions({ limit: 1 }));
  // A temporary daemon outage keeps polling until the operation ends or becomes inaccessible.
  const isStatusUnreachable = isRestartStatusUnreachable(statusQuery.error);
  const resolvedOperationId = isTerminalRestartError(statusQuery.error) ? null : operationId;
  // Polling continues through a slow restart; past a normal restart's length the notice adds
  // guidance. The outage counts from the restart's start, which survives a page refresh, or else
  // from the last successful read for an operation this tab did not start.
  const outageSince = operationStartedAt ?? statusQuery.dataUpdatedAt;
  const isOutageProlonged =
    isStatusUnreachable &&
    outageSince > 0 &&
    statusQuery.errorUpdatedAt - outageSince >= RESTART_OUTAGE_GUIDANCE_MS;
  const triggerStatus =
    latestTrigger?.data?.operation_id === operationId ? latestTrigger.data : null;
  const status = statusQuery.data?.status ?? triggerStatus?.status ?? null;
  const activeSessionCount =
    daemonStatusQuery.data?.activeSessionCount ??
    statusQuery.data?.active_session_count ??
    triggerStatus?.active_session_count ??
    0;
  const failureReason = statusQuery.data?.failure_reason;

  useEffect(() => {
    if (operationId !== null && isTerminalRestartStatus(status)) {
      void invalidateSettingsApplyRecords(queryClient);
      // The update status says whether the runtime still needs a restart.
      void queryClient.invalidateQueries({ queryKey: settingsKeys.updateStatus() });
    }
  }, [operationId, status, queryClient]);

  const isRestartRequired =
    daemonStatusQuery.data?.isRestartRequired ?? Boolean(lastMutation?.restartRequired);
  const latestApplyRecordId = applyRecordsQuery.data?.entries[0]?.id;
  const isNoticeSnoozed =
    isRestartRequired &&
    (latestApplyRecordId
      ? snoozedApplyRecordId === latestApplyRecordId
      : snoozedMutationGeneration === mutationGeneration);

  return {
    operationId: resolvedOperationId,
    status,
    activeSessionCount,
    failureReason,
    lastMutation,
    isTriggerPending: latestTrigger?.status === "pending",
    isOutageProlonged,
    triggerError: latestTrigger?.error ?? null,
    isRestartRequired,
    isNoticeSnoozed,
    dismiss: () =>
      settingsRestartStore.trigger.restartNoticeDismissed({ applyRecordId: latestApplyRecordId }),
    statusQueryError: statusQuery.error,
    statusQueryLoading: statusQuery.isLoading,
  };
}
