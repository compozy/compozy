// Android sign-in callback: a Custom Tab cannot report its result, so the app waits for the App
// Link (`https://app.compozy.com/auth/callback?…`) or for the app to return to the foreground
// without one, which means the user closed the tab (cancel).

/** The config plugin reads the same variable, so native code and JavaScript agree on the link. */
export const AUTH_REDIRECT_URI =
  process.env.EXPO_PUBLIC_COMPOZY_AUTH_REDIRECT_URI ?? "https://app.compozy.com/auth/callback";

export interface PendingRedirect {
  /** The callback URL, or null when the user returned without finishing. */
  result: Promise<string | null>;
  cancel(): void;
}

export type RedirectWaiter = () => PendingRedirect;

export interface Subscription {
  remove(): void;
}

export interface RedirectDeps {
  redirectUri: string;
  addUrlListener(listener: (url: string) => void): Subscription;
  addAppStateListener(listener: (state: string) => void): Subscription;
  /** Grace period after the app returns, for an App Link that arrives just after resume. */
  graceMs?: number;
  setTimer?: (callback: () => void, ms: number) => unknown;
  clearTimer?: (handle: unknown) => void;
}

export function isCallbackUrl(url: string, redirectUri: string): boolean {
  try {
    const target = new URL(url);
    const expected = new URL(redirectUri);
    return target.origin === expected.origin && target.pathname === expected.pathname;
  } catch {
    return false;
  }
}

export function createRedirectWaiter(deps: RedirectDeps): RedirectWaiter {
  const graceMs = deps.graceMs ?? 700;
  const setTimer = deps.setTimer ?? ((callback, ms) => setTimeout(callback, ms));
  const clearTimer =
    deps.clearTimer ?? (handle => clearTimeout(handle as ReturnType<typeof setTimeout>));
  return () => {
    let settle: (value: string | null) => void = () => {};
    const result = new Promise<string | null>(resolve => {
      settle = resolve;
    });
    let done = false;
    let left = false;
    let timer: unknown = null;
    const finish = (value: string | null) => {
      if (done) return;
      done = true;
      if (timer !== null) clearTimer(timer);
      urlSubscription.remove();
      stateSubscription.remove();
      settle(value);
    };
    const urlSubscription = deps.addUrlListener(url => {
      if (isCallbackUrl(url, deps.redirectUri)) finish(url);
    });
    const stateSubscription = deps.addAppStateListener(state => {
      if (state === "background") {
        left = true;
        if (timer !== null) clearTimer(timer);
        timer = null;
      } else if (state === "active" && left && timer === null) {
        timer = setTimer(() => finish(null), graceMs);
      }
    });
    return { result, cancel: () => finish(null) };
  };
}
