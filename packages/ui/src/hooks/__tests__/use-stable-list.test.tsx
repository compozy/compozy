import { renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { useStableList } from "../use-stable-list";

interface Item {
  id: string;
  state: string;
}

function renderList(first: readonly Item[] | undefined) {
  return renderHook(({ list }: { list: readonly Item[] | undefined }) => useStableList(list), {
    initialProps: { list: first },
  });
}

describe("useStableList", () => {
  it("keeps the list when a new one has the same items", () => {
    const first = [{ id: "api", state: "working" }];
    const { result, rerender } = renderList(first);
    rerender({ list: [{ id: "api", state: "working" }] });
    expect(result.current).toBe(first);
  });

  it("gives a new list and keeps each item that did not change", () => {
    const first = [
      { id: "api", state: "working" },
      { id: "docs", state: "working" },
    ];
    const { result, rerender } = renderList(first);
    rerender({
      list: [
        { id: "api", state: "working" },
        { id: "docs", state: "done" },
      ],
    });
    expect(result.current).not.toBe(first);
    expect(result.current?.[0]).toBe(first[0]);
    expect(result.current?.[1]).toEqual({ id: "docs", state: "done" });
  });

  it("follows a shorter list and a list that goes away", () => {
    const first = [
      { id: "api", state: "working" },
      { id: "docs", state: "working" },
    ];
    const { result, rerender } = renderList(first);
    rerender({ list: [{ id: "api", state: "working" }] });
    expect(result.current).toEqual([first[0]]);
    rerender({ list: undefined });
    expect(result.current).toBeUndefined();
  });
});
