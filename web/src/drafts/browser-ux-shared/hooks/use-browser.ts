import { useEffect, useRef, useState } from "react";
import type { BrowserFixture, Page, PageGroup } from "../model";

const WAKE_MS = 900;

export interface ClosedPage {
  page: Page;
  index: number;
}

/** The pages the strip shows, in its order: pinned, the operator's, then one run for each group. */
export function stripOrder(pages: readonly Page[], groups: readonly PageGroup[]): Page[] {
  const own = pages.filter(page => !page.groupId);
  return [
    ...own.filter(page => page.pinned),
    ...own.filter(page => !page.pinned),
    ...groups.flatMap(group => pages.filter(page => page.groupId === group.id)),
  ];
}

function neighbour(order: readonly Page[], closing: ReadonlySet<string>, activeId: string): string {
  const at = order.findIndex(page => page.id === activeId);
  const next = order.slice(at + 1).find(page => !closing.has(page.id));
  const previous = order
    .slice(0, at)
    .filter(page => !closing.has(page.id))
    .at(-1);
  return (next ?? previous)?.id ?? "";
}

/** The Browser window's state in a draft. Close acts at once and Reopen brings the same page back. */
export function useBrowser(fixture: BrowserFixture, recentlyClosed: readonly Page[] = []) {
  const [pages, setPages] = useState<readonly Page[]>(fixture.pages);
  const [groups, setGroups] = useState<readonly PageGroup[]>(fixture.groups);
  const [activeId, setActiveId] = useState(fixture.activeId);
  const [closed, setClosed] = useState<readonly ClosedPage[]>(() =>
    recentlyClosed.map(page => ({ page, index: Number.MAX_SAFE_INTEGER }))
  );
  const timers = useRef<number[]>([]);
  const serial = useRef(0);

  useEffect(() => {
    const pending = timers.current;
    return () => pending.forEach(timer => window.clearTimeout(timer));
  }, []);

  const order = stripOrder(pages, groups);
  const patch = (id: string, fields: Partial<Page>) =>
    setPages(current => current.map(page => (page.id === id ? { ...page, ...fields } : page)));

  function select(id: string) {
    const page = pages.find(item => item.id === id);
    if (!page) return;
    setActiveId(id);
    if (!page.asleep) {
      patch(id, { unseen: false });
      return;
    }
    patch(id, { asleep: false, loading: true, unseen: false });
    timers.current.push(window.setTimeout(() => patch(id, { loading: false }), WAKE_MS));
  }

  function close(ids: readonly string[]) {
    const closing = new Set(ids);
    const gone = pages.flatMap((page, index) => (closing.has(page.id) ? [{ page, index }] : []));
    if (closing.has(activeId)) setActiveId(neighbour(order, closing, activeId));
    setPages(pages.filter(page => !closing.has(page.id)));
    setClosed([...gone.reverse(), ...closed]);
  }

  function reopen(id?: string) {
    const entry = id ? closed.find(item => item.page.id === id) : closed[0];
    if (!entry) return;
    const next = [...pages];
    next.splice(Math.min(entry.index, next.length), 0, { ...entry.page, acting: false });
    setPages(next);
    setClosed(closed.filter(item => item !== entry));
    setActiveId(entry.page.id);
  }

  function open(page?: Partial<Page>) {
    serial.current += 1;
    const id = `new-${serial.current}`;
    setPages([...pages, { title: "New tab", url: "", site: "start", ...page, id }]);
    setActiveId(id);
  }

  function toggleGroup(id: string, collapsed?: boolean) {
    setGroups(
      groups.map(group =>
        group.id === id ? { ...group, collapsed: collapsed ?? !group.collapsed } : group
      )
    );
  }

  /** Moves a page before another page of the same group; a drop on another group does nothing. */
  function move(id: string, beforeId: string | null) {
    const page = pages.find(item => item.id === id);
    const target = pages.find(item => item.id === beforeId);
    if (!page || id === beforeId || (target && target.groupId !== page.groupId)) return;
    const rest = pages.filter(item => item.id !== id);
    const at = target ? rest.indexOf(target) : rest.length;
    setPages([...rest.slice(0, at), page, ...rest.slice(at)]);
  }

  return {
    pages,
    groups,
    order,
    activeId,
    active: pages.find(page => page.id === activeId),
    closed,
    select,
    close,
    reopen,
    open,
    toggleGroup,
    move,
    patch,
  };
}

export type Browser = ReturnType<typeof useBrowser>;
