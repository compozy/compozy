import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * The ready triggers: a source that CompozyOS reads on an interval. Both save the event
 * `source.changed` with a template. An extension can add templates: a saved one is shown and kept,
 * and the editor does not create it.
 */

import type { AutomationTrigger } from "../types";
import { humanizeFireWindow } from "./automation-formatters";
import { checkPathValid, isCheckObject } from "./automation-precheck";
import { parseDuration } from "./cron-engine";
import { getEventDef, type EventDef } from "./trigger-catalog";
import { parseEventSelection } from "./trigger-event-id";

export const SOURCE_CHANGED = "source.changed";
/** The extension that reads the issues. */
export const GITHUB_EXTENSION = "forge-github";

export const READY_TRIGGERS = ["file.changed", "github.issue_opened"] as const;
export type ReadyTriggerId = (typeof READY_TRIGGERS)[number];

interface ReadyTriggerSource {
  /** The parameter that names what to read. */
  param: "path" | "repo";
  defaultEvery: string;
  intervals: readonly string[];
}

export const READY_TRIGGER_SOURCES: Record<ReadyTriggerId, ReadyTriggerSource> = {
  "file.changed": { param: "path", defaultEvery: "1m", intervals: ["1m", "5m", "15m", "1h"] },
  "github.issue_opened": {
    param: "repo",
    defaultEvery: "5m",
    intervals: ["5m", "15m", "30m", "1h"],
  },
};

const REPOSITORY = /^[\w.-]+\/[\w.-]+$/;

export type TemplateConfig = Readonly<Record<string, unknown>>;

interface TemplateFields {
  event?: string;
  template_id?: string | null;
  template_config?: unknown;
}

export function readyTriggerOf(input: TemplateFields): ReadyTriggerId | null {
  if (input.event?.trim() !== SOURCE_CHANGED) return null;
  return READY_TRIGGERS.find(id => id === input.template_id) ?? null;
}

export function templateConfig(input: TemplateFields): TemplateConfig {
  return isCheckObject(input.template_config) ? input.template_config : {};
}

function configText(input: TemplateFields, key: string): string {
  const value = templateConfig(input)[key];
  return typeof value === "string" ? value : "";
}

/** The path or the repository that a ready trigger reads. */
export function readyTriggerTarget(input: TemplateFields): string {
  const id = readyTriggerOf(input);
  return id ? configText(input, READY_TRIGGER_SOURCES[id].param) : "";
}

export function readyTriggerEvery(input: TemplateFields): string {
  const id = readyTriggerOf(input);
  return configText(input, "every") || (id ? READY_TRIGGER_SOURCES[id].defaultEvery : "");
}

/** The intervals of a ready trigger. A saved interval that is not in the list stays available. */
export function readyTriggerIntervals(input: TemplateFields): string[] {
  const id = readyTriggerOf(input);
  if (!id) return [];
  const { intervals } = READY_TRIGGER_SOURCES[id];
  const current = readyTriggerEvery(input);
  return intervals.includes(current) ? [...intervals] : [current, ...intervals];
}

const MINUTE_MS = 60_000;

/** `5m` → `5 minutes`. Text that is not a duration stays as it is. */
export function readyTriggerIntervalLabel(every: string, locale = getLocale()): string {
  const duration = parseDuration(every);
  if (!duration || duration < MINUTE_MS || duration % MINUTE_MS !== 0) return every;
  const minutes = duration / MINUTE_MS;
  const hours = minutes % 60 === 0;
  return new Intl.NumberFormat(locale, {
    style: "unit",
    unit: hours ? "hour" : "minute",
    unitDisplay: "long",
  }).format(hours ? minutes / 60 : minutes);
}

/** True when the trigger names a valid source. A template of an extension checks its own values. */
export function templateReady(input: TemplateFields, hasProject: boolean): boolean {
  const id = readyTriggerOf(input);
  const target = readyTriggerTarget(input);
  if (id === "file.changed") return hasProject && checkPathValid(target);
  if (id === "github.issue_opened") return REPOSITORY.test(target);
  return Boolean(input.template_id?.trim());
}

export function readyTriggerLabel(id: ReadyTriggerId, locale = getLocale()): string {
  return id === "file.changed"
    ? m.automation_file_changed({}, { locale })
    : m.automation_new_github_issue({}, { locale });
}

export function readyTriggerDescription(id: ReadyTriggerId, locale = getLocale()): string {
  return id === "file.changed"
    ? m.automation_file_changed_hint({}, { locale })
    : m.automation_new_github_issue_hint({}, { locale });
}

function readyTriggerDef(id: ReadyTriggerId, locale = getLocale()): EventDef {
  const file = id === "file.changed";
  return {
    id,
    family: "fixed",
    icon: file ? "file" : "github",
    label: readyTriggerLabel(id, locale),
    description: readyTriggerDescription(id, locale),
    fields: (file ? ["path", "change"] : ["number", "title", "author", "labels", "url"]).map(
      field => `data.${field}`
    ),
    sample: {
      kind: SOURCE_CHANGED,
      scope: "workspace",
      workspace_id: "",
      source: "observer",
      data: file
        ? { path: "notes/a.md", change: "modified" }
        : {
            number: "1",
            title: "Crash",
            author: "sam",
            labels: "bug",
            url: "https://github.com/example/repo/issues/1",
          },
    },
  };
}

/** The event behind a trigger: a ready trigger, or an event of the catalog. */
export function triggerEventDef(
  trigger: TemplateFields,
  locale = getLocale()
): EventDef | undefined {
  const id = readyTriggerOf(trigger);
  if (id) return readyTriggerDef(id, locale);
  return getEventDef(parseEventSelection(trigger.event ?? "", locale).catalogId, locale);
}

/** `Looks every 5 minutes in acme/storefront`. */
export function readyTriggerInterval(
  trigger: Pick<AutomationTrigger, "event" | "template_id" | "template_config">,
  locale = getLocale()
): string {
  const interval = humanizeFireWindow(readyTriggerEvery(trigger), locale);
  const source = readyTriggerTarget(trigger);
  return readyTriggerOf(trigger) === "file.changed"
    ? m.automation_looks_every_at_path({ interval, path: source }, { locale })
    : m.automation_looks_every_in_repository({ interval, repository: source }, { locale });
}
