import { useLayoutEffect } from "react";

import { useRailOverflow } from "@/systems/runtime/components/runtime-selector/use-rail-overflow";

import type { SideTabSelection } from "../types";

export function useSideTabRail(
  count: number,
  selection: SideTabSelection | null,
  renameId: string | null
) {
  const { trackRef, overflow } = useRailOverflow(count);
  const activeId = selection?.kind === "side" ? selection.id : selection?.draftId;

  useLayoutEffect(() => {
    const rail = trackRef.current;
    if (!rail) return;
    const reveal = () => {
      const tab = rail.querySelector<HTMLElement>(renameId ? "[data-renaming]" : "[data-selected]");
      tab?.scrollIntoView({ block: "nearest", inline: "nearest" });
    };
    reveal();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(reveal);
    observer.observe(rail);
    return () => observer.disconnect();
  }, [activeId, count, renameId, trackRef]);

  return { trackRef, overflow };
}
