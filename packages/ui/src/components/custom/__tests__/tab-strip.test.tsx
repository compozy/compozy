import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { describe, expect, it, onTestFinished, vi } from "vitest";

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
    const strip = (ids: readonly string[]) => (
      <TabStrip label="Pages" stops={ids.map(value => ({ value }))} activeStop="Beta">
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
    const { rerender } = render(strip([]));
    expect(scroll).not.toHaveBeenCalled();
    rerender(strip(["Alpha", "Beta"]));
    expect(scroll.mock.contexts).toEqual([tab("Beta")]);
    // Another tab does not take the strip back from where the operator scrolled it.
    rerender(strip(["Alpha", "Beta", "Gamma"]));
    expect(scroll).toHaveBeenCalledOnce();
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
