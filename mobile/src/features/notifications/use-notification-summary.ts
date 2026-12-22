import { useLocale } from "@compozy/i18n/react";
import { useFocusEffect } from "expo-router";
import { useCallback, useState } from "react";
import { AppState } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { NotificationPermission, NotificationPrefs } from "@/data/notifications";

import { notificationSummary } from "./notification-prefs";

/**
 * What Settings shows beside "Notifications". It reads again each time the screen opens and each
 * time the app returns, because the permission can change in the system settings.
 */
export function useNotificationSummary(): string | null {
  const { notifications } = useDataSource();
  const locale = useLocale();
  const [choice, setChoice] = useState<{
    permission: NotificationPermission;
    prefs: NotificationPrefs;
  } | null>(null);

  useFocusEffect(
    useCallback(() => {
      let active = true;
      const read = () => {
        notifications.permission().then(
          permission => {
            if (active) setChoice({ permission, prefs: notifications.prefs() });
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
    }, [notifications])
  );

  return choice && notificationSummary(choice.permission, choice.prefs, locale);
}
