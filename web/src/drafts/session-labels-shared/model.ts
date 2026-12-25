import type { Filter } from "@compozy/ui";
import type { SessionListShelf } from "@/systems/session/lib/session-list-shelf";
import type {
  Catalog,
  Entry,
  Group,
  Label,
  Machine,
  Owner,
} from "@/systems/session/mocks/session-labels.fixtures";
import { computerName } from "@/systems/session/mocks/session-labels.fixtures";

export type { Catalog, Entry, Group, Label, Machine, Owner };
export type Screen = "list" | "kanban" | "settings";
export type Books = Record<Owner, Catalog>;
export type Scope = "all" | Machine;
export type Filters = Filter<string>[];
export type LabelsChange = { label: Label; add: boolean };
export const normalize = (v: string) => v.trim().normalize("NFC").toLowerCase();
export function validateName(name: string, peers: { id: string; name: string }[], id?: string) {
  if (!name.trim()) return "Enter a name.";
  if ([...name.trim()].length > 40) return "Use 40 characters or fewer.";
  if (peers.some(p => p.id !== id && normalize(p.name) === normalize(name)))
    return "That name is already in use.";
  return "";
}
export function validateLabel(label: Label, book: Catalog) {
  const active = book.labels.filter(l => !l.archived);
  return (
    validateName(label.name, active, label.id) ||
    (!/^#[a-f\d]{6}$/i.test(label.color) ? "Enter a six-digit hex color." : "") ||
    (!active.some(x => x.id === label.id) && active.length >= 100
      ? "Archive a label before adding another. This profile has 100 active labels."
      : "")
  );
}
export function groupsOf(book: Catalog) {
  return [...book.groups, { id: "", name: "Ungrouped", mode: "Multiple" } as const];
}
export function ordered(book: Catalog) {
  return groupsOf(book).flatMap(g => book.labels.filter(l => l.group === g.id));
}
export function assigned(row: Entry, book: Catalog) {
  if (row.parent) return [];
  const labelSet = new Set(row.labels);
  return ordered(book).filter(l => labelSet.has(l.id));
}
export function applyChange(ids: string[], { label, add }: LabelsChange, book: Catalog) {
  if (!add) return ids.filter(id => id !== label.id);
  const single = book.groups.some(g => g.id === label.group && g.mode === "Single");
  const replaced = new Set<string>();
  if (single) {
    for (const item of book.labels) {
      if (item.group === label.group) replaced.add(item.id);
    }
  }
  return [...new Set([...ids.filter(id => !replaced.has(id)), label.id])];
}
export function conflicts(book: Catalog, entries: Entry[], owner: Owner) {
  return entries.filter(
    row =>
      row.computer === owner &&
      book.groups.some(
        g =>
          g.mode === "Single" &&
          book.labels.filter(l => l.group === g.id && row.labels.includes(l.id)).length > 1
      )
  );
}
export interface Facet {
  group: Group;
  source: Machine;
  groups: Partial<Record<Machine, string>>;
  options: Choice[];
}
export interface Choice {
  label: Label;
  ids: Partial<Record<Machine, string>>;
  source: Machine;
}
export function facets(books: Books, hosts: readonly Machine[]) {
  const result: Facet[] = [];
  for (const source of hosts) {
    const book = books[source];
    for (const group of groupsOf(book)) {
      let facet = result.find(
        f =>
          Boolean(f.group.id) === Boolean(group.id) &&
          normalize(f.group.name) === normalize(group.name) &&
          f.group.mode === group.mode
      );
      if (!facet) {
        facet = { group, source, groups: {}, options: [] };
        result.push(facet);
      }
      facet.groups[source] = group.id;
      for (const label of book.labels.filter(l => l.group === group.id)) {
        const match = facet.options.find(
          o =>
            !o.label.archived &&
            !label.archived &&
            normalize(o.label.name) === normalize(label.name)
        );
        if (match) match.ids[source] = label.id;
        else facet.options.push({ label, source, ids: { [source]: label.id } });
      }
    }
  }
  for (const f of result)
    f.options.sort((a, b) => Number(Boolean(a.label.archived)) - Number(Boolean(b.label.archived)));
  return result.sort((a, b) => Number(!a.group.id) - Number(!b.group.id));
}
export const facetFor = (all: Facet[], id: string) =>
  all.find(f => new Set(Object.values(f.groups)).has(id));
export function groupText(facet: Facet, all: Facet[]) {
  const sameName = all.some(
    f => f !== facet && normalize(f.group.name) === normalize(facet.group.name)
  );
  return sameName
    ? facet.group.name + " · " + facet.group.mode + " · " + computerName(facet.source)
    : facet.group.name;
}
export function choiceText(o: Choice, merged: boolean) {
  const unique = merged && Object.keys(o.ids).length === 1;
  return [o.label.name, o.label.archived ? "Archived" : "", unique ? computerName(o.source) : ""]
    .filter(Boolean)
    .join(" · ");
}
export const matchesChoice = (row: Entry, option: Choice) =>
  row.labels.includes(option.ids[row.computer] ?? "");
export function rank(row: Entry, group?: Facet) {
  if (!group) return 0;
  const index = group.options.findIndex(o => matchesChoice(row, o));
  return index < 0 ? group.options.length : index;
}
export function matches(row: Entry, all: Facet[], filters: Filters) {
  return filters.every(({ field, operator, values }) => {
    if (field === "empty") return row.labels.length === 0;
    const facet = facetFor(all, field);
    if (!facet) return false;
    const optionIds = new Set(facet.options.flatMap(o => Object.values(o.ids)));
    if (values.some(id => id !== "missing" && !optionIds.has(id))) return false;
    const valueSet = new Set(values);
    const hit = facet.options.some(
      o => Object.values(o.ids).some(id => valueSet.has(id)) && matchesChoice(row, o)
    );
    if (valueSet.has("missing")) return rank(row, facet) === facet.options.length;
    return operator === "is_not" ? !hit : hit;
  });
}

export interface Tree {
  row: Entry;
  children: Tree[];
  context: boolean;
  pin: boolean;
}
export const flatten = (nodes: Tree[]): Tree[] =>
  nodes.flatMap(node => [node, ...flatten(node.children)]);
export function trees(
  rows: Entry[],
  all: Facet[],
  filters: Filters,
  query: string,
  shelf: SessionListShelf,
  board: boolean,
  project: string
) {
  const pinned: Tree[] = [];
  const standard: Tree[] = [];
  const byParent = new Map<string, Entry[]>();
  for (const row of rows)
    if (row.parent) byParent.set(row.parent, [...(byParent.get(row.parent) ?? []), row]);
  function visit(row: Entry, underPin: boolean): Tree[] {
    const pin =
      !board &&
      row.pinned === true &&
      !underPin &&
      row.shelf === "active" &&
      (shelf === "active" || shelf === "pinned");
    const children = (byParent.get(row.id) ?? []).flatMap(child => visit(child, underPin || pin));
    const eligible =
      row.shelf === (shelf === "pinned" ? "active" : shelf) &&
      normalize(row.session.name).includes(normalize(query));
    if (!eligible && !children.length) return [];
    const node = { row, children, context: !eligible, pin };
    if (pin) {
      pinned.push(node);
      return [];
    }
    return [node];
  }
  for (const root of rows) {
    if (
      root.parent ||
      (project && root.session.workspace_id !== project) ||
      !matches(root, all, filters)
    )
      continue;
    standard.push(...visit(root, false));
  }
  return { pinned, standard: shelf === "pinned" ? [] : standard };
}
export function sortThreads(nodes: Tree[], sort: string, groups: Facet[]) {
  const group = facetFor(groups, sort);
  return [...nodes].sort((a, b) => {
    const x = a.row.session,
      y = b.row.session;
    if (sort === "manual") return 0;
    if (sort === "name") return x.name.localeCompare(y.name);
    if (sort === "last_activity") return y.updated_at.localeCompare(x.updated_at);
    if (sort === "attention")
      return Number(y.board_column === "needs_you") - Number(x.board_column === "needs_you");
    return (
      rank(a.row, group) - rank(b.row, group) ||
      y.created_at.localeCompare(x.created_at) ||
      b.row.id.localeCompare(a.row.id)
    );
  });
}
export function sections(nodes: Tree[], group: Facet) {
  const result: Array<{ id: string; option: Choice | undefined; title: string; nodes: Tree[] }> =
    [];
  const list: Array<Choice | undefined> = [...group.options, undefined];
  for (let index = 0; index < list.length; index++) {
    const option = list[index];
    const partNodes = nodes.filter(n => rank(n.row, group) === index);
    if (option?.label.archived && partNodes.length === 0) continue;
    result.push({
      id: option?.label.id ?? "missing",
      option,
      title: option ? choiceText(option, false) : "No " + group.group.name,
      nodes: partNodes,
    });
  }
  return result;
}
export function toggle(keys: string[], key: string) {
  return keys.includes(key) ? keys.filter(k => k !== key) : [...keys, key];
}
