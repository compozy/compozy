import type { NotificationOpens, NotificationTarget } from "@/data/notifications";
import type { KeyValueStore } from "@/data/key-value-store";
import { ALL_PROJECTS_ID } from "@/data/session-summary";

/** One tap on a notification. `target` is null when the notification opens no screen (a test). */
export interface NotificationOpen {
  eventId: string;
  target: NotificationTarget | null;
}

/** The Android service opens the app with this link (`PushNotifications.kt`). */
const NOTIFICATION_LINK = /^[a-z][a-z0-9+.-]*:\/\/notification\/?(?:\?([^#]*))?(?:#.*)?$/i;

/** The IDs go into a route and into request paths, so no other character may pass. */
const ID = /^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$/;

const KEY_LAST_OPEN = "notifications.last_open";

function readId(value: unknown): string | null {
  return typeof value === "string" && ID.test(value) ? value : null;
}

/** A session of "All projects" has an empty workspace ID. The computer serves it at `@user`. */
function readWorkspaceId(value: unknown): string | null {
  return value === "" ? ALL_PROJECTS_ID : readId(value);
}

/**
 * Reads the routing fields of a notification: the `compozy` object of the APNs payload or the query
 * of the Android link. Both use the wire names of the cloud. Any app can send a link, so a field
 * with a bad value gives no screen.
 */
export function readNotificationOpen(fields: Record<string, unknown>): NotificationOpen | null {
  const eventId = readId(fields.event_id);
  if (!eventId) return null;
  return { eventId, target: readTarget(fields) };
}

function readTarget(fields: Record<string, unknown>): NotificationTarget | null {
  if (
    fields.kind === "needs_you_list" ||
    fields.kind === "finished_list" ||
    fields.kind === "notice_list"
  ) {
    return { kind: fields.kind };
  }
  const computerId = readId(fields.computer_id);
  const workspaceId = readWorkspaceId(fields.workspace_id);
  const sessionId = readId(fields.session_id);
  if (!computerId || !workspaceId || !sessionId) return null;
  // A return from Later has no request. A request reminder opens the original card.
  if (
    fields.kind === "finished" ||
    fields.kind === "notice" ||
    (fields.kind === "reminder" && (fields.request_id == null || fields.request_id === ""))
  )
    return { kind: fields.kind, computerId, workspaceId, sessionId };
  const requestId = readId(fields.request_id);
  if ((fields.kind !== "needs_you" && fields.kind !== "reminder") || !requestId) return null;
  return { kind: "needs_you", computerId, workspaceId, sessionId, requestId };
}

/** Reads the link that the Android notification opens. Null for every other link. */
export function readNotificationLink(url: string): NotificationOpen | null {
  const query = NOTIFICATION_LINK.exec(url)?.[1];
  if (!query) return null;
  return readNotificationOpen(Object.fromEntries(new URLSearchParams(query)));
}

/** Holds the last tap until the app can show its screen. */
export class PendingOpens implements NotificationOpens {
  private pending: NotificationOpen | null = null;
  private readonly listeners = new Set<() => void>();

  constructor(private readonly store: Pick<KeyValueStore, "getString" | "set">) {}

  receive(open: NotificationOpen | null): void {
    if (!open) return;
    this.pending = open;
    this.emit();
  }

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  hasPending = (): boolean => this.pending !== null;

  clear(): void {
    if (!this.pending) return;
    this.pending = null;
    this.emit();
  }

  take(): NotificationTarget | null {
    const open = this.pending;
    if (!open) return null;
    this.pending = null;
    this.emit();
    // Android starts the app again with the last link, for example from the list of recent apps.
    if (this.store.getString(KEY_LAST_OPEN) === open.eventId) return null;
    this.store.set(KEY_LAST_OPEN, open.eventId);
    return open.target;
  }

  private emit(): void {
    for (const listener of this.listeners) listener();
  }
}
