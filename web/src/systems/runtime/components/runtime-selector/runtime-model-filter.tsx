import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
/**
 * The runtime selector's picker as a multi-select filter: its search, provider chips and model
 * rows choose any number of models. A provider chip also offers "Any <provider> model", so a
 * provider needs no filter of its own.
 */
import { Check } from "@compozy/ui/icons";
import { useRef, type KeyboardEvent } from "react";

import { Button, KindIcon, cn, providerKindIconRegistry } from "@compozy/ui";

import { ModelList } from "./model-list";
import { ProviderChips } from "./provider-chips";
import { SelectorSearch } from "./selector-search";
import { useRuntimeModelFilter, type RuntimeModelFilterArgs } from "./use-runtime-model-filter";

export type RuntimeModelFilterProps = RuntimeModelFilterArgs;

const noop = () => {};

// A surrounding menu owns Escape; every other key stays in the picker, so the menu's typeahead
// never takes the search text.
function keepKeys(event: KeyboardEvent<HTMLDivElement>) {
  if (event.key !== "Escape") event.stopPropagation();
}

function AnyProviderRow({
  provider,
  kind,
  name,
  checked,
  onToggle,
}: {
  provider: string;
  kind: string;
  name: string;
  checked: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();

  return (
    <div className="shrink-0 border-b border-line-soft px-1 py-1">
      <button
        aria-checked={checked}
        className={cn(
          "flex h-7 w-full items-center gap-2 rounded-md pr-1.5 pl-2 text-left transition-colors hover:bg-surface-2",
          checked && "bg-selected"
        )}
        data-provider={provider}
        data-testid="runtime-model-filter-any"
        onClick={onToggle}
        role="checkbox"
        type="button"
      >
        <KindIcon
          className="size-3.5 shrink-0"
          kind={kind}
          registry={providerKindIconRegistry}
          size="sm"
        />
        <span className="min-w-0 flex-1 truncate text-small-body font-medium text-fg">
          {m.web_core_any_name_model({ name }, { locale })}
        </span>
        {checked ? <Check aria-hidden="true" className="size-3.5 shrink-0 text-fg" /> : null}
      </button>
    </div>
  );
}

export function RuntimeModelFilter(props: RuntimeModelFilterProps) {
  const locale = useLocale();

  const { providers, values, onChange } = props;
  const picker = useRuntimeModelFilter(props);
  const searchRef = useRef<HTMLInputElement>(null);
  const { baseId, list, highlight } = picker;
  const listId = `${baseId}-list`;
  const optionId = (index: number) => `${baseId}-option-${index}`;
  const providerById = new Map(providers.map(provider => [provider.id, provider]));
  const providerName = (id: string) => providerById.get(id)?.name ?? id;
  const providerKind = (id: string) => providerById.get(id)?.runtime_provider ?? id;

  return (
    <div
      className="flex max-h-[min(440px,var(--available-height))] flex-col"
      data-testid="runtime-model-filter"
      onKeyDown={keepKeys}
    >
      <SelectorSearch
        activeDescendant={highlight >= 0 ? optionId(highlight) : undefined}
        allowCustomProvider={false}
        exactEntry={false}
        exactInputId={`${baseId}-exact`}
        listId={listId}
        onCancelExactEntry={noop}
        onKeyDown={picker.handleSearchKey}
        onQueryChange={picker.changeQuery}
        query={picker.query}
        refreshing={false}
        searchRef={searchRef}
      />
      <ProviderChips
        onRail={picker.changeRail}
        providers={[...providers]}
        railFilter={picker.rail}
        searching={list.searching}
      />
      {picker.providerRail ? (
        <AnyProviderRow
          checked={picker.anyChecked}
          kind={providerKind(picker.providerRail)}
          name={providerName(picker.providerRail)}
          onToggle={picker.toggleAny}
          provider={picker.providerRail}
        />
      ) : null}
      <ModelList
        highlightIndex={highlight}
        listId={listId}
        listModel={list}
        multiselectable
        onCustomCommit={noop}
        onHover={picker.setHighlight}
        onSelect={picker.toggleModel}
        onStartExactEntry={noop}
        onToggleFavorite={picker.toggleFavorite}
        optionId={optionId}
        providerKind={providerKind}
        providerName={providerName}
      />
      <div className="flex h-8 shrink-0 items-center justify-between border-t border-line-soft pr-1.5 pl-3">
        <span className="text-micro text-subtle tabular-nums">
          {values.length === 0
            ? m.web_core_none_selected({}, { locale })
            : values.length === 1
              ? m.web_core_one_selected({}, { locale })
              : m.web_core_length_selected({ length: values.length }, { locale })}
        </span>
        <Button
          className="h-5 px-1 text-micro"
          disabled={values.length === 0}
          onClick={() => onChange([])}
          size="xs"
          type="button"
          variant="quiet"
        >
          {m.web_core_clear({}, { locale })}
        </Button>
      </div>
    </div>
  );
}
