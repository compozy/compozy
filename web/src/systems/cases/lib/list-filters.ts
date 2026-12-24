/** The filters of the list, spoken through the shared `Filters` primitive. The address owns them. */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import type { Filter, FilterFieldsConfig, FilterOption } from "@compozy/ui";

import { CASE_STATES, type CaseSummary } from "../types";
import type { CaseListSearch, CasePeriod } from "./case-search";
import { agentRefText, caseStateLabel } from "./labels";

export interface FilterChoices {
  /** Projects of this computer, in switcher order. */
  projects: ReadonlyArray<{ id: string; name: string }>;
  /** Rows read so far: the daemon has no list of sources or agents for a filter yet. */
  rows: readonly CaseSummary[];
  /** Every profile is on screen, so one of them can be chosen. */
  aggregate: boolean;
}

type MultiKey = "state" | "source" | "agent" | "project";
const MULTI: readonly MultiKey[] = ["state", "source", "agent", "project"];
const PERIODS: readonly CasePeriod[] = ["day", "week", "month"];

/** The daemon narrows to the chosen values and nothing else, so no other operator is offered. */
const isAnyOf = (locale: Locale) => [
  { value: "is_any_of", label: m.cases_op_is_any_of({}, { locale }) },
];
const is = (locale: Locale) => [{ value: "is", label: m.cases_op_is({}, { locale }) }];

/** Options seen on the rows, with every chosen value kept even when no row carries it now. */
function seen(
  pairs: ReadonlyArray<readonly [string, string]>,
  chosen: readonly string[] | undefined
): FilterOption<string>[] {
  const labels = new Map(pairs);
  for (const value of chosen ?? []) if (!labels.has(value)) labels.set(value, value);
  return [...labels].map(([value, label]) => ({ value, label }));
}

export function caseFilterFields(
  search: CaseListSearch,
  { projects, rows, aggregate }: FilterChoices,
  locale: Locale
): FilterFieldsConfig<string> {
  const multi = {
    type: "multiselect",
    searchable: true,
    operators: isAnyOf(locale),
    defaultOperator: "is_any_of",
  } as const;
  return [
    {
      ...multi,
      key: "state",
      label: m.cases_field_state({}, { locale }),
      options: CASE_STATES.map(value => ({ value, label: caseStateLabel(value, locale) })),
    },
    {
      ...multi,
      key: "source",
      label: m.cases_field_source({}, { locale }),
      options: seen(
        rows.flatMap(row =>
          row.origin.accessible && row.origin.source_id
            ? [[row.origin.source_id, row.origin.label || row.origin.source_id] as const]
            : []
        ),
        search.source
      ),
    },
    {
      ...multi,
      key: "agent",
      label: m.cases_field_agent({}, { locale }),
      options: seen(
        rows.flatMap(row =>
          row.last_agent
            ? [
                [
                  row.last_agent.agent_name,
                  agentRefText({ agent_name: row.last_agent.agent_name }, locale),
                ] as const,
              ]
            : []
        ),
        search.agent
      ),
    },
    {
      ...multi,
      key: "project",
      label: m.cases_field_project({}, { locale }),
      options: seen(
        projects.map(project => [project.id, project.name] as const),
        search.project
      ),
    },
    {
      key: "period",
      label: m.cases_field_time({}, { locale }),
      type: "select",
      operators: is(locale),
      defaultOperator: "is",
      options: [
        { value: "day", label: m.cases_time_day({}, { locale }) },
        { value: "week", label: m.cases_time_week({}, { locale }) },
        { value: "month", label: m.cases_time_month({}, { locale }) },
      ],
    },
    ...(aggregate
      ? [
          {
            key: "profile",
            label: m.cases_field_profile({}, { locale }),
            type: "select" as const,
            operators: is(locale),
            defaultOperator: "is",
            options: seen(
              rows.flatMap(({ profile_name: name }) => (name ? [[name, name] as const] : [])),
              search.profile ? [search.profile] : undefined
            ),
          },
        ]
      : []),
    ...(search.session
      ? [
          {
            key: "session",
            label: m.cases_field_session({}, { locale }),
            type: "select" as const,
            operators: is(locale),
            defaultOperator: "is",
            options: [{ value: search.session, label: search.session }],
          },
        ]
      : []),
  ];
}

/** One chip per field, so each active filter is removable on its own. */
export function caseFilterChips(search: CaseListSearch): Filter<string>[] {
  return [
    ...MULTI.flatMap(key => {
      const values = search[key];
      return values ? [{ id: key, field: key, operator: "is_any_of", values: [...values] }] : [];
    }),
    ...(search.period
      ? [{ id: "period", field: "period", operator: "is", values: [search.period] }]
      : []),
    ...(search.session
      ? [{ id: "session", field: "session", operator: "is", values: [search.session] }]
      : []),
    ...(search.profile
      ? [{ id: "profile", field: "profile", operator: "is", values: [search.profile] }]
      : []),
  ];
}

/** The address after a filter change. Search text and the no-work choice stay. */
export function searchFromChips(
  filters: readonly Filter<string>[],
  current: CaseListSearch
): CaseListSearch {
  const next: CaseListSearch = {
    ...(current.q ? { q: current.q } : {}),
    ...(current.stage ? { stage: current.stage } : {}),
  };
  for (const filter of filters) {
    const values = filter.values.filter(Boolean);
    if (values.length === 0) continue;
    if ((MULTI as readonly string[]).includes(filter.field)) {
      next[filter.field as MultiKey] = [
        ...new Set([...(next[filter.field as MultiKey] ?? []), ...values]),
      ];
    } else if (filter.field === "period") {
      const period = PERIODS.find(item => item === values[0]);
      if (period) next.period = period;
    } else if (filter.field === "session") {
      next.session = values[0];
    } else if (filter.field === "profile") {
      next.profile = values[0];
    }
  }
  return next;
}
