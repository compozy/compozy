/**
 * The Model filter's state: search, provider chip, starred models and the keyboard row, over the
 * runtime selector's list builder and its shared favorites. Values are `provider/model` and
 * `provider/*` strings.
 */
import { useLocale } from "@compozy/i18n/react";
import { useId, useState, type KeyboardEvent } from "react";
import { isImeKey } from "@compozy/ui";

import { runtimeModelKey } from "./model-key";
import { activeRowIndex, type RailFilter, type RuntimeGroupModel } from "./runtime-list-model";
import {
  runtimeAnyModelFilterValue,
  runtimeModelFilterList,
  runtimeModelFilterValue,
  toggledRuntimeModelFilterValue,
} from "./runtime-model-filter-model";
import type { RuntimeModelOption, RuntimeProviderOption } from "./types";
import { useRuntimeFavorites } from "./use-runtime-favorites";

export interface RuntimeModelFilterArgs {
  providers: readonly RuntimeProviderOption[];
  models: readonly RuntimeModelOption[];
  values: readonly string[];
  onChange: (values: string[]) => void;
  /** The provider chip the picker opens on. */
  initialRail?: RailFilter;
}

const valueOfModel = (model: RuntimeModelOption) =>
  runtimeModelFilterValue(model.provider, model.id);

/** The row an arrow key reaches: the first or last row from none, else the next one around. */
function steppedRow(current: number, step: 1 | -1, count: number): number {
  if (current < 0) return step === 1 ? 0 : count - 1;
  return (current + step + count) % count;
}

export function useRuntimeModelFilter({
  providers,
  models,
  values,
  onChange,
  initialRail = "all",
}: RuntimeModelFilterArgs) {
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const [rail, setRail] = useState<RailFilter>(initialRail);
  // The highlighted row, by occurrence: a toggle pins or unpins rows and shifts every index, and a
  // pinned model and its group row are two rows the arrows step through.
  const [activeRow, setActiveRow] = useState<Pick<RuntimeGroupModel, "cursor" | "key"> | null>(
    null
  );
  const baseId = useId();
  const favorites = useRuntimeFavorites(
    new Set(models.map(model => runtimeModelKey(model.provider, model.id)))
  );
  const selected = new Set(values);
  const list = runtimeModelFilterList(
    {
      providers,
      models,
      query,
      rail,
      favorites: favorites.favorites,
      selected,
    },
    locale
  );
  const providerRail = rail !== "all" && rail !== "fav" && !list.searching ? rail : null;
  const highlight = activeRowIndex(list.flatRows, activeRow);
  const setHighlight = (index: number) => {
    const row = list.flatRows[index];
    setActiveRow(row ? { cursor: row.cursor, key: row.key } : null);
  };
  const toggle = (value: string) => onChange(toggledRuntimeModelFilterValue(values, value));

  return {
    baseId,
    list,
    query,
    rail,
    highlight,
    providerRail,
    anyChecked: providerRail !== null && selected.has(runtimeAnyModelFilterValue(providerRail)),
    toggleAny: () => {
      if (providerRail) toggle(runtimeAnyModelFilterValue(providerRail));
    },
    toggleModel: (provider: string, id: string) => toggle(runtimeModelFilterValue(provider, id)),
    changeQuery: (next: string) => {
      setQuery(next);
      setActiveRow(null);
    },
    changeRail: (next: RailFilter) => {
      setRail(next);
      setActiveRow(null);
    },
    setHighlight,
    toggleFavorite: (row: RuntimeGroupModel) =>
      favorites.toggleFavorite(runtimeModelKey(row.model.provider, row.model.id)),
    /** Arrows move the row, Enter toggles it. */
    handleSearchKey: (event: KeyboardEvent<HTMLInputElement>) => {
      const count = list.flatRows.length;
      if (count === 0 || isImeKey(event)) return;
      if (event.key === "ArrowDown" || event.key === "ArrowUp") {
        event.preventDefault();
        setHighlight(steppedRow(highlight, event.key === "ArrowDown" ? 1 : -1, count));
      } else if (event.key === "Enter" && highlight >= 0) {
        event.preventDefault();
        const row = list.flatRows[highlight];
        if (row) toggle(valueOfModel(row.model));
      }
    },
  };
}
