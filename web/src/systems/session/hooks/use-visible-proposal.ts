import { useCurrentWindowLiveDataEnabled } from "@/hooks/use-window-live-data";
import { useEffect, useEffectEvent, useRef } from "react";

export function useVisibleProposal(id: string, onSeen?: () => void) {
  const ref = useRef<HTMLDivElement>(null);
  const live = useCurrentWindowLiveDataEnabled();
  const enabled = Boolean(live && onSeen);
  const record = useEffectEvent(() => onSeen?.());
  useEffect(() => {
    const node = ref.current;
    if (!enabled || !node || typeof IntersectionObserver === "undefined") return;
    let active = true;
    const observer = new IntersectionObserver(entries => {
      if (
        !active ||
        document.visibilityState !== "visible" ||
        !entries.some(entry => entry.isIntersecting && entry.intersectionRatio > 0)
      )
        return;
      stop();
      record();
    });
    function observe() {
      observer.disconnect();
      if (node && document.visibilityState === "visible") observer.observe(node);
    }
    function stop() {
      active = false;
      observer.disconnect();
      document.removeEventListener("visibilitychange", observe);
    }
    document.addEventListener("visibilitychange", observe);
    observe();
    return stop;
  }, [enabled, id]);
  return ref;
}
