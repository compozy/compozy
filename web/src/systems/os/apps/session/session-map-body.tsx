import { useState, type ReactNode } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import {
  Camera,
  FleetFailed,
  FleetMap,
  usePlaceStyle,
  type FleetMapProps,
  type PlaceStyleId,
} from "@/systems/fleet";
import { useSessionWindowViewState } from "@/systems/session";
import type { AllComputersSessionCatalog } from "@/systems/session/catalog";

import { useCurrentWindowVisible } from "../../hooks/use-focused-session-id";
import { useSessionListLifecycleActions } from "../../hooks/use-session-list-lifecycle-actions";
import { useSessionMapActions } from "./hooks/use-session-map-actions";
import { useSessionMapDrawer } from "./hooks/use-session-map-drawer";
import { windowMapCamera } from "./hooks/use-session-map-memory";
import { useSessionMapRoom } from "./hooks/use-session-map-room";
import { SessionBoardDrawer } from "./session-board-drawer";
import { SessionLifecycleDialogs } from "./session-lifecycle-dialogs";
import { SessionMapSkeleton } from "./session-map-skeleton";

export interface SessionMapBodyProps {
  windowId: string;
  /** The window's session view, shown in the drawer while the route asks for it. */
  session: ReactNode;
  sessionId: string | null;
  computerId: ComputerId;
  drawerOpen: boolean;
  catalog: AllComputersSessionCatalog;
  styleId: PlaceStyleId;
  /** Width of the window body, which the map and the drawer share. */
  width: number | null;
  /** The filters that are on, over the map. */
  filters: ReactNode;
  onExpand: () => void;
  onNewSession: () => void;
}

/** The map with the session panel beside it. It has its own chunk, with the whole fleet module. */
export function SessionMapBody({
  windowId,
  session,
  sessionId,
  computerId,
  drawerOpen,
  catalog,
  styleId,
  width,
  filters,
  onExpand,
  onNewSession,
}: SessionMapBodyProps) {
  const { drawerWidth, setDrawerWidth } = useSessionWindowViewState();
  const { snapshot, room, onOpenRoom } = useSessionMapRoom(windowId, catalog);
  // Apart, because a read of an object that holds a ref counts as a read of the ref.
  const {
    mapRef,
    close,
    step,
    openInDrawer,
    selectedKey,
    onOpenSession,
    returnFocus,
    onSessionRemoved,
  } = useSessionMapDrawer({
    windowId,
    sessionId,
    computerId,
    open: drawerOpen,
    snapshot,
    room,
    catalog,
  });
  const lifecycle = useSessionListLifecycleActions({ onRemoved: onSessionRemoved });
  const mapActions = useSessionMapActions(snapshot, catalog.retry);
  return (
    <>
      <SessionBoardDrawer
        actions={lifecycle.actions}
        computerId={computerId}
        onClose={close}
        onExpand={onExpand}
        onOpenSession={openInDrawer}
        onStep={step}
        onWidthChange={setDrawerWidth}
        open={drawerOpen}
        returnFocus={returnFocus}
        session={session}
        sessionId={sessionId}
        width={drawerWidth}
      >
        <div
          className="flex min-h-0 min-w-0 flex-1 flex-col"
          data-testid="session-map"
          ref={mapRef}
        >
          {filters}
          <StyledMap
            {...mapActions}
            onNewSession={onNewSession}
            onOpenRoom={onOpenRoom}
            onOpenSession={onOpenSession}
            onRetry={() => catalog.retry()}
            room={room}
            selectedSessionId={selectedKey}
            snapshot={snapshot}
            styleId={styleId}
            wholeWidth={width}
            windowId={windowId}
          />
        </div>
      </SessionBoardDrawer>
      <SessionLifecycleDialogs lifecycle={lifecycle} />
    </>
  );
}

interface StyledMapProps extends Omit<
  FleetMapProps,
  "style" | "visible" | "camera" | "focusedComputerId" | "onFocusComputer"
> {
  windowId: string;
  styleId: PlaceStyleId;
}

/** The map in the style of the window. The style before it stays until the new one is here. */
function StyledMap({ windowId, styleId, ...map }: StyledMapProps) {
  const visible = useCurrentWindowVisible();
  const { style, failed, retry } = usePlaceStyle(styleId);
  const [camera] = useState(() => windowMapCamera(windowId, () => new Camera()));
  const [focusedComputerId, setFocusedComputerId] = useState<string | null>(null);
  if (failed) {
    return (
      <div className="relative min-h-0 min-w-0 flex-1 overflow-hidden">
        <FleetFailed onRetry={retry} />
      </div>
    );
  }
  if (!style) return <SessionMapSkeleton />;
  return (
    <FleetMap
      {...map}
      camera={camera}
      focusedComputerId={focusedComputerId}
      onFocusComputer={setFocusedComputerId}
      style={style}
      visible={visible}
    />
  );
}
