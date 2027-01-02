/** What the phone lets the app show. `undetermined`: the app did not ask yet. */
export type NotificationPermission = "granted" | "denied" | "undetermined";

/** The notification kinds that a user can turn on or off (US-021.AC-1). */
export type NotificationKind = "needsYou" | "finished" | "notices";

/** The choices of this phone. The cloud applies them before it sends a notification. */
export interface NotificationPrefs {
  needsYou: boolean;
  finished: boolean;
  /** Messages that agents write. An old saved choice has no value here, which means off. */
  notices: boolean;
  /** IDs of the computers that send nothing to this phone. */
  mutedComputers: string[];
}

export const DEFAULT_NOTIFICATION_PREFS: NotificationPrefs = {
  needsYou: true,
  finished: false,
  notices: false,
  mutedComputers: [],
};

/** The screen that a notification opens. It holds IDs only. The app reads the content itself. */
export type NotificationTarget =
  | {
      kind: "needs_you";
      computerId: string;
      workspaceId: string;
      sessionId: string;
      requestId: string;
    }
  | { kind: "reminder"; computerId: string; workspaceId: string; sessionId: string }
  | { kind: "finished"; computerId: string; workspaceId: string; sessionId: string }
  /** A message that the agent of the session wrote. */
  | { kind: "notice"; computerId: string; workspaceId: string; sessionId: string }
  /** The list behind a group of notifications. Only Android groups them with their own tap. */
  | { kind: "needs_you_list" }
  | { kind: "finished_list" }
  | { kind: "notice_list" };

/** A notification that the system shows now. */
export interface DeliveredNotification {
  eventId: string;
  target: NotificationTarget;
}

/** The session on the screen. Its own notifications show no banner (US-020.AC-3). */
export interface VisibleSession {
  computerId: string;
  sessionId: string;
}

/** Taps on notifications. A tap waits here until the app is ready to open its screen. */
export interface NotificationOpens {
  subscribe(listener: () => void): () => void;
  /** True while a tap waits. */
  hasPending(): boolean;
  /** Returns the waiting target once. Null when no tap waits, or when it opens no screen. */
  take(): NotificationTarget | null;
}

export interface NotificationsApi {
  permission(): Promise<NotificationPermission>;
  /** Shows the system prompt. The system shows it once: later calls return the stored answer. */
  requestPermission(): Promise<NotificationPermission>;
  /** Opens the notification settings of the app in the system settings. */
  openSystemSettings(): void;
  /** True after the user closed the prompt sheet of the app, with either answer. */
  promptSeen(): boolean;
  markPromptSeen(): void;
  prefs(): NotificationPrefs;
  /** Saves the choices. Rejects when the cloud did not take them: the old ones then stay. */
  setPrefs(next: NotificationPrefs): Promise<void>;
  /**
   * Keeps this phone registered for notifications while the account is signed in. Each device ID
   * is a new sign-in, which needs its own registration. Returns the function that stops it.
   */
  start(deviceId: string): () => void;
  setVisibleSession(session: VisibleSession | null): void;
  /** The notifications that the system shows now, without those that open no screen. */
  delivered(): Promise<DeliveredNotification[]>;
  /** Removes these notifications from the system. */
  dismiss(eventIds: readonly string[]): Promise<void>;
  opens: NotificationOpens;
}
