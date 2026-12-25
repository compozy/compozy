import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_sidebar";
/**
 * The session list's Filter facets: one per question a person asks of a long list. Facets AND
 * together; values inside a facet OR. Automation runs is a toggle facet. Model uses the runtime
 * selector's picker, and its provider chips cover the Provider question.
 */
import {
  Blocks,
  Bot,
  FolderGit2,
  ListTree,
  MessageSquare,
  Repeat2,
  Sparkles,
  Tag,
  UserRound,
  Zap,
} from "@compozy/ui/icons";

import { Icon, type FilterFieldConfig } from "@compozy/ui";

import type { SessionListAgentOption } from "../../hooks/use-session-list-filter-sources";
import type { SharedLabelFacet } from "../../lib/session-labels-model";
import type { SessionLabelViewState } from "../../lib/session-labels-types";
import { SESSION_LIST_FILTER_OPERATORS, type SessionListKind } from "../../lib/session-list-filter";
import { SessionLabelFilterPanel } from "../session-labels/session-label-filter";
import {
  SessionListAgentOptionMark,
  SessionListFilterChipValues,
  SessionListModelChipValues,
  SessionListModelFilterPanel,
} from "./session-list-filter-values";

const filterOperators = (locale: Locale) => [
  {
    value: SESSION_LIST_FILTER_OPERATORS.is,
    get label() {
      return m.session_sidebar_is({}, { locale });
    },
  },
  {
    value: SESSION_LIST_FILTER_OPERATORS.is_not,
    get label() {
      return m.session_sidebar_is_not({}, { locale });
    },
  },
];

const typeOptions = (
  locale: Locale
): readonly { value: SessionListKind; label: string; icon: typeof Bot }[] => [
  {
    value: "root",
    get label() {
      return m.session_sidebar_started_by_you({}, { locale });
    },
    icon: MessageSquare,
  },
  {
    value: "child",
    get label() {
      return m.session_sidebar_child_session_2({}, { locale });
    },
    icon: ListTree,
  },
  {
    value: "subagent",
    get label() {
      return m.session_sidebar_subagent({}, { locale });
    },
    icon: Bot,
  },
  {
    value: "always_on",
    get label() {
      return m.session_sidebar_always_on({}, { locale });
    },
    icon: Repeat2,
  },
];

const chipValues: FilterFieldConfig<string>["customValueRenderer"] = (values, options) => (
  <SessionListFilterChipValues options={options} values={values} />
);

export interface SessionLabelFilterSource {
  view: SessionLabelViewState;
  facets: readonly SharedLabelFacet[];
  multiSource?: boolean;
  allUnsupported?: boolean;
  onChange: (next: SessionLabelViewState) => void;
  onClear: () => void;
}

export interface SessionListFilterFieldSources {
  agents: readonly SessionListAgentOption[];
  /** The projects a list that spans them offers; `null` leaves Project out. */
  projects: readonly { id: string; name: string }[] | null;
  /** Session labels filter panel source (`_uiux.md` §D). */
  labels?: SessionLabelFilterSource | null;
}

/** The facets, in menu order; Project shows only where the list spans projects. */
export function sessionListFilterFields(
  { agents, projects, labels }: SessionListFilterFieldSources,
  locale: Locale
): FilterFieldConfig<string>[] {
  return [
    ...(labels && !labels.allUnsupported
      ? [
          {
            key: "labels",
            label: m.session_sidebar_labels({}, { locale }),
            icon: <Icon as={Tag} size="sm" />,
            type: "multiselect" as const,
            operators: filterOperators(locale),
            defaultOperator: SESSION_LIST_FILTER_OPERATORS.is,
            menuPopupClassName: "w-[min(320px,94vw)] overflow-hidden p-0",
            options: [],
            optionsRenderer: () => (
              <SessionLabelFilterPanel
                view={labels.view}
                facets={labels.facets}
                multiSource={labels.multiSource}
                onChange={labels.onChange}
              />
            ),
          },
        ]
      : []),
    {
      key: "type",
      label: m.session_sidebar_type({}, { locale }),
      icon: <Icon as={Blocks} size="sm" />,
      type: "multiselect",
      operators: filterOperators(locale),
      defaultOperator: SESSION_LIST_FILTER_OPERATORS.is,
      customValueRenderer: chipValues,
      options: typeOptions(locale).map(option => ({
        value: option.value,
        label: option.label,
        icon: <Icon as={option.icon} size="sm" />,
      })),
    },
    {
      key: "agent",
      label: m.session_sidebar_agent({}, { locale }),
      icon: <Icon as={UserRound} size="sm" />,
      type: "multiselect",
      searchable: true,
      operators: filterOperators(locale),
      defaultOperator: SESSION_LIST_FILTER_OPERATORS.is,
      customValueRenderer: chipValues,
      options: agents.map(agent => ({
        value: agent.name,
        label: agent.label,
        icon: <SessionListAgentOptionMark name={agent.name} />,
      })),
    },
    {
      key: "model",
      label: m.session_sidebar_model({}, { locale }),
      icon: <Icon as={Sparkles} size="sm" />,
      type: "multiselect",
      operators: filterOperators(locale),
      defaultOperator: SESSION_LIST_FILTER_OPERATORS.is,
      customValueRenderer: values => <SessionListModelChipValues values={values} />,
      menuPopupClassName: "w-[min(320px,94vw)] overflow-hidden p-0",
      options: [],
      optionsRenderer: ({ values, onChange }) => (
        <SessionListModelFilterPanel onChange={onChange} values={values} />
      ),
    },
    ...(projects
      ? [
          {
            key: "project",
            label: m.session_sidebar_project({}, { locale }),
            icon: <Icon as={FolderGit2} size="sm" />,
            type: "multiselect" as const,
            searchable: true,
            operators: filterOperators(locale),
            defaultOperator: SESSION_LIST_FILTER_OPERATORS.is,
            customValueRenderer: chipValues,
            options: projects.map(project => ({ value: project.id, label: project.name })),
          },
        ]
      : []),
    {
      key: "automation",
      label: m.session_sidebar_automation_runs({}, { locale }),
      icon: <Icon as={Zap} size="sm" />,
      type: "toggle",
    },
  ];
}
