import type { SessionWindowViewMode } from "../../lib/session-sidebar-scope";
import { SessionPanelToggle } from "../session-panel-toggle";
import { SessionWindowViewControls } from "./session-window-view-controls";

/** A rail with room for the words of the three views and the scope picker. */
const WIDE_RAIL_PX = 440;

/**
 * The head's start edge over the list view: the rail toggle and the view controls. With the
 * rail open the edge spans the rail, so its divider continues the rail's own; with the rail
 * closed the controls fold into one menu. A phone-width window keeps them in the rail.
 */
export function SessionListHeadStart({
  windowId,
  phone,
  compact = false,
  rail,
  view,
  onViewChange,
  onManageComputers,
}: {
  windowId: string;
  phone: boolean;
  compact?: boolean;
  /** The window's rail; the head renders outside the window, so it comes in resolved. */
  rail: { open: boolean; toggle: () => void; width: number };
  view: SessionWindowViewMode;
  onViewChange: (next: SessionWindowViewMode) => void;
  onManageComputers?: () => void;
}) {
  const { open, toggle, width } = rail;
  const aligned = open && !phone && !compact;
  return (
    <div
      className={
        aligned
          ? "flex h-window-head items-center gap-2 border-e border-line pe-3"
          : "flex items-center gap-1"
      }
      data-testid="session-window-head-start"
      style={aligned ? { width: `calc(${width}px - 1rem)` } : undefined}
    >
      <SessionPanelToggle panel="sidebar" open={open} onToggle={toggle} />
      {phone ? null : (
        <SessionWindowViewControls
          compact={!aligned || width < 344}
          onManageComputers={onManageComputers}
          onValueChange={onViewChange}
          value={view}
          viewIconsOnly={width < WIDE_RAIL_PX}
          windowScopeId={windowId}
        />
      )}
    </div>
  );
}
