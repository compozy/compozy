import { useState } from "react";
import { browserTabLayout, type BrowserPageTab } from "../lib/browser-tab-groups";
import type { BrowserTabsFixture } from "./browser-tabs";

/** How long the daemon takes to refuse a close. */
const REFUSAL_MS = 600;

/** The tabs of a fixture as a Browser that answers at once, for prototypes and stories. */
export function usePreviewTabs(fixture: BrowserTabsFixture) {
  const [tabs, setTabs] = useState(fixture.tabs);
  const [closed, setClosed] = useState(fixture.closed ?? []);
  const [activeId, setActiveId] = useState(fixture.activeId);
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set(fixture.collapsed));

  const patch = (id: string, fields: Partial<BrowserPageTab>) =>
    setTabs(current => current.map(tab => (tab.id === id ? { ...tab, ...fields } : tab)));
  const close = (ids: string[]) => {
    const { order } = browserTabLayout(tabs);
    const stays = order.filter(tab => !ids.includes(tab.id));
    const at = order.findIndex(tab => tab.id === activeId);
    if (activeId && ids.includes(activeId))
      setActiveId((order.slice(at).find(tab => stays.includes(tab)) ?? stays.at(-1))?.id);
    const gone = tabs.filter(tab => ids.includes(tab.id));
    const stuck = gone.filter(tab => fixture.stuck?.includes(tab.id));
    setTabs(tabs.filter(tab => !ids.includes(tab.id)));
    setClosed([...gone.filter(tab => !stuck.includes(tab)), ...closed]);
    if (stuck.length > 0) setTimeout(() => setTabs(now => [...now, ...stuck]), REFUSAL_MS);
  };
  const move = (id: string, afterId: string) => {
    const { order } = browserTabLayout(tabs);
    const moved = order.find(tab => tab.id === id);
    if (!moved) return;
    const rest = order.filter(tab => tab.id !== id);
    const at = afterId
      ? rest.findIndex(tab => tab.id === afterId) + 1
      : rest.findIndex(tab => tab.group.key === moved.group.key && tab.pinned === moved.pinned);
    setTabs(rest.toSpliced(at, 0, moved).map((tab, position) => ({ ...tab, position })));
  };
  const select = (id: string) => {
    setActiveId(id);
    patch(id, { asleep: false, unseen: false });
  };
  const reopen = (id: string) => {
    setTabs([...tabs, ...closed.filter(tab => tab.id === id)]);
    setClosed(closed.filter(tab => tab.id !== id));
    setActiveId(id);
  };
  const toggleGroup = (key: string) => {
    const next = new Set(collapsed);
    if (!next.delete(key)) next.add(key);
    setCollapsed(next);
  };
  return {
    tabs,
    closed,
    activeId,
    collapsed,
    select,
    showStart: () => setActiveId(undefined),
    close,
    move,
    reopen,
    toggleGroup,
    mute: (id: string, muted: boolean) => patch(id, { sound: muted ? "muted" : "playing" }),
  };
}
