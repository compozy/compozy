// Suite: session right region (ADR-011)
// Invariant: one per-session value owns which right-side surface is open; it upgrades the two
// older stores losslessly and never writes or removes them.
// Boundary IN: migration reader, right-region store, useSessionRightRegion, Review/Inspector views.
// Boundary OUT: panel host content, ResizablePanel layout (session window suite).

import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useSessionInspectorState } from "@/systems/session/hooks/use-session-inspector-state";
import { useSessionReviewPanelState } from "@/systems/session/hooks/use-session-review-panel-state";

import {
  LEGACY_INSPECTOR_STORAGE_KEY,
  LEGACY_REVIEW_PANEL_STORAGE_KEY,
  migrateLegacyRightRegion,
  SESSION_RIGHT_REGION_STORAGE_KEY,
  sessionRightRegion,
  sessionRightRegionStore,
  toggleSessionPanel,
  useSessionRightRegion,
} from "../right-region";

/** A value exactly as the old persist extension stored it. */
function envelope(bySession: Record<string, unknown>): string {
  return JSON.stringify({ context: { bySession }, version: 0 });
}

const REVIEW_FULL = {
  open: true,
  size: "38.5%",
  diffMode: "split",
  scope: "branch",
  base: "origin/release-1",
  changesTree: false,
} as const;
const REVIEW_CLOSED = { open: false, size: "52%", scope: "uncommitted" } as const;

describe("migrateLegacyRightRegion [UT-040]", () => {
  it.each([
    {
      name: "both old keys present",
      review: envelope({ "sess-a": REVIEW_FULL, "sess-b": REVIEW_CLOSED }),
      inspector: envelope({ "sess-b": true, "sess-c": false }),
      kinds: { "sess-a": "review", "sess-b": "inspector", "sess-c": "none" },
    },
    {
      name: "only Review",
      review: envelope({ "sess-a": REVIEW_FULL, "sess-b": REVIEW_CLOSED }),
      inspector: null,
      kinds: { "sess-a": "review", "sess-b": "none" },
    },
    {
      name: "only Inspector",
      review: null,
      inspector: envelope({ "sess-b": true, "sess-c": false }),
      kinds: { "sess-b": "inspector", "sess-c": "none" },
    },
    { name: "both absent", review: null, inspector: null, kinds: {} },
    {
      name: "corrupt Review JSON",
      review: "{not json",
      inspector: envelope({ "sess-b": true }),
      kinds: { "sess-b": "inspector" },
    },
    {
      name: "corrupt Inspector JSON",
      review: envelope({ "sess-a": REVIEW_FULL }),
      inspector: "[]",
      kinds: { "sess-a": "review" },
    },
    {
      name: "both open for one session",
      review: envelope({ "sess-a": REVIEW_FULL }),
      inspector: envelope({ "sess-a": true }),
      kinds: { "sess-a": "review" },
    },
  ])("Should migrate $name", ({ review, inspector, kinds }) => {
    const migrated = migrateLegacyRightRegion(review, inspector);
    expect(Object.fromEntries(Object.entries(migrated).map(([id, v]) => [id, v.kind]))).toEqual(
      kinds
    );
  });

  it("Should keep every persisted Review field equal for every session", () => {
    const stored = { "sess-a": REVIEW_FULL, "sess-b": REVIEW_CLOSED };
    const migrated = migrateLegacyRightRegion(envelope(stored), null);
    for (const [sessionId, before] of Object.entries(stored)) {
      const after = migrated[sessionId]!;
      expect({
        open: after.kind === "review",
        size: after.sizes.review,
        diffMode: after.review.diffMode,
        scope: after.review.scope,
        base: after.review.base,
        changesTree: after.review.changesTree,
      }).toEqual({
        open: before.open,
        size: before.size,
        diffMode: "diffMode" in before ? before.diffMode : undefined,
        scope: before.scope,
        base: "base" in before ? before.base : undefined,
        changesTree: "changesTree" in before ? before.changesTree : undefined,
      });
    }
  });

  // A preference stored while Review still had a Files tab reads back as the Changes-only panel.
  it("Should drop a stored Files tab and invalid values without losing the rest", () => {
    const migrated = migrateLegacyRightRegion(
      envelope({
        "sess-a": { open: true, tab: "files", size: "40%", diffMode: "split" },
        "sess-b": { open: "yes" },
        "sess-c": { open: false, size: "wide", scope: "everything", base: "" },
      }),
      envelope({ "sess-d": "true" })
    );
    expect(migrated["sess-a"]).toMatchObject({
      kind: "review",
      sizes: { review: "40%" },
      review: { diffMode: "split" },
    });
    expect(migrated["sess-a"]?.review).toEqual({ diffMode: "split" });
    expect(migrated["sess-b"]).toBeUndefined();
    expect(migrated["sess-c"]).toMatchObject({
      kind: "none",
      sizes: { extension: {} },
      review: {},
    });
    expect(migrated["sess-c"]?.sizes.review).toBeUndefined();
    expect(migrated["sess-d"]).toBeUndefined();
  });
});

describe("right-region store upgrade [UT-040]", () => {
  beforeEach(() => {
    window.localStorage.clear();
    vi.resetModules();
  });

  afterEach(() => {
    window.localStorage.clear();
  });

  it("Should read the old keys once and never write or remove them", async () => {
    const review = envelope({ "sess-a": REVIEW_FULL });
    const inspector = envelope({ "sess-b": true });
    window.localStorage.setItem(LEGACY_REVIEW_PANEL_STORAGE_KEY, review);
    window.localStorage.setItem(LEGACY_INSPECTOR_STORAGE_KEY, inspector);

    const first = await import("@/systems/session-panels/stores/right-region-store");
    expect(first.sessionRightRegion("sess-a")).toMatchObject({
      kind: "review",
      sizes: { review: "38.5%" },
      review: { diffMode: "split", scope: "branch", base: "origin/release-1", changesTree: false },
    });
    expect(first.sessionRightRegion("sess-b").kind).toBe("inspector");

    first.sessionRightRegionStore.trigger.opened({ sessionId: "sess-a", kind: "inspector" });
    const written = JSON.parse(window.localStorage.getItem(SESSION_RIGHT_REGION_STORAGE_KEY)!);
    expect(written.context.bySession["sess-a"].kind).toBe("inspector");
    expect(written.context.bySession["sess-a"].review.base).toBe("origin/release-1");
    expect(written.context.bySession["sess-b"].kind).toBe("inspector");
    expect(window.localStorage.getItem(LEGACY_REVIEW_PANEL_STORAGE_KEY)).toBe(review);
    expect(window.localStorage.getItem(LEGACY_INSPECTOR_STORAGE_KEY)).toBe(inspector);

    // The next load reads the new key; a later change to an old key is not read again.
    window.localStorage.setItem(
      LEGACY_REVIEW_PANEL_STORAGE_KEY,
      envelope({ "sess-a": REVIEW_FULL, "sess-z": REVIEW_FULL })
    );
    vi.resetModules();
    const second = await import("@/systems/session-panels/stores/right-region-store");
    const { rehydrateStore } = await import("@xstate/store/persist");
    await rehydrateStore(second.sessionRightRegionStore);
    expect(second.sessionRightRegion("sess-a").kind).toBe("inspector");
    expect(second.sessionRightRegion("sess-z").kind).toBe("none");
  });

  // Invariant: the Questions panel follows a live questionnaire, so a reload never reopens it; the
  // rest of the session's region value survives.
  it("Should never restore an open Questions panel from storage", async () => {
    const first = await import("@/systems/session-panels/stores/right-region-store");
    first.sessionRightRegionStore.trigger.resized({ sessionId: "sess-q", size: "41%" });
    first.sessionRightRegionStore.trigger.opened({ sessionId: "sess-q", kind: "questions" });
    expect(first.sessionRightRegion("sess-q").kind).toBe("questions");

    vi.resetModules();
    const second = await import("@/systems/session-panels/stores/right-region-store");
    const { rehydrateStore } = await import("@xstate/store/persist");
    await rehydrateStore(second.sessionRightRegionStore);
    expect(second.sessionRightRegion("sess-q")).toMatchObject({
      kind: "none",
      sizes: { review: "41%" },
    });
  });
});

describe("right-region exclusivity [UT-041]", () => {
  const sessionId = "sess-exclusive";

  beforeEach(() => {
    sessionRightRegionStore.trigger.closed({ sessionId });
  });

  it("Should close Review when the Questions panel opens, and the reverse", () => {
    const { result } = renderHook(() => ({
      region: useSessionRightRegion(sessionId),
      review: useSessionReviewPanelState(sessionId),
    }));

    act(() => result.current.review.toggle());
    act(() => result.current.region.open("questions"));
    expect(sessionRightRegion(sessionId).kind).toBe("questions");
    expect(result.current.review.open).toBe(false);

    act(() => result.current.review.toggle());
    expect(sessionRightRegion(sessionId).kind).toBe("review");
  });

  it("Should close Review when the extension panel opens, and the reverse", () => {
    const { result } = renderHook(() => ({
      region: useSessionRightRegion(sessionId),
      review: useSessionReviewPanelState(sessionId),
      inspector: useSessionInspectorState(sessionId),
    }));

    act(() => result.current.review.toggle());
    expect(result.current.review.open).toBe(true);

    act(() => result.current.region.open("extension", "ext.swarm.swarm"));
    expect(sessionRightRegion(sessionId)).toMatchObject({
      kind: "extension",
      panel: "ext.swarm.swarm",
    });
    expect(result.current.review.open).toBe(false);
    expect(result.current.region.extensionPanel).toBe("ext.swarm.swarm");

    act(() => result.current.review.toggle());
    expect(result.current.review.open).toBe(true);
    expect(result.current.region.extensionPanel).toBeNull();

    act(() => result.current.inspector.setOpen(true));
    expect(result.current.inspector.open).toBe(true);
    expect(result.current.review.open).toBe(false);
  });

  it("Should show the same open panel, size and tab in two windows of one session", () => {
    const first = renderHook(() => useSessionRightRegion(sessionId));
    const second = renderHook(() => useSessionRightRegion(sessionId));

    act(() => {
      first.result.current.open("extension", "ext.swarm.swarm");
      first.result.current.resize("60%", "ext.swarm.swarm");
      first.result.current.selectTab("ext.swarm.swarm", "messages");
    });

    expect(second.result.current.extensionPanel).toBe("ext.swarm.swarm");
    expect(second.result.current.extensionSize).toBe("60%");
    expect(second.result.current.value.tabs).toEqual({ "ext.swarm.swarm": "messages" });

    act(() => second.result.current.close("extension"));
    expect(first.result.current.extensionPanel).toBeNull();
    // Closing keeps the size and tab for the next open.
    act(() => first.result.current.open("extension"));
    expect(second.result.current.extensionPanel).toBe("ext.swarm.swarm");
    expect(second.result.current.extensionSize).toBe("60%");
  });

  it("Should toggle the last used active panel, else the first active one", () => {
    toggleSessionPanel(sessionId, []);
    expect(sessionRightRegion(sessionId).kind).toBe("none");

    toggleSessionPanel(sessionId, ["ext.a.one", "ext.b.two"]);
    expect(sessionRightRegion(sessionId)).toMatchObject({ kind: "extension", panel: "ext.a.one" });
    toggleSessionPanel(sessionId, ["ext.a.one", "ext.b.two"]);
    expect(sessionRightRegion(sessionId).kind).toBe("none");

    sessionRightRegionStore.trigger.opened({ sessionId, kind: "extension", panel: "ext.b.two" });
    sessionRightRegionStore.trigger.opened({ sessionId, kind: "review" });
    toggleSessionPanel(sessionId, ["ext.a.one", "ext.b.two"]);
    expect(sessionRightRegion(sessionId)).toMatchObject({ kind: "extension", panel: "ext.b.two" });

    // A last-used panel that is no longer active gives way to the first active one.
    sessionRightRegionStore.trigger.closed({ sessionId });
    toggleSessionPanel(sessionId, ["ext.a.one"]);
    expect(sessionRightRegion(sessionId)).toMatchObject({ kind: "extension", panel: "ext.a.one" });
  });

  it("Should keep a manually closed panel closed when its first badge arrives", () => {
    const sessionId = `sess-manual-open-${crypto.randomUUID()}`;
    const { result } = renderHook(() => useSessionRightRegion(sessionId));
    act(() => result.current.open("extension", "ext.swarm.swarm"));
    act(() => result.current.close("extension"));
    act(() => result.current.autoOpen("ext.swarm.swarm"));
    expect(sessionRightRegion(sessionId).kind).toBe("none");
  });

  it("Should open a badge open_once panel by itself only once and only into an empty region", () => {
    // The flag is per session and never resets, so a retry needs a session of its own.
    const sessionId = `sess-auto-open-${crypto.randomUUID()}`;
    const { result } = renderHook(() => useSessionRightRegion(sessionId));

    act(() => result.current.open("review"));
    act(() => result.current.autoOpen("ext.swarm.swarm"));
    expect(sessionRightRegion(sessionId).kind).toBe("review");

    act(() => result.current.close());
    act(() => result.current.autoOpen("ext.swarm.swarm"));
    expect(sessionRightRegion(sessionId)).toMatchObject({
      kind: "extension",
      panel: "ext.swarm.swarm",
      auto_opened: { "ext.swarm.swarm": true },
    });

    // After the operator closes it, the same badge never opens it again.
    act(() => result.current.close("extension"));
    act(() => result.current.autoOpen("ext.swarm.swarm"));
    expect(sessionRightRegion(sessionId).kind).toBe("none");
  });
});
