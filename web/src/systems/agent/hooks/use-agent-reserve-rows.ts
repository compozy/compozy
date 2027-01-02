import { useRef, useState } from "react";

import { useLocalRowKeys } from "@/hooks/use-local-row-keys";

import type { AgentSettingsFallbackRoute } from "../lib/agent-settings-draft";
import type { UseAgentRuntimeEditorResult } from "./use-agent-runtime-editor";

/** The rows of the reserve models, with their order and the focus after each change. */
export function useAgentReserveRows({
  routes,
  onChange,
}: Pick<UseAgentRuntimeEditorResult["reserve"], "routes" | "onChange">) {
  const addRef = useRef<HTMLButtonElement>(null);
  const listRef = useRef<HTMLOListElement>(null);
  // A new row has no model yet, and the daemon refuses a route without one, so it stays here.
  const [adding, setAdding] = useState(false);
  const rows: (AgentSettingsFallbackRoute | undefined)[] = adding ? [...routes, undefined] : routes;
  const rowKeys = useLocalRowKeys(rows, "reserve");

  const save = (index: number, route: AgentSettingsFallbackRoute) => {
    onChange([...routes.slice(0, index), route, ...routes.slice(index + 1)]);
    if (index === routes.length) setAdding(false);
  };
  const add = () => {
    rowKeys.append();
    setAdding(true);
  };
  const move = (index: number, step: -1 | 1) => {
    const target = index + step;
    const moved = routes[index];
    const other = routes[target];
    if (!moved || !other) return;
    const next = [...routes];
    next[index] = other;
    next[target] = moved;
    onChange(next);
    // The rows keep their place and exchange their models, so the focus follows the moved model.
    listRef.current
      ?.querySelector<HTMLButtonElement>(`[data-reserve-move="${target}:${step}"]`)
      ?.focus();
  };
  const remove = (index: number) => {
    rowKeys.remove(index);
    if (index === routes.length) setAdding(false);
    else onChange(routes.filter((_route, position) => position !== index));
    // The pressed button leaves with its row.
    addRef.current?.focus();
  };

  return { rows, keys: rowKeys.keys, adding, addRef, listRef, save, add, move, remove };
}
