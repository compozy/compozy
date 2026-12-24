import { useSelector } from "@xstate/store-react";
import { use, useEffect, useId } from "react";

import { SessionListShownRowsContext } from "../contexts/session-list-shown-rows-context-value";
import { sessionListShownRowsLogic } from "../lib/session-list-shown-rows";
import type { SessionThreadModel } from "../lib/session-list-threads";
import { sessionOwnerKeyFor } from "../lib/session-row-ref";

/** Stands in for the store where no list provides one. Nothing publishes to it. */
const DETACHED = sessionListShownRowsLogic.createStore();
const NO_BLOCKS: Readonly<Record<string, readonly string[]>> = {};

/** Says which sessions this block of rows has on screen, until it folds or unmounts. */
export function usePublishSessionListShownRows(threads: readonly SessionThreadModel[]): void {
  const store = use(SessionListShownRowsContext);
  const block = useId();
  const shown = threads.map(thread => sessionOwnerKeyFor(thread.session)).join("\n");
  useEffect(() => {
    store?.trigger.shown({ block, rowKeys: shown === "" ? [] : shown.split("\n") });
  }, [store, block, shown]);
  useEffect(() => () => store?.trigger.left({ block }), [store, block]);
}

/** The sessions on screen in every block. Without `enabled` it is empty and follows no change. */
export function useSessionListShownRowKeys(enabled: boolean): ReadonlySet<string> {
  const store = use(SessionListShownRowsContext) ?? DETACHED;
  const blocks = useSelector(store, snapshot => (enabled ? snapshot.context.blocks : NO_BLOCKS));
  return new Set(Object.values(blocks).flat());
}
