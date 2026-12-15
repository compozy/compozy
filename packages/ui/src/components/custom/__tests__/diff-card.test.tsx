// Suite: DiffCard rendering
// Invariant: every line keeps its kind, sign, and exact text in order, and the
// header stat names additions and deletions.
// Boundary IN: DiffCard. Boundary OUT: diff computation (owned by callers).
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { DiffCard } from "../diff-card";

describe("DiffCard", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should render the path, the stat, and each line with its kind in order", () => {
    const { container } = render(
      <DiffCard
        path="src/app.ts"
        additions={1}
        deletions={1}
        lines={[
          { id: "c0", kind: "context", text: "function a() {" },
          { id: "d1", kind: "del", text: "  return 1;" },
          { id: "a1", kind: "add", text: "  return 2;" },
        ]}
      />
    );

    expect(screen.getByText("src/app.ts")).toBeInTheDocument();
    expect(container.querySelector('[data-slot="diff-card-stat"]')).toHaveTextContent("+1−1");
    const lines = [...container.querySelectorAll('[data-slot="diff-card-line"]')];
    expect(lines.map(line => line.getAttribute("data-kind"))).toEqual(["context", "del", "add"]);
    expect(lines.map(line => line.textContent)).toEqual([
      " function a() {",
      "−  return 1;",
      "+  return 2;",
    ]);
  });

  it.each([
    { path: "src/app.ts", name: "Changes in src/app.ts" },
    { path: <span>src/app.ts</span>, name: "Changes" },
  ])("Should reach the $name region by keyboard", async ({ path, name }) => {
    const user = userEvent.setup();
    let resize: () => void;
    const observed = new Set<Element>();
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(measure: () => void) {
          resize = measure;
        }
        observe(node: Element) {
          observed.add(node);
        }
        disconnect() {
          observed.clear();
        }
      }
    );
    const { unmount } = render(
      <>
        <DiffCard path={path} lines={[{ id: "a0", kind: "add", text: "value".repeat(100) }]} />
        <button type="button">Next</button>
      </>
    );
    const region = screen.getByRole("region", { name });
    const next = screen.getByRole("button", { name: "Next" });
    expect(observed.has(region)).toBe(true);
    expect(observed.has(region.firstElementChild!)).toBe(true);
    await user.tab();
    expect(next).toHaveFocus();

    // jsdom has no layout. Model a narrow viewport, then a tall streamed change.
    let width = 100;
    let height = 20;
    Object.defineProperties(region, {
      clientWidth: { value: 80 },
      clientHeight: { value: 40 },
      scrollWidth: { get: () => width },
      scrollHeight: { get: () => height },
    });
    act(() => resize());
    await user.tab({ shift: true });
    expect(region).toHaveFocus();
    width = 80;
    height = 120;
    act(() => resize());
    await user.tab();
    await user.tab({ shift: true });
    expect(region).toHaveFocus();
    height = 40;
    act(() => resize());
    expect(region).not.toHaveAttribute("tabindex");
    unmount();
    expect(observed.size).toBe(0);
  });

  it("Should omit the header when neither a path nor a stat is given", () => {
    const { container } = render(<DiffCard lines={[{ id: "a0", kind: "add", text: "x" }]} />);
    expect(container.querySelector('[data-slot="diff-card-header"]')).toBeNull();
  });
});
