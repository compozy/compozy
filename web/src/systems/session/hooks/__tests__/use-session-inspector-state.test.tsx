// Suite: session inspector open/closed preference
// Invariant: inspector defaults closed; transitions persist per sessionId in the session's right
// region without leaking between sessions.
// Boundary IN: useSessionInspectorState + window.localStorage.
// Boundary OUT: SessionInspector mount, topbar chrome, DetailInspector breakpoints.

import { act, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { SESSION_RIGHT_REGION_STORAGE_KEY } from "@/systems/session-panels/right-region";

import { useSessionInspectorState } from "../use-session-inspector-state";

function storedKinds(): Record<string, unknown> {
  const stored = JSON.parse(window.localStorage.getItem(SESSION_RIGHT_REGION_STORAGE_KEY) ?? "{}");
  const bySession: Record<string, { kind?: unknown }> = stored.context?.bySession ?? {};
  return Object.fromEntries(Object.entries(bySession).map(([id, value]) => [id, value.kind]));
}

beforeEach(() => {
  window.localStorage.clear();
});

afterEach(() => {
  window.localStorage.clear();
});

describe("useSessionInspectorState", () => {
  it("Should default closed when no preference is stored", () => {
    const { result } = renderHook(() => useSessionInspectorState("sess_default"));
    expect(result.current.open).toBe(false);
  });

  it("Should toggle open and persist per sessionId", () => {
    const { result } = renderHook(() => useSessionInspectorState("sess_toggle"));

    act(() => {
      result.current.toggle();
    });
    expect(result.current.open).toBe(true);
    expect(storedKinds()).toMatchObject({ sess_toggle: "inspector" });

    act(() => {
      result.current.toggle();
    });
    expect(result.current.open).toBe(false);
    expect(storedKinds()).toMatchObject({ sess_toggle: "none" });
  });

  it("Should isolate open state across session ids", () => {
    const { result: a } = renderHook(() => useSessionInspectorState("sess_isolated_a"));
    const { result: b } = renderHook(() => useSessionInspectorState("sess_isolated_b"));

    act(() => {
      a.current.setOpen(true);
    });
    expect(a.current.open).toBe(true);
    expect(b.current.open).toBe(false);

    act(() => {
      b.current.setOpen(true);
    });
    expect(b.current.open).toBe(true);
    expect(a.current.open).toBe(true);
    expect(storedKinds()).toMatchObject({
      sess_isolated_a: "inspector",
      sess_isolated_b: "inspector",
    });
  });

  it("Should keep an unnamed session closed without persisting a preference", () => {
    const { result } = renderHook(() => useSessionInspectorState(undefined));
    expect(result.current.open).toBe(false);

    act(() => {
      result.current.toggle();
    });
    expect(result.current.open).toBe(false);
    expect(window.localStorage.getItem(SESSION_RIGHT_REGION_STORAGE_KEY)).toBeNull();

    act(() => {
      result.current.close();
    });
    expect(result.current.open).toBe(false);
  });
});
