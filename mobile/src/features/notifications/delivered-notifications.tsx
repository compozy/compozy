import { useGlobalSearchParams, usePathname } from "expo-router";
import { useEffect } from "react";
import { AppState } from "react-native";

import { useDataSource } from "@/data/data-source-context";
import type { NotificationsApi, NotificationTarget } from "@/data/notifications";
import { isPasswordRequestId } from "@/features/credentials/credential-routes";
import {
  usePasswordCount,
  usePasswordRequestEnded,
} from "@/features/credentials/credentials-context";
import { useAppLock } from "@/features/lock/app-lock-provider";
import { useNeedsYouSnapshot, useRequestEnded } from "@/features/needs-you/needs-you-context";

import { visibleSession } from "./notification-routes";

/** Removes the delivered notifications that `isOld` selects. */
async function removeOld(
  notifications: NotificationsApi,
  isOld: (target: NotificationTarget) => boolean | Promise<boolean>
): Promise<void> {
  try {
    const delivered = await notifications.delivered();
    const old = await Promise.all(
      delivered.map(async ({ eventId, target }) => ((await isOld(target)) ? [eventId] : []))
    );
    const eventIds = old.flat();
    if (eventIds.length > 0) await notifications.dismiss(eventIds);
  } catch {
    // They stay in the system. The next return of the app tries again.
  }
}

/**
 * Removes the notifications that have no news for the user: those of the session on the screen, and
 * those of a request that ended. A push also removes the second kind, but iOS does not promise to
 * deliver it. It needs `NeedsYouProvider` and `CredentialsProvider` above it, and it draws nothing.
 */
export function DeliveredNotifications() {
  const { notifications } = useDataSource();
  // The cover and the lock hide the session, so the user did not read it.
  const { contentVisible } = useAppLock();
  const params = useGlobalSearchParams<{ computer?: string; session?: string }>();
  const visible = visibleSession(usePathname(), params);
  const computerId = visible?.computerId;
  const sessionId = visible?.sessionId;

  useEffect(() => {
    if (!contentVisible || !computerId || !sessionId) return;
    const read = () =>
      void removeOld(
        notifications,
        target =>
          "sessionId" in target &&
          target.computerId === computerId &&
          target.sessionId === sessionId
      );
    read();
    // Without the app lock, the content stays visible while the app is away.
    const appState = AppState.addEventListener("change", next => {
      if (next === "active") read();
    });
    return () => appState.remove();
  }, [notifications, contentVisible, computerId, sessionId]);

  const { loadedAt } = useNeedsYouSnapshot();
  const requestEnded = useRequestEnded();
  const passwordEnded = usePasswordRequestEnded();
  // A password request that opens or ends changes only this count.
  const passwordCount = usePasswordCount();
  useEffect(() => {
    if (!contentVisible || loadedAt === 0) return;
    void removeOld(notifications, target => {
      if (target.kind !== "needs_you") return false;
      return isPasswordRequestId(target.requestId) ? passwordEnded(target) : requestEnded(target);
    });
  }, [notifications, contentVisible, loadedAt, passwordCount, passwordEnded, requestEnded]);

  return null;
}
