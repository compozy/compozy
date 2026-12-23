import { useLocale } from "@compozy/i18n/react";
import { useEffect, useState } from "react";

import {
  terminalInputExpiry,
  type TerminalInputExpiry,
  type TerminalInputLifetime,
} from "../lib/terminal-input-expiry";

const EXPIRY_REFRESH_MS = 30_000;

/** How long one request has left, on a clock that moves. `now` fixes the clock for captures. */
export function useTerminalInputExpiry(
  request: TerminalInputLifetime,
  now?: number
): TerminalInputExpiry {
  const locale = useLocale();
  const [liveNow, setLiveNow] = useState(() => now ?? Date.now());
  useEffect(() => {
    if (now !== undefined) return undefined;
    const timer = window.setInterval(() => setLiveNow(Date.now()), EXPIRY_REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [now]);
  return terminalInputExpiry(request, now ?? liveNow, locale);
}
