import { useEffect, useEffectEvent } from "react";

export function useLoadOlderEntries(ready: boolean | undefined, onMore: () => void) {
  const loadOlder = useEffectEvent(onMore);
  useEffect(() => {
    if (ready) loadOlder();
  }, [ready]);
}
