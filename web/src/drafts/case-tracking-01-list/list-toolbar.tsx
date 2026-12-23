/** Search, filters, the total and the view options. The switch of Activity is above them. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { Bot, CircleDot, Clock, FolderOpen, ListFilter, Radar } from "@compozy/ui/icons";
import type { RefObject } from "react";

import {
  Button,
  Filters,
  FiltersWithSearch,
  ListingToolbar,
  Pill,
  type FilterFieldsConfig,
} from "@compozy/ui";

import { ActivitySwitch } from "../case-tracking-shared/activity-switch";
import { AGENTS } from "../case-tracking-shared/fixtures/agents";
import { PROJECTS, SOURCES } from "../case-tracking-shared/fixtures/cases";
import { number, plural } from "../case-tracking-shared/format";
import { caseStateLabel } from "../case-tracking-shared/labels";
import type { CaseState } from "../case-tracking-shared/model";
import { NO_WORK } from "./query";
import type { CaseListModel } from "./use-case-list";
import { ViewOptions } from "./view-options";

const STATES: readonly CaseState[] = [
  "needs_operator",
  "stalled",
  "in_progress",
  "failed",
  "regressed",
  "delivered",
  "resolved",
  "no_action",
  "settled",
  "unknown",
];

const entries = (names: Readonly<Record<string, string>>) =>
  Object.entries(names).map(([value, label]) => ({ value, label }));

function fieldsOf(locale: Locale): FilterFieldsConfig<string> {
  return [
    {
      key: "state",
      label: m.cases_field_state({}, { locale }),
      icon: <CircleDot aria-hidden="true" />,
      type: "multiselect",
      options: [
        ...STATES.map(value => ({ value, label: caseStateLabel(value, locale) })),
        { value: NO_WORK, label: m.cases_no_work_state({}, { locale }) },
      ],
    },
    {
      key: "source",
      label: m.cases_field_source({}, { locale }),
      icon: <Radar aria-hidden="true" />,
      type: "multiselect",
      options: SOURCES.map(value => ({ value, label: value })),
    },
    {
      key: "agent",
      label: m.cases_field_agent({}, { locale }),
      icon: <Bot aria-hidden="true" />,
      type: "multiselect",
      options: entries(AGENTS),
    },
    {
      key: "project",
      label: m.cases_field_project({}, { locale }),
      icon: <FolderOpen aria-hidden="true" />,
      type: "multiselect",
      options: entries(PROJECTS),
    },
    {
      key: "time",
      label: m.cases_field_time({}, { locale }),
      icon: <Clock aria-hidden="true" />,
      type: "select",
      options: [
        { value: "day", label: m.cases_time_day({}, { locale }) },
        { value: "week", label: m.cases_time_week({}, { locale }) },
        { value: "month", label: m.cases_time_month({}, { locale }) },
      ],
    },
  ];
}

export function ListToolbar({
  model,
  searchRef,
  optionsOpen,
  totalKnown,
}: {
  model: CaseListModel;
  searchRef: RefObject<HTMLInputElement | null>;
  optionsOpen: boolean;
  /** While the first read is open or failed, nobody knows how many cases there are. */
  totalKnown: boolean;
}) {
  const locale = useLocale();
  const { filters, result } = model;
  const fields = fieldsOf(locale);
  const active = filters.length;
  const search = m.cases_search({}, { locale });
  return (
    <div className="flex min-w-0 flex-col gap-3">
      <ActivitySwitch view="cases" />
      <ListingToolbar className="w-full min-w-0 gap-x-2 gap-y-2">
        <ListingToolbar.Leading className="min-w-0 basis-56 gap-1.5">
          <ListingToolbar.Search
            aria-label={search}
            containerClassName="max-w-80 min-w-0 grow"
            onChange={model.setText}
            placeholder={search}
            ref={searchRef}
            value={model.text}
          />
          <ListingToolbar.Filters>
            <FiltersWithSearch<string>
              allowMultiple={false}
              fields={fields}
              filters={filters}
              onChange={model.setFilters}
              showChips={false}
              size="sm"
              trigger={
                <Button
                  aria-label={
                    active > 0
                      ? m.cases_filters_count({ count: number(active, locale) }, { locale })
                      : m.cases_filter({}, { locale })
                  }
                  size="sm"
                  type="button"
                  variant="quiet"
                >
                  <ListFilter aria-hidden="true" />
                  <span className="@max-md/listing-toolbar:sr-only">
                    {m.cases_filter({}, { locale })}
                  </span>
                  <Pill.Count count={active} />
                </Button>
              }
            />
          </ListingToolbar.Filters>
        </ListingToolbar.Leading>
        <ListingToolbar.Trailing className="ml-auto gap-2">
          <span className="text-xs text-muted-foreground tabular-nums" role="status">
            {totalKnown
              ? plural(result.total, m.cases_list_total_one, m.cases_list_total_other, locale)
              : null}
          </span>
          <ViewOptions defaultOpen={optionsOpen} model={model} />
        </ListingToolbar.Trailing>
        {active > 0 ? (
          <ListingToolbar.Filters className="min-w-0 basis-full flex-wrap gap-1.5 @max-md/listing-toolbar:hidden">
            <Filters<string>
              allowMultiple={false}
              className="contents"
              fields={fields}
              filters={filters}
              onChange={model.setFilters}
              showMenu={false}
              size="sm"
            />
            <Button onClick={model.clear} size="sm" type="button" variant="quiet">
              {m.cases_clear_filters({}, { locale })}
            </Button>
          </ListingToolbar.Filters>
        ) : null}
      </ListingToolbar>
    </div>
  );
}
