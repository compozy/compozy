import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import type { Filter, FilterFieldConfig, FilterFieldsConfig } from "@compozy/ui";
import {
  PROJECT_FILTER_FIELD,
  projectFilterChip,
  projectFilterValuesFromChips,
  type ProjectFilterValue,
} from "@/systems/workspace";

import { automationSourceLabel } from "./automation-formatters";
import type { AutomationListTarget } from "./automation-sentence";
import type { AutomationSource } from "../types";

/** One value per facet, operator "is" (Business Rule 4); Project is multi-select. */
export interface AutomationFilterState {
  target: AutomationListTarget | null;
  enabled: boolean | null;
  source: AutomationSource | null;
  loop: string | null;
  /** All projects only: the shared Project filter; empty is every project and User. */
  projects: readonly ProjectFilterValue[];
}

export interface AutomationFilterHandlers {
  onTargetChange: (next: AutomationListTarget | null) => void;
  onEnabledChange: (next: boolean | null) => void;
  onSourceChange: (next: AutomationSource | null) => void;
  onLoopChange: (next: string | null) => void;
  onProjectsChange: (next: readonly ProjectFilterValue[]) => void;
}

export const AUTOMATION_DOES_LABELS = (locale = getLocale()) =>
  ({
    agent: m.automation_ask_an_agent_2({}, { locale }),
    loop: m.automation_start_a_loop({}, { locale }),
  }) as const satisfies Record<AutomationListTarget, string>;

const SOURCE_OPTIONS: AutomationSource[] = ["dynamic", "config", "package"];

/**
 * Facets: Does · Status · Project (All projects only) · Source · Loop. Start
 * views replace the old Event filter; the scope a project or User lists is the
 * destination, so there is no Location facet.
 */
export function buildAutomationFilterFields(
  projectField?: FilterFieldConfig<string> | null,
  locale = getLocale()
): FilterFieldsConfig<string> {
  return [
    {
      key: "target",
      label: m.automation_does({}, { locale }),
      type: "select",
      options: (Object.keys(AUTOMATION_DOES_LABELS(locale)) as AutomationListTarget[]).map(
        value => ({
          value,
          label: AUTOMATION_DOES_LABELS(locale)[value],
        })
      ),
    },
    {
      key: "enabled",
      label: m.automation_status({}, { locale }),
      type: "select",
      options: [
        { value: "true", label: m.automation_on_2({}, { locale }) },
        { value: "false", label: m.automation_off({}, { locale }) },
      ],
    },
    ...(projectField ? [projectField] : []),
    {
      key: "source",
      label: m.automation_source({}, { locale }),
      type: "select",
      options: SOURCE_OPTIONS.map(value => ({
        value,
        label: automationSourceLabel(value, locale),
      })),
    },
    {
      key: "loop",
      label: m.automation_loop({}, { locale }),
      type: "text",
      placeholder: "software-delivery",
    },
  ];
}

function chip(field: keyof AutomationFilterState, value: string): Filter<string> {
  return { id: `automation-filter-${field}`, field, operator: "is", values: [value] };
}

export function automationFiltersToChips(state: AutomationFilterState): Filter<string>[] {
  const chips: Filter<string>[] = [];
  if (state.target) chips.push(chip("target", state.target));
  if (state.enabled !== null) chips.push(chip("enabled", state.enabled ? "true" : "false"));
  const project = projectFilterChip(state.projects);
  if (project) chips.push(project);
  if (state.source) chips.push(chip("source", state.source));
  if (state.loop) chips.push(chip("loop", state.loop));
  return chips;
}

export function applyAutomationFilterChips(
  chips: Filter<string>[],
  handlers: AutomationFilterHandlers
): void {
  const lookup = new Map<string, string | undefined>();
  for (const entry of chips) {
    if (entry.field !== PROJECT_FILTER_FIELD) lookup.set(entry.field, entry.values[0]);
  }
  handlers.onTargetChange(asTarget(lookup.get("target")));
  handlers.onEnabledChange(asEnabled(lookup.get("enabled")));
  handlers.onSourceChange(asSource(lookup.get("source")));
  handlers.onLoopChange(lookup.get("loop")?.trim() || null);
  handlers.onProjectsChange(projectFilterValuesFromChips(chips));
}

function asTarget(value: string | undefined): AutomationListTarget | null {
  return value === "agent" || value === "loop" ? value : null;
}

function asSource(value: string | undefined): AutomationSource | null {
  return value === "config" || value === "package" || value === "dynamic" ? value : null;
}

function asEnabled(value: string | undefined): boolean | null {
  if (value === "true") return true;
  if (value === "false") return false;
  return null;
}
