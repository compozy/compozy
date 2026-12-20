import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_core";
/**
 * The Model filter's values and list: `provider/model` for one model and `provider/*` for any model
 * of a provider, so one filter answers both "which model" and "which provider". The list is the
 * runtime selector's own (search, provider chips, model rows), with every chosen model checked
 * and pinned on top beside the favorites.
 */
import { runtimeModelKey } from "./model-key";
import {
  buildRuntimeListModel,
  type RailFilter,
  type RuntimeGroupModel,
  type RuntimeListModel,
} from "./runtime-list-model";
import type { RuntimeModelOption, RuntimeProviderOption } from "./types";

const ANY_MODEL = "*";
const NO_VALUE = { provider: "", model: "", reasoning_effort: "" } as const;

export function runtimeModelFilterValue(provider: string, model: string): string {
  return `${provider}/${model}`;
}

export function runtimeAnyModelFilterValue(provider: string): string {
  return runtimeModelFilterValue(provider, ANY_MODEL);
}

/** A filter value's provider; the model part may hold slashes of its own. */
export function runtimeModelFilterProvider(value: string): string {
  const slash = value.indexOf("/");
  return slash < 0 ? value : value.slice(0, slash);
}

export interface RuntimeModelFilterOption {
  value: string;
  label: string;
  provider: string;
}

/**
 * Every value the filter can hold, labelled: "Any <provider> model" per provider, then each model.
 * A stored value the catalog no longer lists keeps its raw id, so a chip never goes blank.
 */
export function runtimeModelFilterOptions(
  providers: readonly RuntimeProviderOption[],
  models: readonly RuntimeModelOption[],
  values: readonly string[] = [],
  locale: Locale = getLocale()
): RuntimeModelFilterOption[] {
  const options: RuntimeModelFilterOption[] = [
    ...providers.map(provider => ({
      value: runtimeAnyModelFilterValue(provider.id),
      label: m.web_core_any_name_model({ name: provider.name }, { locale }),
      provider: provider.id,
    })),
    ...models.map(model => ({
      value: runtimeModelFilterValue(model.provider, model.id),
      label: model.name || model.id,
      provider: model.provider,
    })),
  ];
  const known = new Set(options.map(option => option.value));
  for (const value of values) {
    if (known.has(value)) continue;
    const provider = runtimeModelFilterProvider(value);
    const model = value.slice(provider.length + 1);
    options.push({
      value,
      label: model === ANY_MODEL ? m.web_core_any_provider_model({ provider }, { locale }) : model,
      provider,
    });
  }
  return options;
}

/** One toggle: a chosen value leaves the filter, any other joins it. */
export function toggledRuntimeModelFilterValue(values: readonly string[], value: string): string[] {
  return values.includes(value) ? values.filter(item => item !== value) : [...values, value];
}

/** The selector's list, with the chosen models checked and pinned on top beside the favorites. */
export function runtimeModelFilterList(
  input: {
    providers: readonly RuntimeProviderOption[];
    models: readonly RuntimeModelOption[];
    query: string;
    rail: RailFilter;
    favorites: ReadonlySet<string>;
    selected: ReadonlySet<string>;
  },
  locale: Locale = getLocale()
): RuntimeListModel {
  const { providers, query, rail, favorites, selected } = input;
  // The filter reads history: a model this computer cannot run now still names past sessions.
  const models = input.models.map(model =>
    model.disabled ? { ...model, disabled: false } : model
  );
  const valueOf = (model: RuntimeModelOption) => runtimeModelFilterValue(model.provider, model.id);
  const isFavorite = (model: RuntimeModelOption) =>
    favorites.has(runtimeModelKey(model.provider, model.id));
  const chosen = models.filter(model => selected.has(valueOf(model)));
  const list = buildRuntimeListModel({
    exactEntry: false,
    query,
    railFilter: rail,
    models: [...models],
    modelByKey: new Map(models.map(model => [runtimeModelKey(model.provider, model.id), model])),
    providerById: new Map(providers.map(provider => [provider.id, provider])),
    value: NO_VALUE,
    activeCustomProvider: "",
    allowCustomProvider: false,
    recentKeys: chosen.map(model => runtimeModelKey(model.provider, model.id)),
    isFavoriteModel: isFavorite,
  });
  const mark = (row: RuntimeGroupModel) => ({ ...row, selected: selected.has(valueOf(row.model)) });
  const starred = models.some(isFavorite);
  const pinnedHeading =
    rail !== "all"
      ? list.pinnedHeading
      : chosen.length === 0
        ? m.web_core_favorites({}, { locale })
        : starred
          ? m.web_core_selected_favorites({}, { locale })
          : m.web_core_selected({}, { locale });
  return {
    ...list,
    pinnedHeading,
    pinned: list.pinned.map(mark),
    groups: list.groups.map(group => ({ ...group, models: group.models.map(mark) })),
    flatRows: list.flatRows.map(mark),
  };
}
