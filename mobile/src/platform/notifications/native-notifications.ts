import { getLocale, subscribeLocale } from "@compozy/i18n";
import * as Application from "expo-application";
import * as Notifications from "expo-notifications";
import { Linking, Platform } from "react-native";

import { CompozyBridge } from "compozy-bridge";

import type { KeyValueStore } from "@/data/key-value-store";
import type {
  NotificationPermission,
  NotificationsApi,
  VisibleSession,
} from "@/data/notifications";

import { PendingOpens, readNotificationLink, readNotificationOpen } from "./notification-open";
import { PushRegistration, type PushEnvironment } from "./push-registration";

/** The platform can fail to answer, for example on a simulator without a push service. */
const TOKEN_TIMEOUT_MS = 20_000;

const KEY_PROMPT_SEEN = "notifications.prompt_seen";

export interface NativeNotifications {
  api: NotificationsApi;
  /** Call when the app returns to the foreground. */
  handleForeground(): void;
  /** Deletes the notifications on this phone and ends the registration work (sign-out). */
  reset(): void;
}

function toPermission(
  settings: Notifications.NotificationPermissionsStatus
): NotificationPermission {
  if (Platform.OS === "ios") {
    switch (settings.ios?.status) {
      case Notifications.IosAuthorizationStatus.AUTHORIZED:
      case Notifications.IosAuthorizationStatus.PROVISIONAL:
      case Notifications.IosAuthorizationStatus.EPHEMERAL:
        return "granted";
      case Notifications.IosAuthorizationStatus.DENIED:
        return "denied";
      default:
        return "undetermined";
    }
  }
  if (settings.status === "granted") return "granted";
  // Android shows its prompt again after the first refusal. `granted` with another status means
  // that the user turned the notifications off in the system settings.
  return settings.canAskAgain && !settings.granted ? "undetermined" : "denied";
}

/** A development build gets its token from the sandbox. The cloud must send to the same service. */
async function pushEnvironment(): Promise<PushEnvironment> {
  if (Platform.OS !== "ios") return "production";
  const environment = await Application.getIosPushNotificationServiceEnvironmentAsync();
  if (environment === "development") return "sandbox";
  // A simulator has no provisioning profile, and its tokens belong to the sandbox.
  const release = await Application.getIosApplicationReleaseTypeAsync();
  return release === Application.ApplicationReleaseType.SIMULATOR ? "sandbox" : "production";
}

async function deviceToken(): Promise<string> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const timeout = new Promise<never>((_resolve, reject) => {
    timer = setTimeout(
      () => reject(new Error("The push service gave no token.")),
      TOKEN_TIMEOUT_MS
    );
  });
  try {
    const { data } = await Promise.race([Notifications.getDevicePushTokenAsync(), timeout]);
    return String(data);
  } finally {
    clearTimeout(timer);
  }
}

/** The `compozy` object of the APNs payload. */
function routingFields(notification: Notifications.Notification): Record<string, unknown> {
  const { trigger } = notification.request;
  const payload = trigger && "payload" in trigger ? trigger.payload : undefined;
  const fields = payload?.compozy;
  return typeof fields === "object" && fields !== null ? (fields as Record<string, unknown>) : {};
}

/**
 * Notifications over the system and the bridge. Only `native-data-source.ts` loads this file: Expo
 * Go has no remote notifications. Native code decrypts and draws them, also without JavaScript.
 * It lives as long as the app does.
 */
export function createNativeNotifications(deps: {
  cloudFetch(path: string, init?: RequestInit): Promise<Response>;
  store: KeyValueStore;
}): NativeNotifications {
  const { cloudFetch, store } = deps;
  const permission = async () => toPermission(await Notifications.getPermissionsAsync());
  const registration = new PushRegistration({
    platform: Platform.OS === "ios" ? "apns" : "fcm",
    environment: pushEnvironment,
    permission,
    deviceToken,
    keys: CompozyBridge,
    cloudFetch,
    store,
  });
  const opens = new PendingOpens(store);
  let visible: VisibleSession | null = null;

  Notifications.addPushTokenListener(({ data }) => registration.tokenChanged(String(data)));
  // Android: a new token can arrive while only the messaging service runs.
  CompozyBridge.addListener("pushToken", ({ token }) => registration.tokenChanged(token));

  // Native code draws notifications in the language of the app, also when the app does not run.
  const shareLocale = () => CompozyBridge.setLocale(getLocale());
  shareLocale();
  subscribeLocale(shareLocale);

  if (Platform.OS === "ios") {
    Notifications.setNotificationHandler({
      async handleNotification(notification) {
        const fields = routingFields(notification);
        const shows =
          registration.accepts(fields.device_id) &&
          !(
            visible &&
            fields.computer_id === visible.computerId &&
            fields.session_id === visible.sessionId
          );
        return {
          shouldShowBanner: shows,
          shouldShowList: shows,
          shouldPlaySound: shows,
          shouldSetBadge: false,
        };
      },
    });
    const receive = (response: Notifications.NotificationResponse | null) => {
      if (!response) return;
      opens.receive(readNotificationOpen(routingFields(response.notification)));
      Notifications.clearLastNotificationResponse();
    };
    Notifications.addNotificationResponseReceivedListener(receive);
    // The tap that started the app came before this listener.
    receive(Notifications.getLastNotificationResponse());
  } else {
    Linking.addEventListener("url", ({ url }) => opens.receive(readNotificationLink(url)));
    void Linking.getInitialURL().then(url => {
      // A tap that arrived meanwhile is newer than the link of the launch.
      if (url && !opens.hasPending()) opens.receive(readNotificationLink(url));
    });
  }

  return {
    api: {
      permission,
      async requestPermission() {
        const answer = toPermission(await Notifications.requestPermissionsAsync());
        // The answer returns now. The registration can take as long as the network does.
        void registration.foreground().catch(() => undefined);
        return answer;
      },
      openSystemSettings: () => void Linking.openSettings().catch(() => undefined),
      promptSeen: () => store.getBoolean(KEY_PROMPT_SEEN) ?? false,
      markPromptSeen: () => store.set(KEY_PROMPT_SEEN, true),
      prefs: () => registration.prefs(),
      setPrefs: next => registration.setPrefs(next),
      start: deviceId => registration.start(deviceId),
      setVisibleSession(session) {
        visible = session;
        CompozyBridge.setVisibleSession(session?.computerId ?? null, session?.sessionId ?? null);
      },
      async delivered() {
        const shown: Record<string, unknown>[] =
          Platform.OS === "ios"
            ? (await Notifications.getPresentedNotificationsAsync()).map(routingFields)
            : await CompozyBridge.deliveredNotifications();
        return shown.flatMap(fields => {
          const open = readNotificationOpen(fields);
          return open?.target ? [{ eventId: open.eventId, target: open.target }] : [];
        });
      },
      async dismiss(eventIds) {
        if (Platform.OS !== "ios") {
          await CompozyBridge.dismissNotifications([...eventIds]);
          return;
        }
        // A newer notification of the same session has the same identifier, so the event decides.
        const shown = await Notifications.getPresentedNotificationsAsync();
        const dismissed = new Set(eventIds);
        const old = shown.filter(item => dismissed.has(String(routingFields(item).event_id)));
        await Promise.all(
          old.map(({ request }) => Notifications.dismissNotificationAsync(request.identifier))
        );
      },
      opens,
    },
    handleForeground: () => void registration.foreground().catch(() => undefined),
    reset() {
      registration.stop();
      opens.clear();
      // The text of a delivered notification belongs to the account that signed out.
      void Notifications.dismissAllNotificationsAsync().catch(() => undefined);
    },
  };
}
