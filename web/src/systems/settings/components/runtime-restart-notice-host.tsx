import { useStatus } from "@/systems/status";

import { useSettingsRestart } from "../hooks/use-settings-restart";
import type { RuntimeRestartNoticeContext } from "../lib/restart-presentation";
import { SettingsRestartNotice } from "./settings-restart-notice";

export function RuntimeRestartNoticeHost() {
  const { data } = useStatus();
  const daemon = data?.daemon;
  if (!daemon?.runtime_restart) return null;
  return (
    <RuntimeRestartNotice runtime={{ ...daemon.runtime_restart, runningVersion: daemon.version }} />
  );
}

function RuntimeRestartNotice({ runtime }: { runtime: RuntimeRestartNoticeContext }) {
  const restart = useSettingsRestart();
  return (
    <SettingsRestartNotice
      className="rounded-none"
      restart={{ ...restart, isVisible: true, isRestartRequired: true }}
      runtime={runtime}
      slug="runtime"
    />
  );
}
