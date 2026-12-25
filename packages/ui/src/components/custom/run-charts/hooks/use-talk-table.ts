import { type KeyboardEvent, useRef, useState } from "react";

import { hasKeyModifier } from "../../../../lib/key-modifier";
import { pairsAt, sentCounts, type TalkData } from "../talk-model";
import type { TalkDirection, TalkNode } from "../talk-types";

export interface UseTalkTableOptions extends TalkData {
  nodes: readonly TalkNode[];
  selected: TalkDirection | null;
  onSelect?: (direction: TalkDirection | null) => void;
}

/** Row and column step of each arrow key. */
const STEP: Record<string, readonly [number, number]> = {
  ArrowUp: [-1, 0],
  ArrowDown: [1, 0],
  ArrowLeft: [0, -1],
  ArrowRight: [0, 1],
};

function cellKey(from: string, to: string): string {
  return `${from}|${to}`;
}

/**
 * Counts, selection and arrow keys of the talk table. The keys skip empty cells. Without a cell on the
 * same line, a key goes to the next or the previous cell in reading order, so it can reach each cell.
 */
export function useTalkTable({
  nodes,
  messages,
  pairs,
  now,
  selected,
  onSelect,
}: UseTalkTableOptions) {
  const [activeKey, setActiveKey] = useState<string | null>(null);
  const cells = useRef(new Map<string, HTMLElement>());

  const all = pairsAt({ messages, pairs, now });
  const sent = sentCounts(all);
  const talking = new Set(all.flatMap(pair => [pair.a, pair.b]));
  const people = nodes.filter(node => talking.has(node.id));
  const countOf = (from: string, to: string) => sent.get(cellKey(from, to)) ?? 0;
  const filled = people.flatMap(from =>
    people.flatMap(to => (countOf(from.id, to.id) > 0 ? [cellKey(from.id, to.id)] : []))
  );
  const selectedKey = selected ? cellKey(selected.from, selected.to) : null;

  const cellOnLine = (from: string, to: string, [down, right]: readonly [number, number]) => {
    let row = people.findIndex(node => node.id === from) + down;
    let column = people.findIndex(node => node.id === to) + right;
    while (people[row] && people[column]) {
      const key = cellKey(people[row]!.id, people[column]!.id);
      if (sent.has(key)) return key;
      row += down;
      column += right;
    }
    return undefined;
  };
  const handleKeyDown = (event: KeyboardEvent<HTMLElement>, from: string, to: string) => {
    if (hasKeyModifier(event)) return;
    if (event.key === "Escape" && selectedKey) {
      event.preventDefault();
      onSelect?.(null);
      return;
    }
    const step = STEP[event.key];
    if (!step) return;
    event.preventDefault();
    const next =
      cellOnLine(from, to, step) ?? filled[filled.indexOf(cellKey(from, to)) + step[0] + step[1]];
    if (next === undefined) return;
    setActiveKey(next);
    cells.current.get(next)?.focus();
  };
  const registerCell = (from: string, to: string) => (element: HTMLElement | null) => {
    const key = cellKey(from, to);
    if (element) cells.current.set(key, element);
    else cells.current.delete(key);
  };
  const select = (from: string, to: string) => {
    const key = cellKey(from, to);
    setActiveKey(key);
    onSelect?.(key === selectedKey ? null : { from, to });
  };

  // A replay can remove the cell of a key. The other direction of the selected pair is then nearest.
  const otherKey = selected ? cellKey(selected.to, selected.from) : null;
  const tabStop =
    [activeKey, selectedKey, otherKey].find(key => key !== null && filled.includes(key)) ??
    filled[0];
  return {
    people,
    most: Math.max(1, ...sent.values()),
    countOf,
    totalOf: (from: string) => people.reduce((sum, to) => sum + countOf(from, to.id), 0),
    isSelected: (from: string, to: string) => cellKey(from, to) === selectedKey,
    tabIndexFor: (from: string, to: string) => (cellKey(from, to) === tabStop ? 0 : -1),
    registerCell,
    select,
    handleKeyDown,
  };
}
