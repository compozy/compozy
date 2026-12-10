import { createStore } from "@xstate/store";
import { useSelector } from "@xstate/store-react";

import {
  EMPTY_RIGHT_REGION,
  RIGHT_REGION_DEFAULT_SIZE,
  sessionRightRegionStore,
  type RightRegionDiffMode,
  type RightRegionReviewPatch,
} from "@/systems/session-panels/right-region";

import type { SessionChangesScope } from "../adapters/session-changes-api";

export type SessionDiffMode = RightRegionDiffMode;

/** Transient: a changed file a click asked Changes to focus. `nonce` re-focuses the same path. */
export interface SessionChangeFocus {
  path: string;
  nonce: number;
}

export const SESSION_REVIEW_PANEL_DEFAULT_SIZE = RIGHT_REGION_DEFAULT_SIZE;

let focusNonce = 0;
function nextFocusNonce(): number {
  focusNonce += 1;
  return focusNonce;
}

/**
 * Transient, never persisted. The open state, the width and the Changes options live in the
 * session's right region (ADR-011); this store keeps only what a click or a checkout change asks
 * of the Review panel now.
 */
export const sessionReviewFocusStore = createStore({
  context: {
    /** The changed file a click asked Changes to show, per session. */
    focusedChanges: {} as Record<string, SessionChangeFocus>,
    /** Bumps when the session's checkout changes, remounting root-bound panel state. */
    rootGenerations: {} as Record<string, number>,
  },
  on: {
    changeFocused: (context, event: { sessionId: string; path: string }) => ({
      ...context,
      focusedChanges: {
        ...context.focusedChanges,
        [event.sessionId]: { path: event.path, nonce: nextFocusNonce() },
      },
    }),
    rootChanged: (context, event: { sessionId: string }) => {
      const { [event.sessionId]: _focus, ...focusedChanges } = context.focusedChanges;
      const generation = (context.rootGenerations[event.sessionId] ?? 0) + 1;
      return {
        focusedChanges,
        rootGenerations: { ...context.rootGenerations, [event.sessionId]: generation },
      };
    },
  },
});

/**
 * The session now runs in another checkout: nothing chosen in the old one (a focused change, the
 * Changes base) carries over, and root-bound panel state remounts.
 */
export function resetSessionReviewRoot(sessionId: string): void {
  if (!sessionId) return;
  sessionReviewFocusStore.trigger.rootChanged({ sessionId });
  sessionRightRegionStore.trigger.reviewPreferenceChanged({
    sessionId,
    patch: { base: undefined },
  });
}

/**
 * Opens the session's Review panel on Changes (the PR chip's **Review changes**, a turn's
 * changed-file row). With `path`, Changes focuses that file, or opens the Files window when the
 * summary doesn't list it (US-005.AC-6).
 */
export function requestSessionReviewChanges(
  sessionId: string,
  request: { path?: string; scope?: SessionChangesScope } = {}
): void {
  if (!sessionId) return;
  if (request.scope) {
    sessionRightRegionStore.trigger.reviewPreferenceChanged({
      sessionId,
      patch: { scope: request.scope },
    });
  }
  sessionRightRegionStore.trigger.opened({ sessionId, kind: "review" });
  if (request.path)
    sessionReviewFocusStore.trigger.changeFocused({ sessionId, path: request.path });
}

export type SessionReviewPreferencePatch = Pick<
  RightRegionReviewPatch,
  "diffMode" | "scope" | "base" | "changesTree"
>;

export interface UseSessionReviewPanelStateResult {
  open: boolean;
  size: string;
  diffMode: SessionDiffMode;
  scope: SessionChangesScope | undefined;
  base: string | undefined;
  changesTree: boolean;
  focusedChange: SessionChangeFocus | null;
  /** Changes when the session's checkout changes; keys the panel's root-bound state. */
  rootKey: number;
  setChangesPreference: (patch: SessionReviewPreferencePatch) => void;
  toggle: () => void;
  close: () => void;
  setSize: (size: string) => void;
}

/** The session's Review panel: its part of the right region plus a focused change. */
export function useSessionReviewPanelState(sessionId: string): UseSessionReviewPanelStateResult {
  const region = useSelector(
    sessionRightRegionStore,
    snapshot => snapshot.context.bySession[sessionId] ?? EMPTY_RIGHT_REGION
  );
  const focusedChange = useSelector(
    sessionReviewFocusStore,
    snapshot => snapshot.context.focusedChanges[sessionId] ?? null
  );
  const rootKey = useSelector(
    sessionReviewFocusStore,
    snapshot => snapshot.context.rootGenerations[sessionId] ?? 0
  );
  const trigger = sessionRightRegionStore.trigger;
  return {
    open: sessionId ? region.kind === "review" : false,
    size: region.sizes.review ?? SESSION_REVIEW_PANEL_DEFAULT_SIZE,
    diffMode: region.review.diffMode ?? "unified",
    scope: region.review.scope,
    base: region.review.base,
    changesTree: region.review.changesTree ?? true,
    focusedChange,
    rootKey,
    setChangesPreference: patch => trigger.reviewPreferenceChanged({ sessionId, patch }),
    toggle: () => trigger.toggled({ sessionId, kind: "review" }),
    close: () => trigger.closed({ sessionId, kind: "review" }),
    setSize: size => trigger.resized({ sessionId, size }),
  };
}
