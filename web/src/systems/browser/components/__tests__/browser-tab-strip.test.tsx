import { act, fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ContextMenuContent, ContextMenuItem } from "@compozy/ui";
import {
  browserPageTab,
  browserTabLayout,
  type BrowserPageTab,
} from "../../lib/browser-tab-groups";
import { browserLandingTab } from "../../lib/browser-tab-order";
import { browserPages, browserTabsFixture } from "../../mocks/browser-tabs";
import { browserTabFixture } from "../../mocks/browser-wire-fixtures";
import { BrowserAllTabs } from "../browser-all-tabs";
import { BrowserTabStrip, type BrowserTabStripProps } from "../browser-tab-strip";

afterEach(() => {
  vi.restoreAllMocks();
});

function strip(state: string, overrides: Partial<BrowserTabStripProps> = {}) {
  const { tabs, activeId, collapsed, readOnly } = browserTabsFixture(state);
  const props: BrowserTabStripProps = {
    tabs,
    activeId,
    collapsed: new Set(collapsed),
    readOnly,
    onSelect: vi.fn(),
    onClose: vi.fn(),
    onMute: vi.fn(),
    onMove: vi.fn(),
    onToggleGroup: vi.fn(),
    onNewTab: vi.fn(),
    onFocusAddress: vi.fn(),
    ...overrides,
  };
  const view = render(<BrowserTabStrip {...props} />);
  return {
    props,
    update: (next: Partial<BrowserTabStripProps>) =>
      view.rerender(<BrowserTabStrip {...props} {...next} />),
  };
}
const titles = () => screen.getAllByRole("tab").map(tab => tab.textContent);

describe("browserTabLayout", () => {
  const place = (
    id: string,
    group: Partial<BrowserPageTab["group"]>,
    position: number,
    pinned = false
  ): BrowserPageTab => ({
    ...browserPages.mine,
    id,
    position,
    pinned,
    group: { key: "operator", label: "", color: 0, order: 0, ...group },
  });
  const reviewer = { key: "agent:a", label: "Reviewer", color: 4, order: 1 };
  const deleted = { key: "agent:b", label: "", color: 8, order: 2 };

  it("orders by pin, group, position and id, with the operator's group first", () => {
    const layout = browserTabLayout(
      [
        place("late", deleted, 0),
        place("second", reviewer, 2),
        place("tie-b", reviewer, 1),
        place("tie-a", reviewer, 1),
        place("own", {}, 9),
        place("pin-agent", reviewer, 7, true),
        place("pin-own", {}, 8, true),
      ],
      "en"
    );
    expect(layout.order.map(tab => tab.id)).toEqual([
      "pin-own",
      "pin-agent",
      "own",
      "tie-a",
      "tie-b",
      "second",
      "late",
    ]);
    expect(layout.strip.map(({ label, color }) => ({ label, color }))).toEqual([
      { label: "", color: undefined },
      { label: "Reviewer", color: 4 },
      { label: "Deleted session", color: 8 },
    ]);
    expect(layout.lists.map(section => section.tabs.map(tab => tab.id))).toEqual([
      ["pin-own", "own"],
      ["pin-agent", "tie-a", "tie-b", "second"],
      ["late"],
    ]);
  });

  it("opens a Browser on the page that needs the operator, before the page seen last", () => {
    const dialog = { type: "alert", message: "Saved", default_prompt: "" };
    const { control } = browserTabFixture();
    const seen = browserTabFixture({ tab_id: "seen", pending_dialog: dialog });
    const waits = browserTabFixture({
      tab_id: "waits",
      control: { ...control, owner: "agent:review" },
      pending_dialog: dialog,
    });
    expect(browserLandingTab([seen, waits], "seen")?.tab_id).toBe("waits");
    expect(browserLandingTab([seen], "seen")?.tab_id).toBe("seen");
  });

  it("keeps two groups with the same name apart", () => {
    const twin = { ...reviewer, key: "agent:c", color: 5, order: 3 };
    const { strip: groups } = browserTabLayout([place("a", reviewer, 0), place("b", twin, 0)]);
    expect(groups.map(group => group.key)).toEqual(["agent:a", "agent:c"]);
  });
});

describe("Browser tab strip", () => {
  it("names the groups, the tabs and their states", () => {
    strip("marks");
    expect(screen.getByRole("tablist", { name: "Browser tabs" })).toBeInTheDocument();
    const group = screen.getByRole("group", { name: "Checkout reviewer, 2 tabs" });
    expect(within(group).getAllByRole("tab")).toHaveLength(2);
    expect(
      screen.getByRole("tab", {
        name: "Style the Payment Element · Stripe Docs, Opened by Checkout reviewer, In use",
      })
    ).toBeVisible();
    expect(screen.getByRole("tab", { name: /^Order confirmed.*Asleep$/ })).toBeVisible();
    expect(screen.getByRole("tab", { name: /^Payment form.*Not viewed yet$/ })).toBeVisible();
    expect(screen.getByRole("tab", { name: /^Contrast.*Loading page$/ })).toBeVisible();
    expect(screen.getByRole("tab", { name: "Checkout · Northstar" })).toHaveAttribute(
      "aria-selected",
      "true"
    );
    expect(screen.queryByRole("group", { name: /Your tabs/ })).toBeNull();
  });

  it("collapses a group to its count and strongest mark, and keeps the tab stop on it", async () => {
    const { props } = strip("collapsed-attention", { activeId: "stripe" });
    const name = screen.getByRole("button", {
      name: "Checkout reviewer, 3 tabs, Needs you to sign in",
    });
    expect(name).toHaveAttribute("aria-expanded", "false");
    expect(name).toHaveAttribute("tabindex", "0");
    expect(screen.queryByRole("tab", { name: /^Order confirmed/ })).toBeNull();
    await userEvent.click(name);
    expect(props.onToggleGroup).toHaveBeenCalledExactlyOnceWith("agent:checkout");
  });

  it("tells what an agent's page needs and leaves out the operator's own dialogs", () => {
    const { control } = browserTabFixture();
    const agent = { ...control, owner: "agent:review" };
    const dialog = { type: "confirm", message: "Send?", default_prompt: "" };
    const chooser = { chooser_id: "fc_one", accept: [], multiple: false };
    const pages: Record<string, Parameters<typeof browserTabFixture>[0]> = {
      "driven, dialog": { control: agent, pending_dialog: dialog },
      "driven, file": { control: agent, pending_file_choosers: [chooser] },
      "driven, sign-in": { control: { ...agent, login_req_id: "one" }, pending_dialog: dialog },
      "opened by an agent": {
        origin: { creator_kind: "agent", background: true },
        pending_dialog: dialog,
      },
      "taken by the operator": {
        control: { ...control, owner: "human:operator" },
        origin: { creator_kind: "agent", background: true },
        pending_dialog: dialog,
      },
      "operator's own": { pending_dialog: dialog, pending_file_choosers: [chooser] },
      "driven, nothing waits": { control: agent },
    };
    const tabs = Object.entries(pages).map(([title, fields], position) =>
      browserPageTab(browserTabFixture({ tab_id: "brw_" + position, title, position, ...fields }))
    );
    strip("one", { tabs, activeId: undefined });
    expect(screen.getAllByRole("tab").map(tab => tab.getAttribute("aria-label"))).toEqual([
      "driven, dialog, Needs you to answer a dialog",
      "driven, file, Needs you to choose a file",
      "driven, sign-in, Needs you to sign in",
      "opened by an agent, Needs you to answer a dialog",
      "taken by the operator",
      "operator's own",
      "driven, nothing waits",
    ]);
  });

  it("mutes and closes without a selection", async () => {
    const user = userEvent.setup();
    const { props } = strip("marks");
    await user.click(screen.getByRole("button", { name: "Mute tab" }));
    expect(props.onMute).toHaveBeenCalledExactlyOnceWith("tour", true);
    await user.click(screen.getByRole("button", { name: "Unmute tab" }));
    expect(props.onMute).toHaveBeenLastCalledWith("radio", false);
    act(() => screen.getByRole("tab", { name: /^Shipping zones/ }).focus());
    await user.keyboard("{Delete}");
    expect(props.onClose).toHaveBeenCalledExactlyOnceWith(["maps"]);
    expect(props.onSelect).not.toHaveBeenCalled();
  });

  it("marks the sound of a page, keeps its mute state in sleep, and shows nothing without a report", () => {
    const sound = { audible: { audible: true }, silent: {}, asleep: { muted: true } } as const;
    const tabs = Object.entries(sound).map(([name, fields]) =>
      browserPageTab(
        browserTabFixture({
          tab_id: "brw_" + name,
          title: name,
          state: name === "asleep" ? "dormant" : "ready",
          ...fields,
        })
      )
    );
    const { update } = strip("one", { tabs, activeId: undefined });
    const names = () =>
      screen.getAllByRole("tab").map(tab => tab.getAttribute("aria-label")?.split(", "));
    expect(names()).toEqual([
      ["asleep", "Asleep", "Muted"],
      ["audible", "Playing sound"],
      ["silent"],
    ]);
    expect(screen.getAllByRole("button", { name: /^(Mute|Unmute) tab$/ })).toHaveLength(2);
    update({ tabs: tabs.map(tab => ({ ...tab, asleep: false })), activeId: undefined });
    expect(names()[0]).toEqual(["asleep", "Muted"]);
  });

  it("moves focus to the address field after the last tab, and shows a returned tab again", () => {
    const { props, update } = strip("one");
    act(() => screen.getByRole("tab").focus());
    update({ tabs: [], activeId: undefined });
    expect(props.onFocusAddress).toHaveBeenCalledOnce();
    update({});
    expect(titles()).toEqual(["Checkout · Northstar"]);
    expect(document.body).toHaveFocus();
  });

  it("opens the menu slot of a tab with Shift+F10", async () => {
    const user = userEvent.setup();
    strip("groups", {
      tabMenu: tab => (
        <ContextMenuContent>
          <ContextMenuItem>{"Duplicate " + tab.id}</ContextMenuItem>
        </ContextMenuContent>
      ),
    });
    act(() => screen.getByRole("tab", { name: "Checkout · Northstar" }).focus());
    await user.keyboard("{Shift>}{F10}{/Shift}");
    expect(await screen.findByRole("menuitem", { name: "Duplicate mine" })).toBeVisible();
  });

  it("only selects and collapses in a read-only view", async () => {
    const user = userEvent.setup();
    const { props } = strip("marks", { readOnly: true });
    expect(screen.queryByRole("button", { name: /Close|Mute|Unmute|New tab/ })).toBeNull();
    await user.click(screen.getByRole("tab", { name: /^Payment form/ }));
    await user.keyboard("{Delete}");
    expect(props.onSelect).toHaveBeenCalledExactlyOnceWith("story");
    expect(props.onClose).not.toHaveBeenCalled();
  });

  describe("drag", () => {
    /** Gives each tab a 100 px box in the order that shows. */
    function layOut() {
      vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (
        this: HTMLElement
      ) {
        const boxes = [...document.querySelectorAll("[data-tab-id]")];
        const left = boxes.indexOf(this) * 100;
        return { left, right: left + 100, top: 0, bottom: 28, width: 100, height: 28 } as DOMRect;
      });
    }
    const drag = (tab: HTMLElement, from: number, to: number) => {
      fireEvent.pointerDown(tab, { button: 0, buttons: 1, clientX: from });
      fireEvent.pointerMove(tab, { buttons: 1, clientX: to });
    };
    const confirm = () => screen.getByRole("tab", { name: /^Order confirmed/ });

    it("stays in its group and sends the tab before the new place", async () => {
      layOut();
      let settle = () => {};
      const onMove = vi.fn(() => new Promise<void>(resolve => (settle = resolve)));
      strip("groups", { onMove });
      expect(titles().slice(2, 4)).toEqual([
        "Style the Payment Element · Stripe Docs",
        "Order confirmed · Northstar",
      ]);
      drag(confirm(), 350, 10);
      expect(titles().slice(1, 4)).toEqual([
        "Payment form · Storybook",
        "Order confirmed · Northstar",
        "Style the Payment Element · Stripe Docs",
      ]);
      fireEvent.pointerUp(confirm(), { clientX: 10 });
      expect(onMove).toHaveBeenCalledExactlyOnceWith("confirm", "");
      expect(titles()[2]).toBe("Order confirmed · Northstar");
      await act(async () => settle());
      expect(titles()[2]).toBe("Style the Payment Element · Stripe Docs");
    });

    it("returns the tab after a refused move and after Escape", async () => {
      layOut();
      const onMove = vi.fn(async () => {
        throw new Error("closed");
      });
      strip("groups", { onMove });
      const before = titles();
      drag(confirm(), 350, 210);
      expect(titles()).not.toEqual(before);
      fireEvent.keyDown(window, { key: "Escape" });
      fireEvent.pointerUp(confirm());
      expect(titles()).toEqual(before);
      expect(onMove).not.toHaveBeenCalled();
      drag(confirm(), 350, 210);
      await act(async () => fireEvent.pointerUp(confirm()));
      expect(onMove).toHaveBeenCalledOnce();
      expect(titles()).toEqual(before);
    });
  });
});

describe("All tabs", () => {
  it("finds tabs by title, address or group and reopens a closed one", async () => {
    const user = userEvent.setup();
    const { tabs, activeId, closed } = browserTabsFixture("list");
    const actions = { onSelect: vi.fn(), onClose: vi.fn(), onReopen: vi.fn() };
    render(<BrowserAllTabs {...actions} tabs={tabs} closed={closed} activeId={activeId} />);
    const open = () => user.click(screen.getByRole("button", { name: "All tabs" }));
    await open();
    const search = await screen.findByRole("searchbox", { name: "Search tabs" });
    await user.type(search, "checkout reviewer");
    const group = screen.getByRole("region", { name: "Checkout reviewer" });
    expect(within(group).getByText("Order confirmed · Northstar")).toBeVisible();
    expect(screen.queryByRole("region", { name: "Your tabs" })).toBeNull();
    await user.click(screen.getByRole("button", { name: "Close Order confirmed · Northstar" }));
    expect(actions.onClose).toHaveBeenCalledExactlyOnceWith(["confirm"]);
    expect(search).toHaveFocus();
    await user.clear(search);
    await user.type(search, "nothing");
    expect(screen.getByText("No tab matches “nothing”.")).toBeVisible();
    await user.clear(search);
    const recent = screen.getByRole("region", { name: "Recently closed" });
    await user.click(within(recent).getByRole("button", { name: /Shipping zones/ }));
    expect(actions.onReopen).toHaveBeenCalledExactlyOnceWith("maps");
  });
});
