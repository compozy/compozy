import { useGlobalSearchParams, usePathname, useRouter, useSegments } from "expo-router";
import { useEffect, useState, useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";
import { useSession } from "@/features/auth/session-context";
import { useComputers } from "@/features/computers/use-computers";
import { useAppLock } from "@/features/lock/app-lock-provider";

import {
  REQUEST_PATH,
  isStartPath,
  notificationRoute,
  opensList,
  visibleSession,
} from "./notification-routes";
import { useNotificationPermission } from "./use-notification-permission";

/**
 * Connects notifications to the running app. It registers the signed-in phone, opens the screen of
 * a tapped notification after the app lock, and offers notifications once. It draws nothing.
 */
export function NotificationCoordinator() {
  const { notifications } = useDataSource();
  const { state } = useSession();
  const { contentVisible } = useAppLock();
  const router = useRouter();
  const pathname = usePathname();
  const inTabs = useSegments()[0] === "(tabs)";
  const params = useGlobalSearchParams<{
    computer?: string;
    session?: string;
    workspace?: string;
    request?: string;
  }>();

  const signedOut = state.status === "signed_out";
  const deviceId =
    state.status === "signed_in" && state.session.plan === "pro" ? state.session.deviceId : null;

  // Each sign-in makes a new device, also when the platform token stays the same.
  useEffect(() => {
    if (deviceId) return notifications.start(deviceId);
  }, [notifications, deviceId]);

  const visible = visibleSession(pathname, params);
  const computerId = visible?.computerId;
  const sessionId = visible?.sessionId;
  useEffect(() => {
    if (!computerId || !sessionId) return;
    notifications.setVisibleSession({ computerId, sessionId });
    return () => notifications.setVisibleSession(null);
  }, [notifications, computerId, sessionId]);

  const { opens } = notifications;
  const pending = useSyncExternalStore(
    listener => opens.subscribe(listener),
    () => opens.hasPending()
  );
  const ready = deviceId !== null && contentVisible && !isStartPath(pathname);

  useEffect(() => {
    if (!pending) return;
    // A tap belongs to the account that was signed in. The next account must not open it.
    if (signedOut) opens.take();
    if (!ready) return;
    const target = opens.take();
    if (!target) return;
    // Each reminder has a new event ID but shares the original request.
    if (
      target.kind === "needs_you" &&
      pathname === REQUEST_PATH &&
      target.computerId === params.computer &&
      target.workspaceId === params.workspace &&
      target.sessionId === params.session &&
      target.requestId === params.request
    )
      return;
    // The anchor puts the list under the card, so Back works after a cold start too.
    const options = { withAnchor: true };
    // A list goes back to its own screen: `navigate` would put a second copy above an open card.
    if (inTabs && !opensList(target)) router.navigate(notificationRoute(target), options);
    // A sheet or a transcript covers the tabs. It closes, or a second copy of the tabs opens above it.
    else router.dismissTo(notificationRoute(target), options);
  }, [
    opens,
    pending,
    ready,
    signedOut,
    inTabs,
    router,
    pathname,
    params.computer,
    params.workspace,
    params.session,
    params.request,
  ]);

  const [offeredTo, setOfferedTo] = useState<string | null>(null);
  if (!ready || pending || offeredTo === deviceId) return null;
  return <PromptOffer onOffer={() => setOfferedTo(deviceId)} />;
}

/** Offers notifications one time for each sign-in. The system also shows its prompt only once. */
function PromptOffer({ onOffer }: { onOffer(): void }) {
  const { notifications } = useDataSource();
  const [seen] = useState(() => notifications.promptSeen());
  const { permission } = useNotificationPermission();
  // The next part reads the computers, so it runs only when an offer is due.
  if (seen || permission !== "undetermined") return null;
  return <OfferWithComputer onOffer={onOffer} />;
}

/** Waits for the first computer. Before that, nothing can send a notification. */
function OfferWithComputer({ onOffer }: { onOffer(): void }) {
  const router = useRouter();
  const { state } = useComputers();
  const hasComputer = state.status === "ready" && state.snapshots.length > 0;

  useEffect(() => {
    if (!hasComputer) return;
    onOffer();
    router.navigate("/allow-notifications");
  }, [hasComputer, onOffer, router]);

  return null;
}
