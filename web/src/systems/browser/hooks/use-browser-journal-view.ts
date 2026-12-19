import { useEffect, useState } from "react";
import { journalRows, type JournalItem } from "../components/browser-journal-rows";
export function useJournalSelection(items: JournalItem[]) {
  const [selected, setSelected] = useState<string>();
  const [width, setWidth] = useState(420);
  const index = items.findIndex(i => i.entry.id === selected);
  const item = items[index];
  useEffect(() => {
    if (!item) return;
    function move(event: KeyboardEvent) {
      if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
      if (
        event.target instanceof HTMLElement &&
        event.target.closest("input,textarea,[contenteditable=true]")
      )
        return;
      const next = items[index + (event.key === "ArrowDown" ? 1 : -1)];
      if (!next) return;
      event.preventDefault();
      setSelected(next.entry.id);
    }
    document.addEventListener("keydown", move);
    return () => document.removeEventListener("keydown", move);
  }, [index, item, items]);
  return { item, setSelected, width, setWidth };
}
export function useJournalRows(items: JournalItem[]) {
  const [expanded, setExpanded] = useState<ReadonlySet<string>>(() => new Set());
  const [anchor, setAnchor] = useState<string>();
  const offset = anchor
    ? Math.max(
        0,
        items.findIndex(item => item.entry.id === anchor)
      )
    : 0;
  const rows = journalRows(offset ? items.slice(offset) : items, expanded);
  function toggle(id: string) {
    setExpanded(prev => {
      const next = new Set(prev);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }
  return { rows, toggle, offset, setAnchor };
}
