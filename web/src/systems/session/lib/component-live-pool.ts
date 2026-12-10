// The client's live-session slots for transcript components (`_spec.md` Business Rule 13).
// A live block holds a slot while it is visible and for 10 s after it leaves the viewport.
// At most 8 blocks hold slots: visible blocks rank above hidden ones, and inside each group
// the most recently visible block wins. A block opens its live session only while it holds a
// slot, so the least-recently-visible session closes first.

import { createStore } from "@xstate/store";

export const COMPONENT_LIVE_SLOTS = 8;
export const COMPONENT_LIVE_LINGER_MS = 10_000;

interface PoolEntry {
  visible: boolean;
  /** Order of the latest enter or leave. */
  stamp: number;
}

interface PoolContext {
  seq: number;
  entries: Readonly<Record<string, PoolEntry>>;
  /** Keys that hold a slot. */
  granted: readonly string[];
}

const lingerTimers = new WeakMap<object, Map<string, ReturnType<typeof setTimeout>>>();

function timersFor(trigger: object): Map<string, ReturnType<typeof setTimeout>> {
  const existing = lingerTimers.get(trigger);
  if (existing) return existing;
  const created = new Map<string, ReturnType<typeof setTimeout>>();
  lingerTimers.set(trigger, created);
  return created;
}

function clearLinger(trigger: object, key: string): void {
  const timers = timersFor(trigger);
  const timer = timers.get(key);
  if (timer !== undefined) clearTimeout(timer);
  timers.delete(key);
}

function rank(entries: Readonly<Record<string, PoolEntry>>): readonly string[] {
  const ordered = Object.entries(entries).sort(([, left], [, right]) => {
    if (left.visible !== right.visible) return left.visible ? -1 : 1;
    return right.stamp - left.stamp;
  });
  const granted: string[] = [];
  for (const [key] of ordered.slice(0, COMPONENT_LIVE_SLOTS)) granted.push(key);
  return granted;
}

function withEntries(
  context: PoolContext,
  entries: Readonly<Record<string, PoolEntry>>,
  seq = context.seq
): PoolContext {
  return { seq, entries, granted: rank(entries) };
}

export function createComponentLivePool() {
  return createStore({
    context: { seq: 0, entries: {}, granted: [] } as PoolContext,
    on: {
      entered: (context, { key }: { key: string }, enqueue) => {
        enqueue.effect(({ trigger }) => clearLinger(trigger, key));
        const seq = context.seq + 1;
        return withEntries(
          context,
          { ...context.entries, [key]: { visible: true, stamp: seq } },
          seq
        );
      },
      left: (context, { key }: { key: string }, enqueue) => {
        if (context.entries[key]?.visible !== true) return;
        const seq = context.seq + 1;
        enqueue.effect(({ trigger }) => {
          clearLinger(trigger, key);
          timersFor(trigger).set(
            key,
            setTimeout(() => trigger.expired({ key, stamp: seq }), COMPONENT_LIVE_LINGER_MS)
          );
        });
        return withEntries(
          context,
          { ...context.entries, [key]: { visible: false, stamp: seq } },
          seq
        );
      },
      expired: (context, { key, stamp }: { key: string; stamp: number }, enqueue) => {
        const entry = context.entries[key];
        if (!entry || entry.visible || entry.stamp !== stamp) return;
        enqueue.effect(({ trigger }) => timersFor(trigger).delete(key));
        const { [key]: _expired, ...entries } = context.entries;
        return withEntries(context, entries);
      },
      removed: (context, { key }: { key: string }, enqueue) => {
        if (!(key in context.entries)) return;
        enqueue.effect(({ trigger }) => clearLinger(trigger, key));
        const { [key]: _removed, ...entries } = context.entries;
        return withEntries(context, entries);
      },
    },
  });
}

export type ComponentLivePool = ReturnType<typeof createComponentLivePool>;

/** The browser client's pool. Tests inject their own through `ComponentLivePoolContext`. */
export const componentLivePool = createComponentLivePool();
