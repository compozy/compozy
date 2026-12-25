import { humanizeFilterKey } from "./trigger-filter";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
/**
 * Event vocabulary the editor offers: the four event cards, friendly condition
 * fields, and the click-to-insert detail chips for event and link messages.
 * `memory.consolidated` is intentionally absent (memory-removal).
 */

import {
  availableDataFields,
  ENVELOPE_KEYS,
  filterKeyOptions,
  getEventDef,
} from "./trigger-catalog";
import type { EventDef } from "./trigger-catalog";
import { composeEventId, parseEventSelection, type EventSelection } from "./trigger-event-id";

export type EditorEventCardId = "session.created" | "session.stopped" | "hook.completed" | "ext";

export interface EditorEventCard {
  id: EditorEventCardId;
  label: string;
  description: string;
}

export const EDITOR_EVENT_CARDS = (locale = getLocale()): readonly EditorEventCard[] => [
  {
    id: "session.created",
    label: m.automation_a_session_starts_2({}, { locale }),
    description: m.automation_an_agent_session_begins_in_this_project({}, { locale }),
  },
  {
    id: "session.stopped",
    label: m.automation_a_session_stops_2({}, { locale }),
    description: m.automation_it_finished_was_canceled_or_failed({}, { locale }),
  },
  {
    id: "hook.completed",
    label: m.automation_a_hook_finishes({}, { locale }),
    description: m.automation_a_named_hook_succeeds_or_fails({}, { locale }),
  },
  {
    id: "ext",
    label: m.automation_an_extension_sends_an_event({}, { locale }),
    description: m.automation_a_custom_event_from_an_installed_extension({}, { locale }),
  },
];

/** Runtime event id for a chosen card, keeping the hook/extension parts already typed. */
export function editorEventIdFor(
  card: EditorEventCardId,
  current: EventSelection,
  locale = getLocale()
): string {
  const def = getEventDef(card, locale);
  return composeEventId({
    family: def?.family ?? "fixed",
    catalogId: card,
    hookName: current.hookName,
    extExt: current.extExt,
    extEvent: current.extEvent,
  });
}

/** The event definition behind a start: the webhook definition for links. */
export function editorEventDef(event: string, locale = getLocale()): EventDef | undefined {
  return getEventDef(parseEventSelection(event, locale).catalogId, locale);
}

/** `data.stop_reason` → `Stop reason`; envelope keys keep their own name. */
export function conditionFieldName(path: string, locale = getLocale()): string {
  const bare = humanizeFilterKey(path, locale);
  return bare.charAt(0).toUpperCase() + bare.slice(1);
}

/** Field picker label: the friendly name with its path (`Stop reason (data.stop_reason)`). */
export function conditionFieldLabel(path: string, locale = getLocale()): string {
  return `${conditionFieldName(path, locale)} (${path})`;
}

export function conditionFieldOptions(def: EventDef | undefined): string[] {
  return def ? filterKeyOptions(def) : [...ENVELOPE_KEYS];
}

export interface DetailChip {
  label: string;
  value: string;
}

const PREFERRED_DETAIL_FIELDS = [
  "session_id",
  "agent_name",
  "stop_reason",
  "hook_name",
  "hook_outcome",
  "payload",
  "endpoint_slug",
] as const;
const DETAIL_CHIP_LIMIT = 3;

/**
 * Click-to-insert Go template details for an event or link message:
 * up to three event fields plus the project, which links never have.
 */
export function detailChipsFor(def: EventDef | undefined, locale = getLocale()): DetailChip[] {
  if (!def) return [];
  const fields = availableDataFields(def).map(path => path.replace(/^data\./, ""));
  const preferred = PREFERRED_DETAIL_FIELDS.filter(field => fields.includes(field));
  const picked = (preferred.length > 0 ? preferred : fields).slice(0, DETAIL_CHIP_LIMIT);
  const chips = picked.map(field => ({ label: field, value: `{{ .Data.${field} }}` }));
  return def.family === "webhook"
    ? chips
    : [
        ...chips,
        { label: m.automation_filter_workspace({}, { locale }), value: "{{ .WorkspaceID }}" },
      ];
}
