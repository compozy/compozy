import {
  DEFAULT_NOTIFICATION_PREFS,
  type NotificationPermission,
  type NotificationsApi,
} from "./notifications";

/** Notifications without a push service: Expo Go cannot receive remote notifications. */
export function createFixtureNotifications(
  initial: { permission?: NotificationPermission } = {}
): NotificationsApi {
  let permission = initial.permission ?? "undetermined";
  let promptSeen = false;
  let prefs = DEFAULT_NOTIFICATION_PREFS;
  return {
    permission: async () => permission,
    requestPermission: async () => {
      permission = "granted";
      return permission;
    },
    openSystemSettings: () => undefined,
    promptSeen: () => promptSeen,
    markPromptSeen: () => {
      promptSeen = true;
    },
    prefs: () => prefs,
    setPrefs: async next => {
      prefs = next;
    },
    start: () => () => undefined,
    setVisibleSession: () => undefined,
    delivered: async () => [],
    dismiss: async () => undefined,
    opens: { subscribe: () => () => undefined, hasPending: () => false, take: () => null },
  };
}
