/**
 * The Model picker's state: search, provider chip, starred models and the keyboard row, over the
 * runtime selector's list builder. Values are the facet's `provider/model` strings.
 */
import { useId, useState, type KeyboardEvent } from "react";

import { runtimeModelKey } from "@/systems/runtime/components/runtime-selector/model-key";
import {
  buildRuntimeListModel,
  type RailFilter,
  type RuntimeGroupModel,
  type RuntimeListModel,
} from "@/systems/runtime/components/runtime-selector/runtime-list-model";
import type { RuntimeModelOption } from "@/systems/runtime/components/runtime-selector/types";

import { FAVORITE_MODELS, RUNTIME_MODELS, RUNTIME_PROVIDERS } from "./fixtures";
import { anyModelValue, modelValue } from "./model-values";

const MODEL_BY_KEY = new Map(
  RUNTIME_MODELS.map(model => [runtimeModelKey(model.provider, model.id), model])
);
export const PROVIDER_BY_ID = new Map(RUNTIME_PROVIDERS.map(provider => [provider.id, provider]));
const NO_VALUE = { provider: "", model: "", reasoning_effort: "" } as const;

function valueOfModel(model: RuntimeModelOption): string {
  return modelValue(model.provider, model.id);
}

/** The selector's list, with every chosen model checked and pinned on top beside the favorites. */
function pickerList(
  query: string,
  rail: RailFilter,
  favorites: ReadonlySet<string>,
  selected: ReadonlySet<string>
): RuntimeListModel {
  const isFavorite = (model: RuntimeModelOption) => favorites.has(valueOfModel(model));
  const chosen = RUNTIME_MODELS.filter(model => selected.has(valueOfModel(model)));
  const list = buildRuntimeListModel({
    exactEntry: false,
    query,
    railFilter: rail,
    models: [...RUNTIME_MODELS],
    modelByKey: MODEL_BY_KEY,
    providerById: PROVIDER_BY_ID,
    value: NO_VALUE,
    activeCustomProvider: "",
    allowCustomProvider: false,
    recentKeys: chosen.map(model => runtimeModelKey(model.provider, model.id)),
    isFavoriteModel: isFavorite,
  });
  const mark = (row: RuntimeGroupModel) => ({
    ...row,
    selected: selected.has(valueOfModel(row.model)),
  });
  const starred = RUNTIME_MODELS.some(isFavorite);
  const pinnedHeading =
    rail === "all" && chosen.length > 0
      ? starred
        ? "Selected & favorites"
        : "Selected"
      : rail === "all"
        ? "Favorites"
        : list.pinnedHeading;
  return {
    ...list,
    pinnedHeading,
    pinned: list.pinned.map(mark),
    groups: list.groups.map(group => ({ ...group, models: group.models.map(mark) })),
    flatRows: list.flatRows.map(mark),
  };
}

export interface ModelFilterPanelArgs {
  values: string[];
  onChange: (values: string[]) => void;
  /** The provider chip the picker opens on. */
  initialRail?: RailFilter;
  initialQuery?: string;
}

export function useModelFilterPanel({
  values,
  onChange,
  initialRail = "all",
  initialQuery = "",
}: ModelFilterPanelArgs) {
  const [query, setQuery] = useState(initialQuery);
  const [rail, setRail] = useState<RailFilter>(initialRail);
  const [favorites, setFavorites] = useState<ReadonlySet<string>>(() => new Set(FAVORITE_MODELS));
  const [highlight, setHighlight] = useState(-1);
  const baseId = useId();
  const selected = new Set(values);
  const list = pickerList(query, rail, favorites, selected);
  const providerRail = rail !== "all" && rail !== "fav" && !list.searching ? rail : null;

  const toggle = (value: string) =>
    onChange(selected.has(value) ? values.filter(item => item !== value) : [...values, value]);

  return {
    baseId,
    list,
    query,
    rail,
    highlight,
    providerRail,
    anyChecked: providerRail !== null && selected.has(anyModelValue(providerRail)),
    providers: [...RUNTIME_PROVIDERS],
    toggleAny: () => {
      if (providerRail) toggle(anyModelValue(providerRail));
    },
    toggleModel: (provider: string, id: string) => toggle(modelValue(provider, id)),
    changeQuery: (next: string) => {
      setQuery(next);
      setHighlight(-1);
    },
    changeRail: (next: RailFilter) => {
      setRail(next);
      setHighlight(-1);
    },
    setHighlight,
    toggleFavorite: (row: RuntimeGroupModel) => {
      const value = valueOfModel(row.model);
      const next = new Set(favorites);
      if (next.has(value)) next.delete(value);
      else next.add(value);
      setFavorites(next);
    },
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
