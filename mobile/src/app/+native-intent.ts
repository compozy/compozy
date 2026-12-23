/**
 * Every link that another app, a web page, or the system gives to this app comes here first. No
 * link opens a screen: the app stays where it is, or starts at its first screen when the link
 * launched it. So a link cannot select a route or give a screen its parameters.
 *
 * The services of the platform listen for the links that CompozyOS makes, and read them on their own:
 * - the sign-in callback (`platform/auth/redirect.ts`);
 * - the Android notification (`platform/notifications/notification-open.ts`), whose screen opens
 *   after the app lock;
 * - the links of E2E builds (`platform/e2e-clock.ts` and `platform/e2e-push.ts`).
 *
 * The development client reads its own link before the app starts. Navigation inside the app does not
 * come here.
 */
export function redirectSystemPath({ initial }: { path: string; initial: boolean }): string | null {
  return initial ? "/" : null;
}
