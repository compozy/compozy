// Clock override for E2E builds only (EXPO_PUBLIC_E2E=1). Maestro cannot wait five real minutes,
// so E2E-008 opens `<scheme>://e2e/clock-skew?ms=300000` before it sends the app to the background.
// The clock moves forward by that amount when the app returns from that background time.
// Production builds never read the link and always use the real clock.

export const E2E_ENABLED = process.env.EXPO_PUBLIC_E2E === "1";

const CLOCK_SKEW_PATH = "e2e/clock-skew";
const MAX_SKEW_MS = 24 * 60 * 60 * 1000;

export interface E2EClock {
  now(): number;
  /** Returns true when the URL was an E2E clock link. */
  handleLink(url: string): boolean;
  /** Call before the lock sees the same state. */
  handleAppState(state: string): void;
}

/** Returns the query of a clock link. Returns null for every other URL. */
function clockLinkQuery(url: string): string | null {
  const match = /^[a-z][a-z0-9+.-]*:\/\/\/?([^?#]*)(?:\?([^#]*))?/i.exec(url);
  if (!match || match[1]?.replace(/\/+$/, "") !== CLOCK_SKEW_PATH) return null;
  return match[2] ?? "";
}

export function isClockSkewLink(url: string): boolean {
  return clockLinkQuery(url) !== null;
}

/** Reads the skew from a clock link. Returns null for another URL or a value out of range. */
export function parseClockSkew(url: string): number | null {
  const ms = Number(new URLSearchParams(clockLinkQuery(url) ?? "").get("ms"));
  if (!Number.isFinite(ms) || ms <= 0 || ms > MAX_SKEW_MS) return null;
  return Math.floor(ms);
}

export function createE2EClock(
  base: () => number = Date.now,
  enabled: boolean = E2E_ENABLED
): E2EClock {
  let offset = 0;
  let pending = 0;
  let backgrounded = false;
  return {
    now: () => base() + offset,
    handleLink: url => {
      if (!enabled) return false;
      const skew = parseClockSkew(url);
      if (skew === null) return false;
      pending = skew;
      backgrounded = false;
      return true;
    },
    handleAppState: state => {
      if (state === "background") {
        backgrounded = true;
        return;
      }
      // Opening the link can itself make the app inactive and active again. That return must not
      // use the skew, so it waits for a real background time.
      if (state !== "active" || !backgrounded) return;
      offset += pending;
      pending = 0;
      backgrounded = false;
    },
  };
}
