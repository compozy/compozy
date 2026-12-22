import { useEffect, useState } from "react";
import { AppState } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { NotificationPermission } from "@/data/notifications";

/** The system permission. It reads again on each return, because the user can change it there. */
export function useNotificationPermission() {
  const { notifications } = useDataSource();
  const [permission, setPermission] = useState<NotificationPermission | null>(null);

  useEffect(() => {
    let active = true;
    const read = () => {
      notifications.permission().then(
        value => {
          if (active) setPermission(value);
        },
        () => undefined
      );
    };
    read();
    const subscription = AppState.addEventListener("change", next => {
      if (next === "active") read();
    });
    return () => {
      active = false;
      subscription.remove();
    };
  }, [notifications]);

  /** Shows the system prompt. A failure leaves the last known state. */
  const request = async () => {
    try {
      setPermission(await notifications.requestPermission());
    } catch {
      // The prompt did not open. The action stays on the screen for another try.
    }
  };

  return { permission, request };
}
