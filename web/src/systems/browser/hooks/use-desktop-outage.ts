import { useEffect, useState } from "react";

const OUTAGE_DELAY_MS = 5000;

/** The app connects to the daemon after the page loads, so only a lasting gap is an outage. */
export function useDesktopOutage(disconnected: boolean): boolean {
  const [lasting, setLasting] = useState(false);
  useEffect(() => {
    if (!disconnected) return;
    const timer = setTimeout(() => setLasting(true), OUTAGE_DELAY_MS);
    return () => {
      clearTimeout(timer);
      setLasting(false);
    };
  }, [disconnected]);
  return disconnected && lasting;
}
