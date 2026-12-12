import type { OsWindowRoute } from "../lib/os-types";
import type { PaletteViewId } from "../lib/palette-view-registry";
import type { PaletteViewFrame } from "../lib/palette-view-stack";
import type { SeamPreview } from "../lib/seam-preview";
import type {
  DesktopId,
  LayoutRevision,
  PixelPoint,
  PixelRect,
  WindowManagerCommandId,
  WindowManagerConnectionStatus,
} from "../lib/window-manager-types";

export interface WindowManagerBinding {
  readonly workspaceId: string;
  /** The profile whose desks this client is presenting (US-026). */
  readonly profileId: string;
  readonly clientId: string;
}

export interface WindowManagerWorkArea {
  readonly viewportWidth?: number;
  readonly rect: PixelRect;
  readonly origin: PixelPoint;
}

export type WindowManagerOverlay =
  | { kind: "desktops-overview" }
  | { kind: "layout-editor"; desktopId: DesktopId | null };

export interface DesktopOverviewSegmentRequest {
  readonly direction: "earlier" | "later";
  readonly hiddenDesktopIds: readonly DesktopId[];
  readonly anchorDesktopId: DesktopId;
}

/** A desktop menu action the overview finishes on its card: rename, or close with a destination. */
export interface DesktopOverviewDesktopAction {
  readonly desktopId: DesktopId;
  readonly action: "rename" | "close";
}

export interface DesktopTransitionIntent {
  readonly fromDesktopId: DesktopId;
  readonly toDesktopId: DesktopId;
  readonly direction: "earlier" | "later";
  readonly mode: "slide" | "crossfade" | "instant";
}

export interface WindowRouteIntent {
  readonly id: string;
  readonly windowId: string;
  readonly route: OsWindowRoute;
  /** Present when navigation also changes the window's semantic instance. */
  readonly instanceKey?: string | null;
  /** Instance displaced by this switch, even if the stream publishes its destination first. */
  readonly sourceInstanceKey?: string;
}

/**
 * Shell-palette request raised from a New Tab window (new-tab picker, tab bar `+`) or from an
 * empty desktop. The palette consumes it as a destination scope (US-005): the pick replaces that
 * window, or, with no window (`null`), becomes the empty desktop's first tab (#1799).
 */
export interface WindowPaletteIntent {
  readonly kind: "destination";
  readonly windowId: string | null;
}

export interface PendingWindowManagerCommand {
  readonly id: string;
  readonly kind: WindowManagerCommandId;
  readonly expectedRevision: LayoutRevision;
}

export interface WindowManagerRevisionConflict {
  readonly commandId: string;
  readonly expectedRevision: LayoutRevision;
  readonly currentRevision: LayoutRevision;
}

export interface WindowManagerDiagnostic {
  readonly code: string;
  readonly message: string;
  readonly severity: "info" | "warning" | "error";
  readonly field: string | null;
}

export type WindowManagerCommandState =
  | { status: "idle"; diagnostic: WindowManagerDiagnostic | null }
  | {
      status: "pending";
      command: PendingWindowManagerCommand;
      diagnostic: WindowManagerDiagnostic | null;
    }
  | {
      status: "conflict";
      conflict: WindowManagerRevisionConflict;
      diagnostic: WindowManagerDiagnostic;
    };

/** Data-only browser interaction context. Query remains the snapshot authority. */
export interface WindowManagerStoreState {
  readonly binding: WindowManagerBinding | null;
  readonly connectionStatus: WindowManagerConnectionStatus;
  readonly workArea: WindowManagerWorkArea | null;
  readonly activeOverlay: WindowManagerOverlay | null;
  readonly overviewSegmentRequest: DesktopOverviewSegmentRequest | null;
  readonly overviewDesktopAction: DesktopOverviewDesktopAction | null;
  readonly transitionIntent: DesktopTransitionIntent | null;
  readonly routeIntents: Readonly<Record<string, WindowRouteIntent>>;
  readonly paletteIntent: WindowPaletteIntent | null;
  /**
   * The palette's nested-view path (ADR-003). Empty is the root palette, so
   * "reopening starts at root" is a reset rather than a rule to remember.
   * It lives beside `paletteIntent` because ⌘E raises the Sessions view from
   * outside the palette tree, exactly like the new-tab picker raises a
   * destination.
   */
  readonly paletteViewStack: readonly PaletteViewFrame[];
  readonly seamPreview: SeamPreview | null;
  readonly commandState: WindowManagerCommandState;
}

export type WindowManagerStoreEvents = {
  bindingBound: { binding: WindowManagerBinding };
  bindingUnbound: {};
  connectionStatusChanged: { status: WindowManagerConnectionStatus };
  workAreaMeasured: { workArea: WindowManagerWorkArea | null };
  overlayOpened: { overlay: WindowManagerOverlay };
  overlayClosed: {};
  overviewSegmentRequested: { request: DesktopOverviewSegmentRequest };
  overviewDesktopActionRequested: { request: DesktopOverviewDesktopAction };
  overviewDesktopActionConsumed: {};
  desktopStateObserved: {
    activeDesktopId: string;
    reconciledIntent: DesktopTransitionIntent | null;
  };
  transitionIntentChanged: { intent: DesktopTransitionIntent | null };
  transitionIntentRejected: { binding: WindowManagerBinding; toDesktopId: string };
  routeIntentSet: { intent: WindowRouteIntent };
  routeIntentCleared: { windowId: string; intentId: string };
  paletteIntentRequested: { intent: WindowPaletteIntent };
  paletteIntentCleared: {};
  paletteViewPushed: { viewId: PaletteViewId };
  paletteViewPopped: {};
  paletteViewStackSet: { stack: readonly PaletteViewFrame[] };
  seamPreviewSet: { preview: SeamPreview };
  seamPreviewCleared: {};
  commandBegan: { command: PendingWindowManagerCommand };
  commandCompleted: {
    commandId: string;
    diagnostic?: WindowManagerDiagnostic;
    binding?: WindowManagerBinding;
  };
  commandFailed: {
    commandId: string;
    diagnostic: WindowManagerDiagnostic;
    binding?: WindowManagerBinding;
  };
  conflictRecorded: {
    conflict: WindowManagerRevisionConflict;
    diagnostic: WindowManagerDiagnostic;
    binding?: WindowManagerBinding;
  };
  conflictCleared: {};
  diagnosticReported: { diagnostic: WindowManagerDiagnostic };
  diagnosticCleared: {};
};

export type WindowManagerStoreEmitted = {
  commandAccepted: { commandId: string };
};
