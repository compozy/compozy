import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createRef } from "react";
import { describe, expect, it, vi } from "vitest";

import { DiffViewer, type DiffViewerHandle, type DiffViewerItem } from "../diff-viewer";
import { parseItemPatch } from "../diff-viewer-items";

function patchFor(path: string, added: string, line = 1): string {
  return [
    `diff --git a/${path} b/${path}`,
    "index 1111111..2222222 100644",
    `--- a/${path}`,
    `+++ b/${path}`,
    `@@ -${line},2 +${line},3 @@`,
    " package main",
    `+${added}`,
    " func main() {}",
    "",
  ].join("\n");
}

const items: DiffViewerItem[] = [
  { id: "a.go", version: "r1", path: "a.go" },
  { id: "logo.png", version: "r1", path: "logo.png", loadable: false },
];

function header(item: DiffViewerItem, state: { status: string }) {
  return (
    <div data-testid={`header-${item.id}`}>
      {item.path} · {state.status}
    </div>
  );
}

describe("DiffViewer", () => {
  it("Should load patches for rendered files and never fetch unloadable ones", async () => {
    const loadPatch = vi.fn(async (item: DiffViewerItem) => patchFor(item.path, "var x = 1"));
    const onVisible = vi.fn();
    render(
      <DiffViewer
        items={items}
        loadPatch={loadPatch}
        fileHeader={header}
        onVisibleItemsChange={onVisible}
      />
    );

    await waitFor(() => expect(screen.getByTestId("header-a.go")).toHaveTextContent("ready"));
    expect(loadPatch).toHaveBeenCalledTimes(1);
    expect(loadPatch).toHaveBeenCalledWith(items[0]);
    expect(screen.getByTestId("header-logo.png")).toHaveTextContent("unavailable");
    expect(onVisible).toHaveBeenCalledWith(["a.go", "logo.png"]);
  });

  // Invariant: the keyboard reaches the scroller, so the arrow and Page keys scroll the diff.
  it("Should make the scrolling list a named tab stop", async () => {
    render(
      <DiffViewer
        aria-label="File changes"
        items={items}
        loadPatch={async item => patchFor(item.path, "var x = 1")}
        fileHeader={header}
      />
    );
    await waitFor(() => expect(screen.getByTestId("header-a.go")).toHaveTextContent("ready"));
    await userEvent.tab();
    const list = screen.getByRole("group", { name: "File changes" });
    expect(list).toHaveFocus();
    expect(list).toContainElement(screen.getByTestId("header-a.go"));
  });

  it("Should refetch when an item's version changes and mark failed loads", async () => {
    const loadPatch = vi
      .fn<(item: DiffViewerItem) => Promise<string | null>>()
      .mockImplementation(async item => patchFor(item.path, `var v = "${String(item.version)}"`));
    const { rerender } = render(
      <DiffViewer items={[items[0]!]} loadPatch={loadPatch} fileHeader={header} />
    );
    await waitFor(() => expect(screen.getByTestId("header-a.go")).toHaveTextContent("ready"));

    loadPatch.mockRejectedValueOnce(new Error("changes_stale"));
    rerender(
      <DiffViewer
        items={[{ ...items[0]!, version: "r2" }]}
        loadPatch={loadPatch}
        fileHeader={header}
      />
    );
    await waitFor(() => expect(screen.getByTestId("header-a.go")).toHaveTextContent("error"));
    expect(loadPatch).toHaveBeenCalledTimes(2);
  });

  // Invariant: the reader keeps the lines of a file until something replaces them. A newer version
  // that loads, or that fails, does not empty the body.
  it("Should keep the last diff while a newer version loads and when it fails", async () => {
    type Load = { resolve: (patch: string | null) => void; reject: (cause: Error) => void };
    const loads = new Map<string, Load>();
    const loadPatch = (item: DiffViewerItem) =>
      new Promise<string | null>((resolve, reject) => {
        loads.set(String(item.version), { resolve, reject });
      });
    const view = (version: string) => (
      <DiffViewer
        items={[{ ...items[0]!, version }]}
        loadPatch={loadPatch}
        loadContents={async () => ({ oldText: "", newText: "" })}
        fileHeader={header}
      />
    );
    const requested = async (version: string) => {
      await waitFor(() => expect(loads.has(version)).toBe(true));
      return loads.get(version)!;
    };
    const status = () => screen.getByTestId("header-a.go").textContent;
    const root = () => screen.getByTestId("header-a.go").closest("diffs-container")?.shadowRoot;
    const shows = (line: string) => root()?.textContent?.includes(line) ?? false;
    const expandControls = () => root()?.querySelectorAll("[data-expand-button]").length ?? -1;

    const { rerender } = render(view("r1"));
    (await requested("r1")).resolve(patchFor("a.go", "var first = 1", 10));
    await waitFor(() => expect(shows("var first = 1")).toBe(true));
    await waitFor(() => expect(expandControls()).toBeGreaterThan(0));

    rerender(view("r2"));
    const second = await requested("r2");
    expect(status()).toContain("pending");
    expect(shows("var first = 1")).toBe(true);
    second.resolve(patchFor("a.go", "var second = 2", 10));
    await waitFor(() => expect(shows("var second = 2")).toBe(true));
    expect(shows("var first = 1")).toBe(false);
    expect(status()).toContain("ready");

    rerender(view("r3"));
    (await requested("r3")).reject(new Error("changes_stale"));
    await waitFor(() => expect(status()).toContain("error"));
    // The file moved on, so the context around these lines is not theirs to expand.
    await waitFor(() => expect(expandControls()).toBe(0));
    expect(shows("var second = 2")).toBe(true);

    rerender(view("r4"));
    (await requested("r4")).resolve(null);
    await waitFor(() => expect(status()).toContain("unavailable"));
    await waitFor(() => expect(shows("var second = 2")).toBe(false));
  });

  // Invariant: a second load of the version on screen leaves its context expandable. CodeView
  // holds the first file object and asks for contents by reference.
  it("Should still expand context after a reload of the same version", async () => {
    const ref = createRef<DiffViewerHandle>();
    const loadPatch = vi.fn(async () => patchFor("a.go", "var x = 1", 10));
    const above = "// above\n".repeat(9);
    const loadContents = vi.fn(async () => ({
      oldText: `${above}package main\nfunc main() {}\n`,
      newText: `${above}package main\nvar x = 1\nfunc main() {}\n`,
    }));
    render(
      <DiffViewer
        ref={ref}
        items={[items[0]!]}
        loadPatch={loadPatch}
        loadContents={loadContents}
        fileHeader={header}
      />
    );
    const expandControl = () =>
      screen
        .getByTestId("header-a.go")
        .closest("diffs-container")
        ?.shadowRoot?.querySelector<HTMLElement>("[data-expand-button]");
    await waitFor(() => expect(expandControl()).toBeTruthy());

    act(() => ref.current?.reloadItem("a.go"));
    await waitFor(() => expect(loadPatch).toHaveBeenCalledTimes(2));
    await waitFor(() => expect(screen.getByTestId("header-a.go")).toHaveTextContent("ready"));
    fireEvent.click(expandControl()!);
    await waitFor(() => expect(loadContents).toHaveBeenCalledWith(items[0]));
  });

  // US-007.EC-5. Invariant: an item marked non-expandable keeps its hunks but loses the
  // expand control, and never asks for contents.
  it("Should hide the expand control for a non-expandable item", async () => {
    const contextPatch = (path: string) =>
      [
        `diff --git a/${path} b/${path}`,
        "index 1111111..2222222 100644",
        `--- a/${path}`,
        `+++ b/${path}`,
        "@@ -10,3 +10,4 @@",
        " a",
        "+b",
        " c",
        " d",
        "",
      ].join("\n");
    const loadContents = vi.fn(async () => ({ oldText: "a\n", newText: "a\nb\n" }));
    const expandControls = (id: string) => {
      const header = screen.getByTestId(`header-${id}`);
      const host = header.closest("diffs-container");
      return host?.shadowRoot?.querySelectorAll("[data-expand-button]").length ?? -1;
    };
    const item: DiffViewerItem = { id: "big.go", version: "r1", path: "big.go" };
    const view = (next: DiffViewerItem) => (
      <DiffViewer
        items={[next]}
        loadPatch={async current => contextPatch(current.path)}
        loadContents={loadContents}
        fileHeader={header}
      />
    );
    const { rerender } = render(view(item));
    await waitFor(() => expect(expandControls("big.go")).toBeGreaterThan(0));

    rerender(view({ ...item, expandable: false }));
    await waitFor(() => expect(expandControls("big.go")).toBe(0));
    expect(screen.getByTestId("header-big.go")).toHaveTextContent("ready");
    expect(loadContents).not.toHaveBeenCalled();
  });

  it("Should key parsed patches by item version", () => {
    const fileDiff = parseItemPatch(items[0]!, patchFor("a.go", "var x = 1"));
    expect(fileDiff?.cacheKey).toBe("a.go:r1");
    expect(fileDiff?.hunks).toHaveLength(1);
    expect(parseItemPatch(items[0]!, "not a patch")).toBeNull();
  });
});
