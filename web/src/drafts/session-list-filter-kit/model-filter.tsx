/**
 * The Model facet's picker: the runtime selector's search, provider chips and model rows, made
 * multi-select. A provider chip also offers "Any <provider> model", so Provider needs no facet.
 */
import { Check } from "@compozy/ui/icons";
import { useRef, type KeyboardEvent } from "react";

import { Button, KindIcon, cn, providerKindIconRegistry } from "@compozy/ui";

import { ModelList } from "@/systems/runtime/components/runtime-selector/model-list";
import { ProviderChips } from "@/systems/runtime/components/runtime-selector/provider-chips";
import { SelectorSearch } from "@/systems/runtime/components/runtime-selector/selector-search";

import {
  PROVIDER_BY_ID,
  useModelFilterPanel,
  type ModelFilterPanelArgs,
} from "./use-model-filter-panel";

const noop = () => {};

// The menu owns Escape; every other key stays in the picker so the menu's typeahead
// never steals the search text.
function keepKeys(event: KeyboardEvent<HTMLDivElement>) {
  if (event.key !== "Escape") event.stopPropagation();
}

const providerName = (id: string) => PROVIDER_BY_ID.get(id)?.name ?? id;
const providerKind = (id: string) => PROVIDER_BY_ID.get(id)?.runtime_provider ?? id;

function AnyProviderRow({
  provider,
  checked,
  onToggle,
}: {
  provider: string;
  checked: boolean;
  onToggle: () => void;
}) {
  const name = PROVIDER_BY_ID.get(provider)?.name ?? provider;
  return (
    <div className="shrink-0 border-b border-line-soft px-1 py-1">
      <button
        aria-checked={checked}
        className={cn(
          "flex h-7 w-full items-center gap-2 rounded-md pr-1.5 pl-2 text-left transition-colors hover:bg-surface-2",
          checked && "bg-selected"
        )}
        data-testid="draft-model-filter-any"
        onClick={onToggle}
        role="checkbox"
        type="button"
      >
        <KindIcon
          className="size-3.5 shrink-0"
          kind={provider}
          registry={providerKindIconRegistry}
          size="sm"
        />
        <span className="min-w-0 flex-1 truncate text-small-body font-medium text-fg">
          Any {name} model
        </span>
        {checked ? <Check aria-hidden="true" className="size-3.5 shrink-0 text-fg" /> : null}
      </button>
    </div>
  );
}

export function ModelFilterPanel(props: ModelFilterPanelArgs) {
  const picker = useModelFilterPanel(props);
  const searchRef = useRef<HTMLInputElement>(null);
  const { baseId, list, highlight } = picker;
  const { values } = props;
  const listId = `${baseId}-list`;
  const optionId = (index: number) => `${baseId}-option-${index}`;

  return (
    <div
      className="flex max-h-[min(440px,var(--available-height))] flex-col"
      data-testid="draft-model-filter"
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
        providers={picker.providers}
        railFilter={picker.rail}
        searching={list.searching}
      />
      {picker.providerRail ? (
        <AnyProviderRow
          checked={picker.anyChecked}
          onToggle={picker.toggleAny}
          provider={picker.providerRail}
        />
      ) : null}
      <ModelList
        highlightIndex={highlight}
        listId={listId}
        listModel={list}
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
          {values.length === 0 ? "None selected" : `${values.length} selected`}
        </span>
        <Button
          className="h-5 px-1 text-micro"
          disabled={values.length === 0}
          onClick={() => props.onChange([])}
          size="xs"
          type="button"
          variant="quiet"
        >
          Clear
        </Button>
      </div>
    </div>
  );
}
