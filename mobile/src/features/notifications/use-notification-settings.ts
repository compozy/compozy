import { useRef, useState } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { NotificationPrefs } from "@/data/notifications";
import type { ComputersListState } from "@/features/computers/computers-list";
import { useComputers } from "@/features/computers/use-computers";

import { changeComputer, changeKind } from "./notification-prefs";
import type {
  NotificationComputersState,
  NotificationSettingsViewProps,
} from "./notification-settings-view";
import { useNotificationPermission } from "./use-notification-permission";

function toComputers(state: ComputersListState): NotificationComputersState {
  if (state.status !== "ready") return state;
  return {
    status: "ready",
    computers: state.snapshots.map(({ computer, connection }) => ({
      ...computer,
      connected: !state.stale && computer.online && connection.state === "connected",
    })),
  };
}

/** Everything that Settings → Notifications shows and does (US-021). */
export function useNotificationSettings(): NotificationSettingsViewProps {
  const { notifications, reminders } = useDataSource();
  const { permission, request } = useNotificationPermission();
  const { state, refresh } = useComputers();
  const [prefs, setPrefs] = useState(() => notifications.prefs());
  const [saveFailed, setSaveFailed] = useState(false);
  const lastChange = useRef(0);

  // The switch moves at once. It moves back when the cloud does not take the change.
  const save = async (next: NotificationPrefs) => {
    const change = ++lastChange.current;
    setPrefs(next);
    setSaveFailed(false);
    try {
      await notifications.setPrefs(next);
    } catch {
      // A newer change carries this one too, so only the last failure counts.
      if (change !== lastChange.current) return;
      setPrefs(notifications.prefs());
      setSaveFailed(true);
    }
  };

  return {
    permission,
    prefs,
    computers: toComputers(state),
    reminders,
    saveFailed,
    onAllow: () => void request(),
    onOpenSystemSettings: () => notifications.openSystemSettings(),
    onKindChange: (kind, enabled) => void save(changeKind(prefs, kind, enabled)),
    onComputerChange: (id, enabled) => void save(changeComputer(prefs, id, enabled)),
    onRetryComputers: () => void refresh(),
  };
}
