import { useLocale } from "@compozy/i18n/react";
import { useStatus } from "@/systems/status";

import { useSettingsRestart } from "../hooks/use-settings-restart";
import { useSettingsUpdate } from "../hooks/use-settings-sections";
import type { RuntimeRestartNoticeContext } from "../lib/restart-presentation";
import { isTerminalRestartStatus } from "../lib/restart-status";
import { settingsProductUpdate } from "../lib/update-product";
import { SettingsRestartNotice } from "./settings-restart-notice";

export function RuntimeRestartNoticeHost() {
  const locale = useLocale();

  const { data } = useStatus();
  const update = useSettingsUpdate();
  const daemon = data?.daemon;
  if (!daemon?.runtime_restart) return null;
  const operation = update.data?.operation;
  const dormantRestart = operation?.phase === "restarting" && operation.holder === null;
  return (
    <RuntimeRestartNotice
      canRestart={
        update.isSuccess && (dormantRestart || !settingsProductUpdate(update.data, locale).updating)
      }
      runtime={{ ...daemon.runtime_restart, runningVersion: daemon.version }}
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
  const tracking = restart.operationId !== null && !isTerminalRestartStatus(restart.status);
  if (!canRestart && !tracking) return null;
  return (
    <SettingsRestartNotice
      className="rounded-none"
      restart={{ ...restart, isVisible: true, isRestartRequired: true }}
      runtime={runtime}
      slug="runtime"
    />
  );
}
