import { createStore } from "@xstate/store";
import { persist, rehydrateStore } from "@xstate/store/persist";

import {
  autoOpenedRightRegion,
  closedRightRegion,
  EMPTY_RIGHT_REGION,
  isRecord,
  normalizedRightRegion,
  openedRightRegion,
  patchedReviewPreference,
  resizedCompanionRightRegion,
  resizedRightRegion,
  tabSelectedRightRegion,
  toggledRightRegion,
  type RightRegionKind,
  type RightRegionReviewPatch,
  type SessionRightRegion,
} from "../lib/right-region";
import { initialRightRegion } from "../lib/right-region-migration";

export const SESSION_RIGHT_REGION_STORAGE_KEY = "compozy:session:right-region:v1";

export interface SessionRightRegionContext {
  /** Per session, shared by every window that shows the session. */
  bySession: Record<string, SessionRightRegion>;
}

function withSession(
  context: SessionRightRegionContext,
  sessionId: string,
  update: (value: SessionRightRegion) => SessionRightRegion
): SessionRightRegionContext {
  if (!sessionId) return context;
  const current = context.bySession[sessionId] ?? EMPTY_RIGHT_REGION;
  const next = update(current);
  if (next === current) return context;
  return { ...context, bySession: { ...context.bySession, [sessionId]: next } };
}

type SurfaceEvent = { sessionId: string; kind: RightRegionKind; panel?: string };

/**
 * The one exclusivity owner of the session window's right side (ADR-011). Each transition sets a
 * single `kind`, so opening any surface closes the one that was open.
 */
export const sessionRightRegionTransitions = {
  opened: (context: SessionRightRegionContext, event: SurfaceEvent) =>
    withSession(context, event.sessionId, value =>
      openedRightRegion(value, event.kind, event.panel)
    ),
  closed: (
    context: SessionRightRegionContext,
    event: Partial<SurfaceEvent> & { sessionId: string }
  ) =>
    withSession(context, event.sessionId, value =>
      closedRightRegion(value, event.kind, event.panel)
    ),
  toggled: (context: SessionRightRegionContext, event: SurfaceEvent) =>
    withSession(context, event.sessionId, value =>
      toggledRightRegion(value, event.kind, event.panel)
    ),
  resized: (
    context: SessionRightRegionContext,
    event: { sessionId: string; size: string; panel?: string }
  ) =>
    withSession(context, event.sessionId, value =>
      resizedRightRegion(value, event.size, event.panel)
    ),
  companionResized: (
    context: SessionRightRegionContext,
    event: { sessionId: string; size: string }
  ) =>
    withSession(context, event.sessionId, value => resizedCompanionRightRegion(value, event.size)),
  reviewPreferenceChanged: (
    context: SessionRightRegionContext,
    event: { sessionId: string; patch: RightRegionReviewPatch }
  ) => withSession(context, event.sessionId, value => patchedReviewPreference(value, event.patch)),
  autoOpened: (context: SessionRightRegionContext, event: { sessionId: string; panel: string }) =>
    withSession(context, event.sessionId, value => autoOpenedRightRegion(value, event.panel)),
  tabSelected: (
    context: SessionRightRegionContext,
    event: { sessionId: string; panel: string; tab: string }
  ) =>
    withSession(context, event.sessionId, value =>
      tabSelectedRightRegion(value, event.panel, event.tab)
    ),
};

function mergeRightRegion(
  persisted: Partial<SessionRightRegionContext>,
  current: SessionRightRegionContext
): SessionRightRegionContext {
  const bySession = { ...current.bySession };
  if (isRecord(persisted.bySession)) {
    for (const [sessionId, value] of Object.entries(persisted.bySession)) {
      const region = normalizedRightRegion(value);
      if (sessionId !== "" && region) bySession[sessionId] = region;
    }
  }
  return { bySession };
}

function browserStorage(): Storage | undefined {
  try {
    return typeof window === "undefined" ? undefined : window.localStorage;
  } catch {
    return undefined;
  }
}

export const sessionRightRegionStore = createStore({
  context: {
    bySession: initialRightRegion(browserStorage(), SESSION_RIGHT_REGION_STORAGE_KEY),
  } as SessionRightRegionContext,
  on: sessionRightRegionTransitions,
}).with(
  persist({
    name: SESSION_RIGHT_REGION_STORAGE_KEY,
    merge: mergeRightRegion,
    pick: context => ({ bySession: context.bySession }),
  })
);

if (typeof window !== "undefined") {
  window.addEventListener("storage", event => {
    if (event.key === SESSION_RIGHT_REGION_STORAGE_KEY) {
      void rehydrateStore(sessionRightRegionStore);
    }
  });
}

export function sessionRightRegion(sessionId: string): SessionRightRegion {
  return sessionRightRegionStore.getSnapshot().context.bySession[sessionId] ?? EMPTY_RIGHT_REGION;
}
