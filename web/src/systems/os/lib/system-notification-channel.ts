import { revealDesktopWindow } from "./desktop-shell-bridge";

/**
 * The system (OS) notification channel and its truthful platform state.
 *
 * The rule this module exists to keep: no control renders for a channel the
 * platform does not support, and the setting never claims to be armed when it
 * is not. A denied permission is a rendered state with a way forward, not an
 * error and not a silent no-op — so the operator is never left believing alerts
 * will reach them when they cannot.
 */

export type SystemNotificationState =
  /** No Notification API here (some browsers, insecure contexts). */
  | "unsupported"
  /** Supported, permission never asked. Enabling walks the platform flow. */
  | "default"
  /** Supported, permission refused. In-app delivery continues. */
  | "denied"
  /** Supported and granted — the only state that may claim to be armed. */
  | "granted";

export interface SystemNotificationOptions {
  title: string;
  body?: string;
  /** Collapses repeats of the same subject in the platform's own stack. */
  tag?: string;
  /** Suppresses the platform notification sound when another alert already chimed. */
  silent?: boolean;
  onActivate?: () => void;
}

export function systemNotificationState(): SystemNotificationState {
  // `typeof`, not `in`: an insecure context can leave the property present but
  // undefined, and reading `.permission` off it would throw.
  if (typeof window === "undefined" || typeof window.Notification === "undefined") {
    return "unsupported";
  }
  const permission = window.Notification.permission;
  if (permission === "granted") return "granted";
  if (permission === "denied") return "denied";
  return "default";
}

export function systemNotificationsSupported(): boolean {
  return systemNotificationState() !== "unsupported";
}

/** Only a granted permission arms the channel — `default` is not armed. */
export function systemNotificationsArmed(enabled: boolean): boolean {
  return enabled && systemNotificationState() === "granted";
}

/**
 * Walks the platform permission flow. Returns the state afterwards so the
 * caller renders what actually happened rather than what it hoped for.
 */
export async function requestSystemNotifications(): Promise<SystemNotificationState> {
  if (systemNotificationState() === "unsupported") return "unsupported";
  try {
    await window.Notification.requestPermission();
  } catch {
    // A browser that rejects the request leaves the permission untouched; the
    // state read below is still the truth.
  }
  return systemNotificationState();
}

/**
 * The notifications the platform may still show, by tag. The platform keeps them after the app
 * comes forward, so the app closes the ones whose subject is handled.
 */
const shown = new Map<string, Notification>();

function forget(tag: string, notification: Notification): void {
  // A newer notification with the same tag replaced this one on screen and in the map.
  if (shown.get(tag) === notification) shown.delete(tag);
}

/** Tags of the notifications the platform may still show. */
export function shownSystemNotificationTags(): string[] {
  return [...shown.keys()];
}

/** Withdraws the notification with this tag, when the platform still shows it. */
export function closeSystemNotification(tag: string): void {
  const notification = shown.get(tag);
  if (!notification) return;
  shown.delete(tag);
  notification.close();
}

/**
 * Fires a system notification. Callers gate on the app being unfocused or
 * hidden — a visible app owns that moment with its toast, and firing both would
 * double-notify (Business Rule 18).
 */
export function showSystemNotification(options: SystemNotificationOptions): boolean {
  if (systemNotificationState() !== "granted") return false;
  try {
    const notification = new window.Notification(options.title, {
      ...(options.body ? { body: options.body } : {}),
      ...(options.tag ? { tag: options.tag } : {}),
      ...(options.silent !== undefined ? { silent: options.silent } : {}),
    });
    const { tag } = options;
    if (tag) {
      shown.set(tag, notification);
      notification.onclose = () => forget(tag, notification);
    }
    notification.onclick = () => {
      window.focus();
      revealDesktopWindow();
      options.onActivate?.();
      if (tag) forget(tag, notification);
      notification.close();
    };
    return true;
  } catch {
    return false;
  }
}
