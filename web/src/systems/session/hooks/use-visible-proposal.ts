import { useCurrentWindowLiveDataEnabled } from "@/hooks/use-window-live-data";
import { useEffect, useEffectEvent, useRef } from "react";
import type { CompanionProposalItem } from "../components/always-on/companion/always-on-companion-types";

export function useVisibleProposal(
  item: CompanionProposalItem,
  onSeen?: (item: CompanionProposalItem) => void
) {
  const ref = useRef<HTMLDivElement>(null);
  const live = useCurrentWindowLiveDataEnabled();
  const enabled = Boolean(live && onSeen && item.state === "pending" && item.picksTracked);
  const record = useEffectEvent(() => onSeen?.(item));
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
  }, [enabled, item.id]);
  return ref;
}
