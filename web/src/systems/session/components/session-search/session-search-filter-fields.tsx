import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_list";
import * as sidebar from "@compozy/i18n/messages/session_sidebar";
import { Icon, type FilterFieldConfig, type FilterOption } from "@compozy/ui";
import {
  Archive,
  Clock,
  FileText,
  FolderGit2,
  MessageSquare,
  SquareTerminal,
  UserRound,
} from "@compozy/ui/icons";

import type { SessionListAgentOption } from "../../hooks/use-session-list-filter-sources";
import {
  SESSION_SEARCH_CHIP_OPERATOR,
  SESSION_SEARCH_DATE_FIELD,
} from "../../lib/session-search-query";
import type { SessionSearchQueryFilter } from "../../types";
import { SessionListAgentOptionMark } from "../session-list/session-list-filter-values";
import { SessionSearchFilterChipValues } from "./session-search-filter-values";

/** A project that a filter can name. */
export interface SessionSearchProjectOption {
  /** What the filter has: a name, or `user` for the sessions outside every project. */
  readonly value: string;
  readonly label: string;
}

export interface SessionSearchFilterSources {
  readonly agents: readonly SessionListAgentOption[];
  readonly projects: readonly SessionSearchProjectOption[];
  /** How the last answer read each filter. */
  readonly statuses: readonly SessionSearchQueryFilter[];
}

function dateLabel(value: string, locale: Locale): string {
  const cut = value.indexOf(":");
  const date = value.slice(cut + 1);
  return value.startsWith("before:")
    ? m.session_list_search_before_date({ date }, { locale })
    : m.session_list_search_after_date({ date }, { locale });
}

/** The filters of a search in menu order. Two values of one filter are alternatives. */
export function sessionSearchFilterFields(
  { agents, projects, statuses }: SessionSearchFilterSources,
  locale: Locale
): FilterFieldConfig<string>[] {
  const shared = (field: string) => ({
    key: field,
    operators: [
      { value: SESSION_SEARCH_CHIP_OPERATOR, label: sidebar.session_sidebar_is({}, { locale }) },
    ],
    defaultOperator: SESSION_SEARCH_CHIP_OPERATOR,
  });
  const listed = (field: string, labelOf?: (value: string) => string) => ({
    ...shared(field),
    customValueRenderer: (values: string[], options: FilterOption<string>[]) => (
      <SessionSearchFilterChipValues
        field={field}
        options={
          labelOf === undefined
            ? options
            : [
                ...options,
                ...values.flatMap(value =>
                  options.some(option => option.value === value)
                    ? []
                    : [{ value, label: labelOf(value) }]
                ),
              ]
        }
        statuses={statuses}
        values={values}
      />
    ),
  });
  return [
    {
      ...listed("from"),
      label: m.session_list_search_written_by({}, { locale }),
      icon: <Icon as={MessageSquare} size="sm" />,
      type: "multiselect",
      options: [
        { value: "me", label: m.session_list_search_by_me({}, { locale }) },
        { value: "agent", label: m.session_list_search_by_an_agent({}, { locale }) },
      ],
    },
    {
      ...listed("project"),
      label: sidebar.session_sidebar_project({}, { locale }),
      icon: <Icon as={FolderGit2} size="sm" />,
      type: "multiselect",
      searchable: true,
      options: projects.map(({ value, label }) => ({ value, label })),
    },
    {
      ...listed("agent"),
      label: sidebar.session_sidebar_agent({}, { locale }),
      icon: <Icon as={UserRound} size="sm" />,
      type: "multiselect",
      searchable: true,
      options: agents.map(agent => ({
        value: agent.name,
        label: agent.label,
        icon: <SessionListAgentOptionMark name={agent.name} />,
      })),
    },
    {
      ...listed(SESSION_SEARCH_DATE_FIELD, value => dateLabel(value, locale)),
      label: m.session_list_search_date({}, { locale }),
      icon: <Icon as={Clock} size="sm" />,
      type: "select",
      options: [
        { value: "after:1d", label: m.session_list_search_last_24_hours({}, { locale }) },
        { value: "after:7d", label: m.session_list_search_last_7_days({}, { locale }) },
        { value: "after:30d", label: m.session_list_search_last_30_days({}, { locale }) },
        { value: "before:30d", label: m.session_list_search_older_than_30_days({}, { locale }) },
      ],
    },
    {
      ...listed("is"),
      label: m.session_list_search_shelf({}, { locale }),
      icon: <Icon as={Archive} size="sm" />,
      type: "multiselect",
      options: [
        { value: "active", label: m.session_list_search_active({}, { locale }) },
        { value: "later", label: m.session_list_later({}, { locale }) },
        { value: "archived", label: m.session_list_archived({}, { locale }) },
      ],
    },
    {
      ...shared("file"),
      label: m.session_list_search_file({}, { locale }),
      icon: <Icon as={FileText} size="sm" />,
      type: "text",
      placeholder: "tokens.css",
    },
    {
      ...shared("cmd"),
      label: m.session_list_search_command({}, { locale }),
      icon: <Icon as={SquareTerminal} size="sm" />,
      type: "text",
      placeholder: "make gate",
    },
  ];
}
