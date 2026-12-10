/**
 * The session list's Filter: one facet per question a person asks of a long list, each a
 * multi-select with search where the options run long. Facets AND together; values inside a
 * facet OR. "Automation runs" is the former "Show automation runs" checkbox: a toggle facet.
 */
import {
  Blocks,
  Bot,
  Boxes,
  FolderGit2,
  ListTree,
  MessageSquare,
  Repeat2,
  Sparkles,
  UserRound,
  Zap,
} from "@compozy/ui/icons";

import { Icon, type Filter, type FilterFieldConfig } from "@compozy/ui";

import type { SessionPayload } from "@/systems/session/types";

import { AGENTS, MODELS, PROJECTS, PROVIDERS, kindOf, modelOf, providerOf } from "./fixtures";
import { AgentOptionMark, ProviderMark } from "./filter-marks";

export type FacetKey = "type" | "agent" | "model" | "provider" | "project" | "automation";

const IS = { value: "is_any_of", label: "is" };
const IS_NOT = { value: "is_not_any_of", label: "is not" };
const OPERATORS = [IS, IS_NOT];

export const TYPE_OPTIONS = [
  { value: "root", label: "Started by you", icon: MessageSquare },
  { value: "child", label: "Child session", icon: ListTree },
  { value: "subagent", label: "Subagent", icon: Bot },
  { value: "always-on", label: "Always-on", icon: Repeat2 },
] as const;

/** The facets; `project` shows only where the list spans projects. */
export function sessionFilterFields(options: { projects: boolean }): FilterFieldConfig<string>[] {
  return [
    {
      key: "type",
      label: "Type",
      icon: <Icon as={Blocks} size="sm" />,
      type: "multiselect",
      operators: OPERATORS,
      defaultOperator: IS.value,
      options: TYPE_OPTIONS.map(option => ({
        value: option.value,
        label: option.label,
        icon: <Icon as={option.icon} size="sm" />,
      })),
    },
    {
      key: "agent",
      label: "Agent",
      icon: <Icon as={UserRound} size="sm" />,
      type: "multiselect",
      searchable: true,
      operators: OPERATORS,
      defaultOperator: IS.value,
      options: AGENTS.map(agent => ({
        value: agent.name,
        label: agent.label,
        icon: <AgentOptionMark name={agent.name} />,
      })),
    },
    {
      key: "model",
      label: "Model",
      icon: <Icon as={Sparkles} size="sm" />,
      type: "multiselect",
      searchable: true,
      operators: OPERATORS,
      defaultOperator: IS.value,
      options: MODELS.map(model => ({
        value: model.id,
        label: model.label,
        icon: <ProviderMark provider={model.provider} />,
      })),
    },
    {
      key: "provider",
      label: "Provider",
      icon: <Icon as={Boxes} size="sm" />,
      type: "multiselect",
      operators: OPERATORS,
      defaultOperator: IS.value,
      options: PROVIDERS.map(provider => ({
        value: provider.id,
        label: provider.label,
        icon: <ProviderMark provider={provider.id} />,
      })),
    },
    ...(options.projects
      ? [
          {
            key: "project",
            label: "Project",
            icon: <Icon as={FolderGit2} size="sm" />,
            type: "multiselect" as const,
            searchable: true,
            operators: OPERATORS,
            defaultOperator: IS.value,
            options: Object.entries(PROJECTS).map(([id, name]) => ({ value: id, label: name })),
          },
        ]
      : []),
    {
      key: "automation",
      label: "Automation runs",
      icon: <Icon as={Zap} size="sm" />,
      type: "toggle",
    },
  ];
}

function valueOf(session: SessionPayload, field: string): string {
  switch (field) {
    case "type":
      return kindOf(session);
    case "agent":
      return session.agent_name;
    case "model":
      return modelOf(session)?.id ?? "";
    case "provider":
      return providerOf(session);
    case "project":
      return session.workspace_id ?? "";
    default:
      return "";
  }
}

/** A session's own match, ignoring where it sits in a thread. */
export function matchesFilters(session: SessionPayload, filters: readonly Filter<string>[]) {
  const showsAutomation = filters.some(filter => filter.field === "automation");
  if (kindOf(session) === "automation" && !showsAutomation) return false;
  return filters.every(filter => {
    if (filter.field === "automation" || filter.values.length === 0) return true;
    const hit = filter.values.includes(valueOf(session, filter.field));
    return filter.operator === IS_NOT.value ? !hit : hit;
  });
}

/** The filters a person sets: what counts on the toolbar trigger. */
export function activeCount(filters: readonly Filter<string>[]) {
  return filters.filter(filter => filter.field === "automation" || filter.values.length > 0).length;
}

export function chip(
  field: FacetKey,
  values: string[],
  operator: string = IS.value
): Filter<string> {
  return { id: `session-filter-${field}`, field, operator, values };
}
