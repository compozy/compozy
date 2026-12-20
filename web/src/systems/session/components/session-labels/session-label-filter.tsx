import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
import { Fragment, useState } from "react";
import {
  Button,
  Checkbox,
  HelpTip,
  NativeSelect,
  Pill,
  Popover,
  PopoverContent,
  PopoverTrigger,
  SearchInput,
} from "@compozy/ui";
import { X } from "@compozy/ui/icons";

import { LABEL_OPTION_ROW_CLASS } from "../../lib/session-label-ui";
import {
  findChoiceByLabelRef,
  findFacetByGroupRef,
  formatSharedChoiceTitle,
  formatSharedGroupTitle,
  normalizeLabelDraftKey,
  type SharedLabelChoice,
  type SharedLabelFacet,
} from "../../lib/session-labels-model";
import type { SessionLabelRef, SessionLabelViewState } from "../../lib/session-labels-types";
import {
  hasActiveLabelFilters,
  sameSessionLabelRef,
  sessionLabelRefKey,
} from "../../lib/session-labels-view-state";

function choiceMatchesRef(choice: SharedLabelChoice, ref: SessionLabelRef): boolean {
  if (sameSessionLabelRef(choice.anchor, ref)) return true;
  for (const entry of choice.bySource.values()) {
    if (
      entry.computerId === ref.computerId &&
      entry.profileId === ref.profileId &&
      entry.label.id === ref.id
    ) {
      return true;
    }
  }
  return false;
}

function facetMatchesGroupRef(facet: SharedLabelFacet, ref: SessionLabelRef): boolean {
  if (facet.anchor && sameSessionLabelRef(facet.anchor, ref)) return true;
  for (const entry of facet.bySource.values()) {
    if (
      entry.group &&
      entry.computerId === ref.computerId &&
      entry.profileId === ref.profileId &&
      entry.group.id === ref.id
    ) {
      return true;
    }
  }
  return false;
}

export interface SessionLabelFilterPanelProps {
  view: SessionLabelViewState;
  facets: readonly SharedLabelFacet[];
  multiSource?: boolean;
  /** Restricts the panel to one facet when editing a chip inline. */
  onlyFacetKey?: string;
  onChange: (next: SessionLabelViewState) => void;
}

/**
 * Searchable Labels filter panel mounted inside the existing Filter button (`_uiux.md` §D).
 * Supports `No labels`, per-group `is` / `is not`, `No {group}`, and cross-computer qualified items.
 */
export function SessionLabelFilterPanel({
  view,
  facets,
  multiSource = false,
  onlyFacetKey,
  onChange,
}: SessionLabelFilterPanelProps) {
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const [pendingOps, setPendingOps] = useState<Record<string, "is" | "is_not">>({});
  const normalizedQuery = normalizeLabelDraftKey(query);

  const visibleFacets = onlyFacetKey ? facets.filter(facet => facet.key === onlyFacetKey) : facets;

  function setFacetValues(
    facet: SharedLabelFacet,
    choices: readonly SharedLabelChoice[],
    operator: "is" | "is_not",
    missing: boolean
  ) {
    const withoutFacetInclude = view.include.filter(
      ref => !facet.options.some(option => choiceMatchesRef(option, ref))
    );
    const withoutFacetExclude = view.exclude.filter(
      ref => !facet.options.some(option => choiceMatchesRef(option, ref))
    );
    const withoutFacetMissing = facet.anchor
      ? view.withoutGroups.filter(ref => !facetMatchesGroupRef(facet, ref))
      : view.withoutGroups;

    if (missing && facet.anchor) {
      onChange({
        ...view,
        unlabeled: false,
        include: withoutFacetInclude,
        exclude: withoutFacetExclude,
        withoutGroups: [...withoutFacetMissing, facet.anchor],
      });
      return;
    }

    const anchors = choices.map(choice => choice.anchor);
    onChange({
      ...view,
      unlabeled: false,
      include: operator === "is" ? [...withoutFacetInclude, ...anchors] : withoutFacetInclude,
      exclude: operator === "is_not" ? [...withoutFacetExclude, ...anchors] : withoutFacetExclude,
      withoutGroups: withoutFacetMissing,
    });
  }

  const hasMatches = visibleFacets.some(facet =>
    facet.options.some(option =>
      normalizeLabelDraftKey(
        `${facet.group?.name ?? m.session_labels_ungrouped({}, { locale })} ${option.label.name}`
      ).includes(normalizedQuery)
    )
  );

  return (
    <div
      className="flex max-h-[min(29rem,70dvh)] flex-col text-small-body"
      data-testid="session-label-filter-panel"
      onKeyDown={event => {
        if (event.key !== "Escape" && event.key !== "Tab") event.stopPropagation();
      }}
    >
      <div className="flex items-center gap-1 p-2">
        <SearchInput
          aria-label={m.session_labels_find_labels({}, { locale })}
          value={query}
          onChange={setQuery}
          placeholder={m.session_labels_search_labels({}, { locale })}
          containerClassName="min-w-0 flex-1"
        />
        <HelpTip label={m.session_labels_how_label_filters_work({}, { locale })} side="bottom">
          {m.session_labels_match_any_selected_label_within_a_group_add({}, { locale })}
        </HelpTip>
      </div>
      <div className="min-h-0 overflow-auto px-2 pb-2">
        {onlyFacetKey && visibleFacets.length === 0 ? (
          <p className="p-2 text-subtle">
            {m.session_labels_this_group_is_unavailable_remove_the_filter_to({}, { locale })}
          </p>
        ) : null}

        {!onlyFacetKey && !query ? (
          <label className={LABEL_OPTION_ROW_CLASS}>
            <Checkbox
              checked={view.unlabeled}
              onCheckedChange={checked =>
                onChange({
                  ...view,
                  unlabeled: checked === true,
                  include: checked === true ? [] : view.include,
                  exclude: checked === true ? [] : view.exclude,
                  withoutGroups: checked === true ? [] : view.withoutGroups,
                })
              }
            />
            {m.session_labels_no_labels({}, { locale })}
          </label>
        ) : null}

        {visibleFacets.map(facet => {
          const matchingChoices = facet.options.filter(option =>
            normalizeLabelDraftKey(
              `${facet.group?.name ?? m.session_labels_ungrouped({}, { locale })} ${option.label.name}`
            ).includes(normalizedQuery)
          );
          if (query && matchingChoices.length === 0) return null;
          if (!facet.group && matchingChoices.length === 0) return null;

          const activeIncluded = facet.options.filter(option =>
            view.include.some(ref => choiceMatchesRef(option, ref))
          );
          const activeExcluded = facet.options.filter(option =>
            view.exclude.some(ref => choiceMatchesRef(option, ref))
          );
          const activeMissing =
            facet.anchor !== null &&
            view.withoutGroups.some(ref => facetMatchesGroupRef(facet, ref));

          const activeChoices = activeExcluded.length > 0 ? activeExcluded : activeIncluded;
          const activeChoiceSet = new Set(activeChoices);
          const op: "is" | "is_not" =
            activeExcluded.length > 0
              ? "is_not"
              : activeIncluded.length > 0
                ? "is"
                : (pendingOps[facet.key] ?? "is");

          const title = formatSharedGroupTitle(facet, facets, locale);

          return (
            <section key={facet.key} className="mt-1 border-t border-line-soft pt-1">
              <div className="flex min-h-9 items-center gap-2 px-2">
                <span className="min-w-0 flex-1 truncate font-medium" title={title}>
                  {title}
                </span>
                <NativeSelect
                  aria-label={m.session_labels_value_condition(
                    { value: facet.group?.name ?? m.session_labels_ungrouped({}, { locale }) },
                    { locale }
                  )}
                  size="sm"
                  value={op}
                  disabled={activeMissing}
                  onChange={event => {
                    const nextOp = event.target.value === "is_not" ? "is_not" : "is";
                    setPendingOps(prev => ({ ...prev, [facet.key]: nextOp }));
                    if (activeChoices.length > 0) {
                      setFacetValues(facet, activeChoices, nextOp, false);
                    }
                  }}
                >
                  <option value="is">{m.session_labels_is({}, { locale })}</option>
                  <option value="is_not">{m.session_labels_is_not({}, { locale })}</option>
                </NativeSelect>
              </div>
              {matchingChoices.map(choice => {
                const selected = activeChoiceSet.has(choice);
                const sourcesText = [...choice.bySource.values()]
                  .map(entry => entry.computerName)
                  .join(m.session_labels_and_2({}, { locale }));
                const display = formatSharedChoiceTitle(choice, multiSource, locale);
                return (
                  <label
                    className={LABEL_OPTION_ROW_CLASS}
                    key={sessionLabelRefKey(choice.anchor)}
                    title={sourcesText}
                  >
                    <Checkbox
                      checked={selected}
                      onCheckedChange={() => {
                        const nextChoices = selected
                          ? activeChoices.filter(item => item !== choice)
                          : [...activeChoices, choice];
                        setFacetValues(facet, nextChoices, op, false);
                      }}
                    />
                    <Pill.Dot color={choice.label.color} />
                    <span className="min-w-0 truncate">{display}</span>
                    <span className="sr-only">{sourcesText}</span>
                  </label>
                );
              })}
              {facet.group && !query ? (
                <label className={LABEL_OPTION_ROW_CLASS}>
                  <Checkbox
                    checked={activeMissing}
                    onCheckedChange={checked => setFacetValues(facet, [], "is", checked === true)}
                  />
                  {m.session_labels_no({}, { locale })} {facet.group.name}
                </label>
              ) : null}
            </section>
          );
        })}

        {query && !hasMatches ? (
          <p className="p-3 text-subtle">{m.session_labels_no_labels_found({}, { locale })}</p>
        ) : null}
      </div>

      {hasActiveLabelFilters(view) ? (
        <div className="border-t border-line p-1">
          <Button
            variant="quiet"
            size="sm"
            onClick={() =>
              onChange({
                ...view,
                unlabeled: false,
                include: [],
                exclude: [],
                withoutGroups: [],
              })
            }
          >
            {m.session_labels_clear_filters({}, { locale })}
          </Button>
        </div>
      ) : null}
    </div>
  );
}

interface LabelChipDescriptor {
  id: string;
  facetKey?: string;
  text: string;
  onRemove: () => void;
}

function buildValueFilterChips(
  view: SessionLabelViewState,
  facets: readonly SharedLabelFacet[],
  operator: "is" | "is_not",
  onChange: (next: SessionLabelViewState) => void,
  locale: Locale = getLocale()
): LabelChipDescriptor[] {
  const sourceRefs = operator === "is" ? view.include : view.exclude;
  const grouped = new Map<
    string,
    { facet?: SharedLabelFacet; refs: SessionLabelRef[]; names: string[] }
  >();
  for (const ref of sourceRefs) {
    const resolved = findChoiceByLabelRef(facets, ref);
    const key = resolved?.facet.key ?? `stale:${ref.fallbackGroupId ?? "other"}`;
    const bucket = grouped.get(key) ?? { facet: resolved?.facet, refs: [], names: [] };
    bucket.refs.push(ref);
    bucket.names.push(
      resolved?.choice.label.name ??
        ref.fallbackName ??
        m.session_labels_unavailable({}, { locale })
    );
    grouped.set(key, bucket);
  }

  const result: LabelChipDescriptor[] = [];
  for (const [key, bucket] of grouped) {
    const prefix = bucket.facet?.group
      ? bucket.facet.group.name
      : (bucket.refs[0]?.fallbackGroupName ?? m.session_labels_label({}, { locale }));
    const opWord =
      operator === "is_not"
        ? m.session_labels_is_not({}, { locale })
        : m.session_labels_is({}, { locale });
    const text = `${prefix} ${opWord} ${bucket.names.join(m.session_labels_or({}, { locale }))}`;
    result.push({
      id: `label-chip-${operator}-${key}`,
      facetKey: bucket.facet?.key,
      text,
      onRemove: () => {
        const removeSet = new Set(bucket.refs.map(sessionLabelRefKey));
        onChange({
          ...view,
          ...(operator === "is"
            ? { include: view.include.filter(item => !removeSet.has(sessionLabelRefKey(item))) }
            : { exclude: view.exclude.filter(item => !removeSet.has(sessionLabelRefKey(item))) }),
        });
      },
    });
  }
  return result;
}

export interface SessionLabelFilterChipsProps {
  view: SessionLabelViewState;
  facets: readonly SharedLabelFacet[];
  multiSource?: boolean;
  /** True when another non-label filter chip already precedes these chips. */
  hasLeadingChips?: boolean;
  onChange: (next: SessionLabelViewState) => void;
}

/**
 * Editable filter chips displaying explicit OR within each group and AND across groups (`_uiux.md` §D).
 */
export function SessionLabelFilterChips({
  view,
  facets,
  multiSource = false,
  hasLeadingChips = false,
  onChange,
}: SessionLabelFilterChipsProps) {
  const locale = useLocale();

  const chips: LabelChipDescriptor[] = [];

  if (view.unlabeled) {
    chips.push({
      id: "label-chip-empty",
      text: m.session_labels_no_labels({}, { locale }),
      onRemove: () => onChange({ ...view, unlabeled: false }),
    });
  }

  for (const ref of view.withoutGroups) {
    const facet = findFacetByGroupRef(facets, ref);
    const groupName =
      facet?.group?.name ??
      ref.fallbackGroupName ??
      m.session_labels_unavailable_group({}, { locale });
    chips.push({
      id: `label-chip-without-${sessionLabelRefKey(ref)}`,
      facetKey: facet?.key,
      text: m.session_labels_no_group_name({ group_name: groupName }, { locale }),
      onRemove: () =>
        onChange({
          ...view,
          withoutGroups: view.withoutGroups.filter(item => !sameSessionLabelRef(item, ref)),
        }),
    });
  }

  const allChips = [
    ...chips,
    ...buildValueFilterChips(view, facets, "is", onChange, locale),
    ...buildValueFilterChips(view, facets, "is_not", onChange, locale),
  ];

  if (allChips.length === 0) return null;

  return (
    <>
      {allChips.map((chip, index) => (
        <Fragment key={chip.id}>
          {index > 0 || hasLeadingChips ? (
            <span className="text-eyebrow text-subtle">{m.session_labels_and({}, { locale })}</span>
          ) : null}
          <span
            className="flex min-w-0 max-w-full items-center rounded-pill bg-surface-2"
            data-testid={chip.id}
          >
            <Popover>
              <PopoverTrigger
                render={
                  <Button
                    variant="quiet"
                    size="xs"
                    className="min-w-0 shrink pr-1"
                    title={chip.text}
                  />
                }
              >
                <span className="truncate">{chip.text}</span>
              </PopoverTrigger>
              <PopoverContent className="w-[min(19rem,90vw)] p-0" align="start">
                <SessionLabelFilterPanel
                  view={view}
                  facets={facets}
                  multiSource={multiSource}
                  onlyFacetKey={chip.facetKey}
                  onChange={onChange}
                />
              </PopoverContent>
            </Popover>
            <Button
              aria-label={m.session_labels_remove_summary({ summary: chip.text }, { locale })}
              variant="quiet"
              size="icon-xs"
              onClick={chip.onRemove}
            >
              <X />
            </Button>
          </span>
        </Fragment>
      ))}
    </>
  );
}
