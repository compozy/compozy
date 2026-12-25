import { replaceEqualDeep } from "@tanstack/react-query";
import { use, useLayoutEffect, useState } from "react";

import {
  SessionListComputerContext,
  type SessionRowComputerInfo,
} from "../lib/session-list-computer";
import type { SessionThreadBranchChange } from "../lib/session-thread-branch";
import type { SessionListTarget, SessionPayload } from "../types";
import type { SessionLifecycleActionHandlers } from "./use-session-lifecycle-actions";
import type { SessionRowSelection } from "./use-session-selection";

/**
 * Keeps the previous object or array, and each part of it, while the next one holds equal data. A
 * catalog refresh builds new ones each time, and row wiring that depends on them would wake every
 * row. Only for plain data.
 */
export function useSharedValue<T>(value: T): T {
  const [shared, setShared] = useState(value);
  const next = replaceEqualDeep(shared, value);
  if (next !== shared) setShared(next);
  return next;
}

function sameEntries(
  held: ReadonlyMap<unknown, unknown> | ReadonlySet<unknown>,
  next: ReadonlyMap<unknown, unknown> | ReadonlySet<unknown>
): boolean {
  if (held.size !== next.size) return false;
  if (held instanceof Map && next instanceof Map) {
    return [...next].every(
      ([key, value]) => held.has(key) && replaceEqualDeep(held.get(key), value) === held.get(key)
    );
  }
  return [...next.keys()].every(key => held.has(key));
}

/** `useSharedValue` for a Map or Set of plain data, which reaches every row through context. */
export function useSharedEntries<
  T extends ReadonlyMap<unknown, unknown> | ReadonlySet<unknown> | undefined,
>(value: T): T {
  const [shared, setShared] = useState(value);
  const next = shared && value && sameEntries(shared, value) ? shared : value;
  if (next !== shared) setShared(next);
  return next;
}

/** The computers a list provides above, with the ones of a nested lane on top. */
export function useMergedRowComputers(
  computerBySessionId: ReadonlyMap<string, SessionRowComputerInfo>
): ReadonlyMap<string, SessionRowComputerInfo> {
  const inherited = use(SessionListComputerContext);
  return useSharedEntries(new Map([...(inherited ?? []), ...computerBySessionId]));
}

function createHandlerRelay() {
  let handlers: ReadonlyMap<string, unknown> = new Map();
  let held: object | undefined;
  const relays = new Map<string, (...args: unknown[]) => unknown>();
  const relayFor = (key: string) => {
    const known = relays.get(key);
    if (known) return known;
    const relay = (...args: unknown[]) => {
      const handler = handlers.get(key);
      return typeof handler === "function" ? handler(...args) : undefined;
    };
    relays.set(key, relay);
    return relay;
  };
  return {
    /** The held object while every field is equal, otherwise one with relayed functions. */
    resolve: (value: object | undefined): unknown => {
      const next =
        value &&
        Object.fromEntries(
          Object.entries(value).map(([key, field]) => [
            key,
            typeof field === "function" ? relayFor(key) : field,
          ])
        );
      return sameFields(held, next) ? held : next;
    },
    commit: (value: object | undefined, resolved: object | undefined) => {
      handlers = new Map(Object.entries(value ?? {}));
      held = resolved;
    },
  };
}

function sameValue(held: unknown, next: unknown): boolean {
  if (Object.is(held, next)) return true;
  if (Array.isArray(held) && Array.isArray(next)) {
    return held.length === next.length && held.every((item, index) => Object.is(item, next[index]));
  }
  if (held instanceof Set && next instanceof Set) {
    return held.size === next.size && [...held].every(item => next.has(item));
  }
  return false;
}

function sameFields(held: object | undefined, next: object | undefined): boolean {
  if (!held || !next) return held === next;
  const heldFields = new Map(Object.entries(held));
  const nextFields = Object.entries(next);
  return (
    heldFields.size === nextFields.length &&
    nextFields.every(([key, field]) => heldFields.has(key) && sameValue(heldFields.get(key), field))
  );
}

/**
 * Keeps one object while its data fields are equal, and calls the committed handler behind each
 * function field. The list's owners build new handlers on each catalog refresh; a row that holds
 * this object sleeps through them and still runs the latest one. Every function field must be an
 * event handler: a function that a render calls would answer from the previous commit.
 */
export function useStableHandlers<T extends object | undefined>(value: T): T {
  const [relay] = useState(createHandlerRelay);
  const stable = relay.resolve(value) as T;
  useLayoutEffect(() => relay.commit(value, stable), [relay, stable, value]);
  return stable;
}

/** What a list hands to every thread, with one identity while no row would show a difference. */
export function useSessionThreadWiring({
  onSelectSession,
  onThreadBranchChange,
  selection,
  sessionActions,
}: {
  onSelectSession: (session: SessionListTarget) => void;
  onThreadBranchChange: SessionThreadBranchChange;
  selection: SessionRowSelection | undefined;
  sessionActions: SessionLifecycleActionHandlers;
}) {
  const handlers = useStableHandlers({ onSelectSession, onThreadBranchChange });
  return {
    onSelectSession: handlers.onSelectSession,
    onThreadBranchChange: handlers.onThreadBranchChange,
    // Only a selected row reads the selection's verbs, which are rebuilt on each render.
    selection: useStableHandlers(
      selection && !selection.mode ? { ...selection, verbs: undefined } : selection
    ),
    sessionActions: useStableHandlers(sessionActions),
  };
}

export interface SessionRootLookup {
  get: (rowKey: string) => SessionPayload | undefined;
}

function createSessionRootLookup() {
  let current: ReadonlyMap<string, SessionPayload> = new Map();
  return {
    get: (rowKey: string) => current.get(rowKey),
    publish: (roots: ReadonlyMap<string, SessionPayload>) => {
      current = roots;
    },
  };
}

/**
 * Reads the committed root rows when a drag event asks for one. The lookup keeps its identity
 * across catalog refreshes, so one changed row does not rewire the others.
 */
export function useSessionRootLookup(
  roots: ReadonlyMap<string, SessionPayload>
): SessionRootLookup {
  const [lookup] = useState(createSessionRootLookup);
  useLayoutEffect(() => lookup.publish(roots), [lookup, roots]);
  return lookup;
}
