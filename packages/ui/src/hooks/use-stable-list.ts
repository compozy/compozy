"use client";

import { useState } from "react";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null;
}

function sameItem(first: unknown, second: unknown): boolean {
  if (Object.is(first, second)) return true;
  if (!isRecord(first) || !isRecord(second)) return false;
  const keys = Object.keys(first);
  return (
    keys.length === Object.keys(second).length &&
    keys.every(key => Object.hasOwn(second, key) && Object.is(first[key], second[key]))
  );
}

function keepSameItems<T>(
  kept: readonly T[] | undefined,
  next: readonly T[] | undefined
): readonly T[] | undefined {
  if (!kept || !next || kept === next) return next;
  const items = next.map((item, index) => {
    const old = kept[index];
    return old !== undefined && sameItem(old, item) ? old : item;
  });
  const same = items.length === kept.length && items.every((item, index) => item === kept[index]);
  return same ? kept : items;
}

/**
 * Gives a list that a parent builds again on each render the same identity while its items have the
 * same fields. An item that did not change keeps its identity too, so work on the list or on one item
 * runs only after a change.
 */
export function useStableList<T>(next: readonly T[]): readonly T[];
export function useStableList<T>(next: readonly T[] | undefined): readonly T[] | undefined;
export function useStableList<T>(next: readonly T[] | undefined): readonly T[] | undefined {
  const [kept, setKept] = useState(next);
  const stable = keepSameItems(kept, next);
  if (stable !== kept) setKept(stable);
  return stable;
}
