import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { View } from "react-native";

import { SearchField, Text } from "@/components/ui";
import type { RuntimeModelOption } from "@/data/session-actions";
import { pluralForm } from "@/lib/plural";

import { ChoiceRow } from "../list/choice-row";
import { searchModels } from "./runtime-draft";

/** Rows without a search. One more model shows as itself and not behind the search. */
const SHORT_LIST = 7;
/** A provider can offer some hundred models. The search text makes the list shorter. */
const MAX_MATCHES = 30;

const MORE = {
  one: m.mobile_composer_runtime_more_models_one,
  other: m.mobile_composer_runtime_more_models_other,
};

export interface RuntimeModelsProps {
  models: readonly RuntimeModelOption[];
  selected: string | null;
  disabled: boolean;
  /** Null is the default model of the provider. */
  onSelect(model: RuntimeModelOption | null): void;
}

/** One model of the provider. A long list has a search. */
export function RuntimeModels({ models, selected, disabled, onSelect }: RuntimeModelsProps) {
  const locale = useLocale();
  const [search, setSearch] = useState("");
  // A model from outside the short list stays in view. A tap in the list must not move the rows.
  // react-doctor-disable-next-line react-doctor/no-derived-useState -- The first value stays on purpose. See the line above.
  const [pinned, setPinned] = useState(selected);
  const long = models.length > SHORT_LIST + 1;
  const searching = search.trim() !== "";
  const matches = searching ? searchModels(models, search) : models;
  const rows = searching
    ? matches.slice(0, MAX_MATCHES)
    : long
      ? shortList(models, pinned)
      : models;
  const hidden = matches.length - rows.length;

  return (
    <View className="px-4">
      {long && (
        <View className="pb-2 pt-1">
          <SearchField
            value={search}
            onChangeText={setSearch}
            placeholder={m.mobile_composer_runtime_search_models({}, { locale })}
            onClear={() => setSearch("")}
          />
        </View>
      )}
      <View accessibilityRole="radiogroup">
        {!searching && (
          <ChoiceRow
            label={m.mobile_composer_runtime_default_model({}, { locale })}
            selected={selected === null}
            disabled={disabled}
            onPress={() => onSelect(null)}
          />
        )}
        {rows.map(model => (
          <ChoiceRow
            key={model.id}
            label={model.name}
            selected={model.id === selected}
            disabled={disabled}
            onPress={() => {
              if (searching) setPinned(model.id);
              onSelect(model);
            }}
          />
        ))}
      </View>
      {searching && rows.length === 0 && (
        <Text variant="callout" tone="muted" className="py-2.5">
          {m.mobile_composer_runtime_no_match({}, { locale })}
        </Text>
      )}
      {hidden > 0 && (
        <Text variant="meta" tone="muted" className="py-2">
          {MORE[pluralForm(hidden, locale)]({ count: hidden }, { locale })}
        </Text>
      )}
    </View>
  );
}

function shortList(models: readonly RuntimeModelOption[], pinned: string | null) {
  const first = models.slice(0, SHORT_LIST);
  const picked = models.find(({ id }) => id === pinned);
  return !picked || first.includes(picked) ? first : [picked, ...first.slice(0, -1)];
}
