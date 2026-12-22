import { shallowEqual } from "@xstate/store";
import { useSelector } from "@xstate/store-react";

import type { DesktopId, TabId, WindowId } from "../lib/window-manager-types";
import { osTabDragStore, type TabDragTarget } from "../stores/os-tab-drag-store";

/** Only an actual drag affects content or the ghost; an armed press stays a plain click. */
export function useOsTabDrag() {
  return useSelector(osTabDragStore, snapshot =>
    snapshot.context.phase === "dragging" ? snapshot.context : null
  );
}

/** The tab whose content a drag from this desktop shows; null while the drag previews none. */
export function useOsTabDragPreviewTab(desktopId: DesktopId): TabId | null {
  return useSelector(osTabDragStore, snapshot => {
    const { phase, session, contentTabId } = snapshot.context;
    return phase === "dragging" && session?.desktopId === desktopId ? contentTabId : null;
  });
}

/** The drop target over this tab's content. Pointer travel inside one target keeps its value. */
export function useOsTabDropTarget(tabId: TabId): TabDragTarget | null {
  return useSelector(
    osTabDragStore,
    snapshot =>
      snapshot.context.phase === "dragging" && snapshot.context.contentTabId === tabId
        ? snapshot.context.target
        : null,
    shallowEqual
  );
}

/** The desktop a tab or window head is dragged from, while a drag is under way; else null. */
export function useOsTabDragSourceDesktop(): string | null {
  return useSelector(osTabDragStore, snapshot =>
    snapshot.context.phase === "dragging" ? (snapshot.context.session?.desktopId ?? null) : null
  );
}

/** The desktop a dragged tab would move to on release, for highlighting its drop target. */
export function useOsTabDragDesktopTarget(): string | null {
  return useSelector(osTabDragStore, snapshot => {
    const { phase, target } = snapshot.context;
    return phase === "dragging" && target?.kind === "desktop" ? target.desktopId : null;
  });
}

/** Whether this window's head is the one being dragged; read per pane, so it stays cheap. */
export function useOsWindowDragged(windowId: WindowId): boolean {
  return useSelector(
    osTabDragStore,
    snapshot =>
      snapshot.context.phase === "dragging" &&
      snapshot.context.session?.source.kind === "head" &&
      snapshot.context.session.source.windowId === windowId
  );
}

/** Whether a drag shows this tab's content as a local preview while another tab stays active. */
export function useOsTabPreviewed(tabId: TabId | null): boolean {
  return useSelector(
    osTabDragStore,
    snapshot =>
      tabId !== null &&
      snapshot.context.phase === "dragging" &&
      snapshot.context.contentTabId === tabId &&
      snapshot.context.session?.activeTabId !== tabId
  );
}
