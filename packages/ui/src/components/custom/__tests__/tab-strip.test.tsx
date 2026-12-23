import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, onTestFinished, vi } from "vitest";

import { tabStripTabId } from "../hooks/use-tab-strip";
import { TabStrip, TabStripGroup, TabStripGroupName, TabStripTab } from "../tab-strip";

interface HarnessProps {
  initial?: readonly string[];
  onEmptied?: () => void;
  onSelect?: (id: string) => void;
  onClose?: (id: string) => void;
  onContextMenu?: () => void;
}

/** Alpha and Beta are ungrouped. Gamma and Delta stand in the group "Docs". */
function Harness({
  initial = ["Alpha", "Beta", "Gamma", "Delta"],
  onEmptied,
  onSelect,
  onClose,
  onContextMenu,
}: HarnessProps) {
  const [ids, setIds] = useState(initial);
  const [folded, setFolded] = useState(false);
  const grouped: string[] = ids.filter(id => id === "Gamma" || id === "Delta");
  const own = ids.filter(id => !grouped.includes(id));
  const tab = (id: string) => (
    <TabStripTab
      key={id}
      value={id}
      title={id}
      label={id}
      icon={null}
      active={id === "Alpha"}
      onSelect={() => onSelect?.(id)}
      onClose={() => {
        onClose?.(id);
        setIds(ids.filter(other => other !== id));
      }}
      closeLabel={`Close ${id}`}
      onContextMenu={onContextMenu}
    />
  );
  return (
    <>
      <TabStrip
        label="Pages"
        stops={[
          ...own.map(value => ({ value })),
          ...(grouped.length > 0
            ? [{ value: "docs", group: folded ? ("folded" as const) : ("open" as const) }]
            : []),
          ...(folded ? [] : grouped.map(value => ({ value }))),
        ]}
        activeStop="Alpha"
        onEmptied={onEmptied}
      >
        {own.map(tab)}
        {grouped.length > 0 ? (
          <TabStripGroup label="Docs" color={1}>
            <TabStripGroupName
              value="docs"
              name="Docs"
              label="Docs"
              folded={folded}
              count={grouped.length}
              onToggle={() => setFolded(!folded)}
            />
            {folded ? null : grouped.map(tab)}
          </TabStripGroup>
        ) : null}
      </TabStrip>
      <button type="button" onClick={() => setIds(ids.slice(1))}>
        Outside
      </button>
    </>
  );
}

const tab = (name: string) => screen.getByRole("tab", { name });

/** Ungrouped tabs. The active tab is Beta. */
function Row({ ids, panelId }: { ids: readonly string[]; panelId?: string }) {
  return (
    <TabStrip
      label="Pages"
      stops={ids.map(value => ({ value }))}
      activeStop="Beta"
      panelId={panelId}
    >
      {ids.map(id => (
        <TabStripTab
          key={id}
          value={id}
          title={id}
          label={id}
          icon={null}
          active={id === "Beta"}
          onSelect={() => {}}
          closeLabel={`Close ${id}`}
        />
      ))}
    </TabStrip>
  );
}

/** Renders `Row` with a layout: each tab is 100 px wide, and the strip hides what does not fit. */
function renderRow(ids: readonly string[], initialWidth: number) {
  const resized: (() => void)[] = [];
  class Observer {
    constructor(callback: () => void) {
      resized.push(callback);
    }
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  vi.stubGlobal("ResizeObserver", Observer);
  const { container, rerender } = render(<Row ids={ids} />);
  const list = container.querySelector<HTMLElement>('[data-slot="tab-strip-list"]')!;
  const items = () => [...list.querySelectorAll("[data-tab-strip-item]")];
  let width = initialWidth;
  let position = 0;
  const scrolled = () => {
    position = Math.max(0, Math.min(position, items().length * 100 - width));
    return position;
  };
  Object.defineProperties(list, {
    clientWidth: { get: () => width },
    scrollWidth: { get: () => Math.max(items().length * 100, width) },
    scrollLeft: { get: scrolled },
    scrollBy: {
      value: ({ left }: ScrollToOptions) => {
        position += left ?? 0;
      },
    },
  });
  const box = vi.spyOn(Element.prototype, "getBoundingClientRect");
  box.mockImplementation(function (this: Element) {
    const left = this === list ? 0 : items().indexOf(this) * 100 - scrolled();
    return { left, right: left + (this === list ? width : 100) } as DOMRect;
  });
  onTestFinished(() => {
    box.mockRestore();
    vi.unstubAllGlobals();
  });
  return {
    list,
    show: (next: readonly string[]) => rerender(<Row ids={next} />),
    scrollTo: (value: number) => {
      position = value;
      fireEvent.scroll(list);
    },
    resize: (value: number) => {
      width = value;
      for (const callback of resized) callback();
    },
  };
}

describe("TabStrip", () => {
  it("Should keep one tab stop on the active tab and move focus without a selection", async () => {
    const user = userEvent.setup();
    const onSelect = vi.fn();
    render(<Harness onSelect={onSelect} />);

    await user.tab();
    expect(tab("Alpha")).toHaveFocus();
    await user.keyboard("{ArrowRight}{ArrowRight}");
    const name = screen.getByRole("button", { name: "Docs" });
    expect(name).toHaveFocus();
    expect(name).toHaveAttribute("tabindex", "0");
    expect(tab("Alpha")).toHaveAttribute("tabindex", "-1");
    await user.keyboard("{End}");
    expect(tab("Delta")).toHaveFocus();
    await user.keyboard("{ArrowRight}");
    expect(tab("Alpha")).toHaveFocus();
    await user.keyboard("{ArrowLeft}");
    expect(tab("Delta")).toHaveFocus();
    await user.keyboard("{Home}{Alt>}{ArrowRight}{/Alt}");
    expect(tab("Alpha")).toHaveFocus();
    expect(onSelect).not.toHaveBeenCalled();

    await user.keyboard("{ArrowRight}{Enter}");
    expect(onSelect).toHaveBeenCalledExactlyOnceWith("Beta");
    await user.tab();
    expect(tab("Alpha")).toHaveAttribute("tabindex", "0");
  });

  it("Should bring the active tab into view when it joins the strip after its name", () => {
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
    onTestFinished(() => scroll.mockRestore());
    const { rerender } = render(<Row ids={[]} />);
    expect(scroll).not.toHaveBeenCalled();
    rerender(<Row ids={["Alpha", "Beta"]} />);
    expect(scroll.mock.contexts).toEqual([tab("Beta").closest("[data-tab-strip-item]")]);
    // Another tab does not take the strip back from where the operator scrolled it.
    rerender(<Row ids={["Alpha", "Beta", "Gamma"]} />);
    expect(scroll).toHaveBeenCalledOnce();
  });

  it("Should keep the active tab in view when other tabs or the width change", () => {
    const { list, show, resize } = renderRow(["Alpha", "Beta"], 200);
    const holder = document.activeElement;

    // Beta fills the second half. A tab before it puts it past the right edge.
    show(["New", "Alpha", "Beta"]);
    expect(list.scrollLeft).toBe(100);
    show(["New", "Alpha", "Beta", "Gamma"]);
    expect(list.scrollLeft).toBe(100);
    resize(150);
    expect(list.scrollLeft).toBe(150);
    expect(document.activeElement).toBe(holder);
  });

  it("Should not move during a press, and stay where the operator scrolled it", () => {
    const { list, show, scrollTo, resize } = renderRow(["Alpha", "Beta", "Gamma", "Delta"], 200);

    fireEvent.pointerDown(tab("Beta"));
    show(["New", "Alpha", "Beta", "Gamma", "Delta"]);
    resize(190);
    expect(list.scrollLeft).toBe(0);
    fireEvent.pointerUp(tab("Beta"));
    expect(list.scrollLeft).toBe(110);

    scrollTo(0);
    show(["New", "Other", "Alpha", "Beta", "Gamma", "Delta"]);
    resize(150);
    expect(list.scrollLeft).toBe(0);
  });

  it("Should give focus to the next tab, then the previous one, then the host", async () => {
    const user = userEvent.setup();
    const onEmptied = vi.fn();
    render(<Harness onEmptied={onEmptied} />);

    await user.tab();
    await user.keyboard("{ArrowRight}{Delete}");
    expect(tab("Gamma")).toHaveFocus();
    await user.keyboard("{End}{Delete}");
    expect(tab("Gamma")).toHaveFocus();
    await user.keyboard("{Delete}");
    expect(tab("Alpha")).toHaveFocus();
    expect(onEmptied).not.toHaveBeenCalled();
    await user.keyboard("{Delete}");
    expect(onEmptied).toHaveBeenCalledOnce();
  });

  it("Should leave focus alone when a tab closes while focus is elsewhere", async () => {
    const user = userEvent.setup();
    const onEmptied = vi.fn();
    render(<Harness onEmptied={onEmptied} />);

    await user.tab();
    const outside = screen.getByRole("button", { name: "Outside" });
    await user.click(outside);
    expect(screen.queryByRole("tab", { name: "Alpha" })).toBeNull();
    expect(outside).toHaveFocus();
    expect(onEmptied).not.toHaveBeenCalled();
  });

  it("Should fold a group from its name", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    const name = screen.getByRole("button", { name: "Docs" });
    expect(name).toHaveAttribute("aria-expanded", "true");
    await user.click(name);
    expect(name).toHaveAttribute("aria-expanded", "false");
    expect(name).toHaveTextContent("2");
    expect(screen.queryByRole("tab", { name: "Gamma" })).toBeNull();
    await user.keyboard("{Enter}");
    expect(tab("Gamma")).toBeVisible();
  });

  it("Should own only the tabs that show, in strip order", async () => {
    const user = userEvent.setup();
    render(<Harness />);

    const owned = () =>
      (screen.getByRole("tablist", { name: "Pages" }).getAttribute("aria-owns") ?? "")
        .split(" ")
        .map(id => document.getElementById(id));
    expect(owned()).toEqual(["Alpha", "Beta", "Gamma", "Delta"].map(tab));
    expect(screen.getByRole("tablist")).toBeEmptyDOMElement();
    await user.click(screen.getByRole("button", { name: "Docs" }));
    expect(owned()).toEqual(["Alpha", "Beta"].map(tab));
  });

  it("Should show a preview, a missing page and what tells two titles apart", () => {
    render(
      <TabStrip label="Files" stops={[{ value: "a" }, { value: "b" }]} activeStop="a">
        <TabStripTab
          value="a"
          title="index.ts"
          detail="lib"
          label="index.ts, lib, preview"
          icon={null}
          preview
          active
          onSelect={() => {}}
        />
        <TabStripTab
          value="b"
          title="gone.ts"
          label="gone.ts, File not found"
          icon={null}
          missing
          onSelect={() => {}}
        />
      </TabStrip>
    );
    const preview = tab("index.ts, lib, preview");
    expect(preview).toHaveTextContent("index.tslib");
    expect(preview.querySelector(".italic")).toHaveTextContent("index.ts");
    expect(tab("gone.ts, File not found").querySelector(".line-through")).toHaveTextContent(
      "gone.ts"
    );
  });

  // Only the active page is mounted, so only its tab can point at the panel.
  it("Should tie the active tab to the host's panel, and name no panel without one", () => {
    const { rerender } = render(<Row ids={["Alpha", "Beta"]} />);
    expect(tab("Beta")).not.toHaveAttribute("aria-controls");
    rerender(<Row ids={["Alpha", "Beta"]} panelId="page" />);
    expect(tab("Beta")).toHaveAttribute("aria-controls", "page");
    expect(tab("Beta")).toHaveAttribute("id", tabStripTabId("page", "Beta"));
    expect(tab("Alpha")).not.toHaveAttribute("aria-controls");
    expect(screen.getByRole("tablist")).toHaveAttribute(
      "aria-owns",
      `${tab("Alpha").id} ${tab("Beta").id}`
    );
  });

  it("Should close with a middle-click and open the context menu with Shift+F10", async () => {
    const user = userEvent.setup();
    const onClose = vi.fn();
    const onContextMenu = vi.fn();
    render(<Harness onClose={onClose} onContextMenu={onContextMenu} />);

    fireEvent(tab("Beta"), new MouseEvent("auxclick", { bubbles: true, button: 1 }));
    expect(onClose).toHaveBeenCalledExactlyOnceWith("Beta");
    await user.tab();
    await user.keyboard("{Shift>}{F10}{/Shift}");
    expect(onContextMenu).toHaveBeenCalledOnce();
  });
});
