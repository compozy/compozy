import { useEffect, useState } from "react";

const TICK_MS = 30_000;

/** The current time for relative times. It moves every 30 seconds while the screen shows. */
export function useNow(): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const timer = setInterval(() => setNow(new Date()), TICK_MS);
    return () => clearInterval(timer);
  }, []);
  return now;
}
