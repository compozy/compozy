import { AUTH_REDIRECT_URI, isCallbackUrl } from "@/platform/auth/redirect";
import { isClockSkewLink } from "@/platform/e2e-clock";
import { isE2EPushLink } from "@/platform/e2e-push";
import { isNotificationLink } from "@/platform/notifications/notification-open";

const PLATFORM_LINKS: ((path: string) => boolean)[] = [
  path => isCallbackUrl(path, AUTH_REDIRECT_URI),
  isClockSkewLink,
  isE2EPushLink,
  // The notification coordinator opens the screen, after the app lock.
  isNotificationLink,
];

/**
 * Links that the platform services read. They open no screen: the app stays where it is, or starts
 * at its first screen when the link launched it.
 */
export function redirectSystemPath({
  path,
  initial,
}: {
  path: string;
  initial: boolean;
}): string | null {
  if (!PLATFORM_LINKS.some(matches => matches(path))) return path;
  return initial ? "/" : null;
}
