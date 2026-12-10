/**
 * The Model filter's state: search, provider chip, starred models and the keyboard row, over the
 * runtime selector's list builder and its shared favorites. Values are `provider/model` and
 * `provider/*` strings.
 */
import { useId, useState, type KeyboardEvent } from "react";

import { runtimeModelKey } from "./model-key";
import type { RailFilter, RuntimeGroupModel } from "./runtime-list-model";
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

export function useRuntimeModelFilter({
  providers,
  models,
  values,
  onChange,
  initialRail = "all",
}: RuntimeModelFilterArgs) {
  const [query, setQuery] = useState("");
  const [rail, setRail] = useState<RailFilter>(initialRail);
  const [highlight, setHighlight] = useState(-1);
  const baseId = useId();
  const favorites = useRuntimeFavorites(
    new Set(models.map(model => runtimeModelKey(model.provider, model.id)))
  );
  const selected = new Set(values);
  const list = runtimeModelFilterList({
    providers,
    models,
    query,
    rail,
    favorites: favorites.favorites,
    selected,
  });
  const providerRail = rail !== "all" && rail !== "fav" && !list.searching ? rail : null;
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
      setHighlight(-1);
    },
    changeRail: (next: RailFilter) => {
      setRail(next);
      setHighlight(-1);
    },
    setHighlight,
    toggleFavorite: (row: RuntimeGroupModel) =>
      favorites.toggleFavorite(runtimeModelKey(row.model.provider, row.model.id)),
    /** Arrows move the row, Enter toggles it. */
    handleSearchKey: (event: KeyboardEvent<HTMLInputElement>) => {
      const count = list.flatRows.length;
      if (count === 0) return;
      if (event.key === "ArrowDown" || event.key === "ArrowUp") {
        event.preventDefault();
        const step = event.key === "ArrowDown" ? 1 : -1;
        setHighlight(current => (current + step + count) % count);
      } else if (event.key === "Enter" && highlight >= 0) {
        event.preventDefault();
        const row = list.flatRows[highlight];
        if (row) toggle(valueOfModel(row.model));
      }
    },
  };
}
