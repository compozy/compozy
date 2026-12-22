import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import type { SessionLabel } from "@/data/session-actions";

import type { ComputerSessions } from "./session-list-model";
import { labelGroupKey } from "./session-view";

/** One label for every computer that has it. */
export interface SharedLabel {
  key: string;
  name: string;
  color: string;
  archived: boolean;
}

/** One label group for every computer that has it, with its labels in the order of the catalog. */
export interface SharedLabelGroup {
  key: string;
  title: string;
  labels: SharedLabel[];
}

/** A label of a session. `group` is the key of its group, or null for a label outside every one. */
export interface SessionRowLabel extends SharedLabel {
  group: string | null;
  position: number;
}

/** One key for the same label on every computer. */
export const labelKey = (label: Pick<SessionLabel, "name" | "name_key">) =>
  label.name_key || label.name.toLowerCase();

const byPosition = (left: { position: number }, right: { position: number }) =>
  left.position - right.position;

const sharedLabel = (label: SessionLabel): SharedLabel => ({
  key: labelKey(label),
  name: label.name,
  color: label.color,
  archived: label.archived,
});

/** The labels of a session with the keys that hold on every computer. */
export function rowLabels(
  labels: readonly SessionLabel[] | null | undefined,
  { labelCatalog }: Pick<ComputerSessions, "labelCatalog">
): SessionRowLabel[] {
  if (!labels?.length) return [];
  const groups = new Map(labelCatalog?.groups.map(group => [group.id, labelGroupKey(group)]));
  return labels.map(label => ({
    ...sharedLabel(label),
    group: (label.group_id && groups.get(label.group_id)) || null,
    position: label.position,
  }));
}

/** The groups of the computers. The first computer that has a group sets its place. */
export function sharedLabelGroups(
  computers: readonly Pick<ComputerSessions, "labelCatalog">[],
  locale: Locale
): SharedLabelGroup[] {
  const shared = new Map<
    string,
    { name: string; mode: string; labels: Map<string, SharedLabel> }
  >();
  for (const { labelCatalog } of computers) {
    if (!labelCatalog) continue;
    const { groups, labels } = labelCatalog;
    const sorted = [...labels].filter(label => !label.archived).sort(byPosition);
    for (const group of [...groups].sort(byPosition)) {
      const key = labelGroupKey(group);
      const known = shared.get(key) ?? { name: group.name, mode: group.mode, labels: new Map() };
      shared.set(key, known);
      for (const label of sorted) {
        if (label.group_id !== group.id || known.labels.has(labelKey(label))) continue;
        known.labels.set(labelKey(label), sharedLabel(label));
      }
    }
  }
  const names = [...shared.values()].map(({ name }) => name.toLowerCase());
  return [...shared].map(([key, { name, mode, labels }]) => {
    // A single and a multiple group can have one name. The mode then tells them apart.
    const twin = names.filter(other => other === name.toLowerCase()).length > 1;
    const word =
      mode === "single"
        ? m.mobile_list_single({}, { locale })
        : m.mobile_list_multiple({}, { locale });
    return { key, title: twin ? `${name} · ${word}` : name, labels: [...labels.values()] };
  });
}

const placeKey = (group: string, label: string) => `${group}\n${label}`;

/**
 * The labels of a session in the order that every computer shares. Each computer can have another
 * order, so its own positions do not compare with those of the others.
 */
export function sharedLabelOrder(computers: readonly ComputerSessions[], locale: Locale) {
  const places = new Map(
    sharedLabelGroups(computers, locale).flatMap(group =>
      group.labels.map((label, place) => [placeKey(group.key, label.key), place] as const)
    )
  );
  return (labels: SessionRowLabel[]): SessionRowLabel[] =>
    labels.map(label => {
      const place = label.group === null ? undefined : places.get(placeKey(label.group, label.key));
      return place === undefined ? label : { ...label, position: place };
    });
}

/** The labels that belong to no group, from the catalogs and from the loaded sessions. */
export function ungroupedLabels(computers: readonly ComputerSessions[]): SharedLabel[] {
  const found = new Map<string, SharedLabel>();
  for (const entry of computers) {
    const labels = [
      ...(entry.labelCatalog?.labels ?? []),
      ...entry.sessions.flatMap(session => session.session_labels ?? []),
    ];
    for (const label of rowLabels(labels, entry)) {
      if (label.group !== null || label.archived || found.has(label.key)) continue;
      const { key, name, color, archived } = label;
      found.set(key, { key, name, color, archived });
    }
  }
  return [...found.values()];
}
