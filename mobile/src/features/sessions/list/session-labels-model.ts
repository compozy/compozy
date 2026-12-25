import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_list";

import type {
  SessionLabel,
  SessionLabelCatalog,
  SessionLabelChange,
  SessionLabels,
} from "@/data/session-actions";

import { normalized } from "./session-list-filter";

export interface LabelSection {
  id: string;
  /** Null for the labels outside every group, when there is no group to tell them from. */
  title: string | null;
  /** A session can have only one label of the group. */
  single: boolean;
  labels: SessionLabel[];
}

const SINGLE = "single";
const UNGROUPED = "ungrouped";

/** The groups in their order, then the other labels. A search keeps only the names that match. */
export function labelSections(
  { groups, labels }: SessionLabelCatalog,
  assigned: ReadonlySet<string>,
  search: string,
  locale: Locale
): LabelSection[] {
  const words = normalized(search.trim());
  const shown = labels
    // An archived label cannot go on a session, but it can come off one.
    .filter(label => !label.archived || assigned.has(label.id))
    .filter(label => normalized(label.name).includes(words))
    .sort((left, right) => left.position - right.position);
  const known = new Set(groups.map(group => group.id));
  const sections: LabelSection[] = [
    ...[...groups]
      .sort((left, right) => left.position - right.position)
      .map(group => ({
        id: group.id,
        title: group.name,
        single: group.mode === SINGLE,
        labels: shown.filter(label => label.group_id === group.id),
      })),
    {
      id: UNGROUPED,
      title: groups.length > 0 ? m.mobile_list_ungrouped({}, { locale }) : null,
      single: false,
      labels: shown.filter(label => !label.group_id || !known.has(label.group_id)),
    },
  ];
  return sections.filter(section => section.labels.length > 0);
}

/** The labels after a tap. A single group replaces its label. */
export function toggledLabels(
  { groups, labels }: SessionLabelCatalog,
  assigned: ReadonlySet<string>,
  label: SessionLabel
): ReadonlySet<string> {
  const next = new Set(assigned);
  if (next.delete(label.id)) return next;
  const single = groups.some(group => group.id === label.group_id && group.mode === SINGLE);
  if (single) {
    for (const other of labels) if (other.group_id === label.group_id) next.delete(other.id);
  }
  return next.add(label.id);
}

/** The request that turns the labels of the computer into `next`. */
export function labelChange(
  catalog: SessionLabelCatalog,
  assigned: SessionLabels,
  next: ReadonlySet<string>
): SessionLabelChange {
  const before = new Set(assigned.label_ids);
  const add = [...next].filter(id => !before.has(id));
  const remove = assigned.label_ids.filter(id => !next.has(id));
  return {
    expected_revision: assigned.revision,
    catalog_revision: catalog.revision,
    ...(add.length > 0 ? { add } : {}),
    ...(remove.length > 0 ? { remove } : {}),
  };
}
