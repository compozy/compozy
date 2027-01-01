import { useLocale } from "@compozy/i18n/react";

import { useScheduledRestart } from "../hooks/use-scheduled-restart";
import { useSettingsRestart } from "../hooks/use-settings-restart";
import { useSettingsUpdate } from "../hooks/use-settings-sections";
import type { RuntimeRestartNoticeContext } from "../lib/restart-presentation";
import { isTerminalRestartStatus } from "../lib/restart-status";
import { settingsProductUpdate } from "../lib/update-product";
import { restartDialogStore } from "../stores/restart-dialog-store";
import { SettingsRestartNotice } from "./settings-restart-notice";

/** A replaced executable is noticed within this time. */
const RUNTIME_RESTART_REFETCH_INTERVAL_MS = 10_000;

export function RuntimeRestartNoticeHost() {
  const locale = useLocale();

  const update = useSettingsUpdate(RUNTIME_RESTART_REFETCH_INTERVAL_MS);
  if (!update.data?.runtime_restart) return null;
  const { operation, runtime, runtime_restart: runtimeRestart } = update.data;
  const dormantRestart = operation?.phase === "restarting" && operation.holder === null;
  return (
    <RuntimeRestartNotice
      canRestart={
        update.isSuccess && (dormantRestart || !settingsProductUpdate(update.data, locale).updating)
      }
      runtime={{ ...runtimeRestart, runningVersion: runtime.current_version }}
    />
  );
}

function RuntimeRestartNotice({
  canRestart,
  runtime,
}: {
  canRestart: boolean;
  runtime: RuntimeRestartNoticeContext;
}) {
  const restart = useSettingsRestart();
  const { openSchedule } = useScheduledRestart();
  const tracking = restart.operationId !== null && !isTerminalRestartStatus(restart.status);
  // A scheduled restart already answers this notice. The menubar shows it.
  if (!tracking && (!canRestart || openSchedule)) return null;
  return (
    <SettingsRestartNotice
      className="rounded-none"
      restart={{
        ...restart,
        isVisible: true,
        isRestartRequired: true,
        trigger: () => restartDialogStore.trigger.restartDialogOpened({ action: "restart" }),
      }}
      runtime={runtime}
      slug="runtime"
    />
  );
}
