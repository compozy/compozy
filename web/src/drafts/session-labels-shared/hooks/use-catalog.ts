import { useState } from "react";
import { swatches } from "@/systems/session/mocks/session-labels.fixtures";
import {
  conflicts,
  normalize,
  validateLabel,
  validateName,
  type Catalog,
  type Entry,
  type Group,
  type Label,
} from "../model";
import { useLabels } from "./use-workbench";

type Draft = { kind: "label"; value: Label } | { kind: "group" | "delete"; value: Group };
export type DragItem = { kind: "group" | "label"; id: string };
function initialDraft(scenario: string, book: Catalog): Draft | undefined {
  const area = book.groups.find(g => g.name === "Area");
  const high = book.labels.find(l => l.name === "High");
  if (area && scenario === "conflict") return { kind: "group", value: { ...area, mode: "Single" } };
  if (area && scenario === "delete-group") return { kind: "delete", value: area };
  if (high && scenario === "edit-label") return { kind: "label", value: high };
  if (scenario === "new-group")
    return { kind: "group", value: { id: "", name: "Milestone", mode: "Single" } };
  if (scenario === "validation")
    return { kind: "label", value: { id: "", name: "Release", group: "", color: swatches[0]! } };
  return undefined;
}
function relocate<T extends { id: string }>(items: T[], id: string, before?: string) {
  const item = items.find(i => i.id === id);
  if (!item || id === before) return items;
  const rest = items.filter(i => i.id !== id);
  const pos = rest.findIndex(i => i.id === before);
  rest.splice(pos < 0 ? rest.length : pos, 0, item);
  return rest;
}
export function useCatalog() {
  const { s, patch, set } = useLabels();
  const book = s.books[s.owner];
  const readonly = s.viewer || (s.offline && s.owner.startsWith("omarchy"));
  const scenario = s.owner === "local" ? s.scenario : "";
  const [archived, setArchived] = useState(() =>
    ["archived", "restore-conflict"].includes(scenario)
  );
  const [query, setQuery] = useState("");
  const [draft, setDraft] = useState<Draft | undefined>(() =>
    readonly ? undefined : initialDraft(scenario, book)
  );
  const [error, setError] = useState(
    scenario === "validation"
      ? "That name is already in use."
      : scenario === "restore-conflict"
        ? "Release already exists. Rename the active label before restoring this one."
        : ""
  );
  const [blocked, setBlocked] = useState<Entry[]>(() =>
    scenario === "conflict" && !readonly
      ? conflicts(
          { ...book, groups: book.groups.map(g => ({ ...g, mode: "Single" })) },
          s.rows,
          s.owner
        )
      : []
  );
  const [stale, setStale] = useState(scenario === "stale");
  const [saving, setSaving] = useState(false);
  const [drag, setDrag] = useState<DragItem>();
  const [over, setOver] = useState<string>();
  const [focus, setFocus] = useState("");
  const shown = book.labels.filter(l => !!l.archived === archived);
  const filtered = shown.filter(l =>
    normalize(
      l.name + " " + (book.groups.find(g => g.id === l.group)?.name ?? "Ungrouped")
    ).includes(normalize(query))
  );
  function edit(next?: Draft) {
    setError("");
    setBlocked([]);
    setDraft(next);
    if (next) setFocus(document.activeElement?.id ?? "");
  }
  function create(group = "") {
    edit({
      kind: "label",
      value: { id: "", name: "", color: swatches[book.labels.length % swatches.length]!, group },
    });
  }
  function reload() {
    const groups = book.groups.map(g =>
      g.name === "Priority" ? { ...g, name: "Release priority" } : g
    );
    patch({
      books: { ...s.books, [s.owner]: { ...book, groups } },
      scenario: "recovered",
      notice: { text: "Loaded the latest labels." },
    });
    setStale(false);
    edit();
  }
  function save(next: Catalog, focusId?: string, message?: string) {
    if (readonly || saving || stale) return;
    const collisions = conflicts(next, s.rows, s.owner);
    if (collisions.length) {
      setBlocked(collisions);
      return;
    }
    const invalidSet = new Set<string>();
    const removedSet = new Set<string>();
    for (const g of book.groups) {
      if (!next.groups.some(x => x.id === g.id && x.mode === "Single")) invalidSet.add(g.id);
      if (!next.groups.some(x => x.id === g.id)) removedSet.add(g.id);
    }
    const axes =
      [s.columns, s.groupBy, s.lanes].some(id => invalidSet.has(id)) || removedSet.has(s.sort);
    const changedName =
      book.labels.some(l => next.labels.some(n => n.id === l.id && n.name !== l.name)) ||
      book.groups.some(g => next.groups.some(n => n.id === g.id && n.name !== g.name));
    const invalidFilter = s.filters.some(f => {
      const valueSet = new Set(f.values);
      return (
        removedSet.has(f.field) || next.labels.some(l => valueSet.has(l.id) && f.field !== l.group)
      );
    });
    const note = invalidFilter
      ? "The group changed. Review your label filters in Sessions."
      : axes
        ? "The group changed. Affected views returned to their defaults."
        : changedName && s.scope === "all"
          ? "Names changed. Matches across computers may have changed."
          : message;
    setSaving(true);
    window.setTimeout(() => {
      set(current => {
        if (
          current.books[s.owner] !== book ||
          current.viewer ||
          (current.offline && s.owner.startsWith("omarchy"))
        )
          return { ...current, notice: { text: "The catalog changed. Reload and try again." } };
        return {
          ...current,
          books: { ...current.books, [s.owner]: next },
          scenario: "recovered",
          columns: invalidSet.has(current.columns) ? "status" : current.columns,
          groupBy: invalidSet.has(current.groupBy) ? "none" : current.groupBy,
          lanes: invalidSet.has(current.lanes) ? "none" : current.lanes,
          sort: removedSet.has(current.sort) ? "created" : current.sort,
          notice: note ? { text: note } : undefined,
        };
      });
      setSaving(false);
      edit();
      requestAnimationFrame(() => {
        (
          document.getElementById("edit-" + focusId) ??
          document.getElementById(focus) ??
          document.getElementById("catalog-search")
        )?.focus();
      });
    }, 230);
  }
  function submit() {
    if (!draft) return;
    const { id, name } = draft.value;
    const nextId = id || crypto.randomUUID();
    if (draft.kind === "delete") {
      const kept: Label[] = [];
      const loose: Label[] = [];
      for (const l of book.labels) {
        if (l.group === id) loose.push({ ...l, group: "" });
        else kept.push(l);
      }
      save(
        { groups: book.groups.filter(g => g.id !== id), labels: [...kept, ...loose] },
        undefined,
        "Group deleted. Its labels are now ungrouped."
      );
    } else if (draft.kind === "group") {
      const issue =
        validateName(name, book.groups, id) ||
        (!id && book.groups.length >= 20 ? "This profile already has 20 groups." : "");
      if (issue) {
        setError(issue);
        return;
      }
      const group = { ...draft.value, id: nextId, name: name.trim() };
      save(
        {
          ...book,
          groups: id ? book.groups.map(g => (g.id === id ? group : g)) : [...book.groups, group],
        },
        nextId
      );
    } else if (draft.kind === "label") {
      const issue = validateLabel(draft.value, book);
      if (issue) {
        setError(issue);
        return;
      }
      const label: Label = { ...draft.value, name: name.trim(), id: nextId };
      const existing = book.labels.find(l => l.id === id);
      const labels =
        existing && existing.group === label.group
          ? book.labels.map(l => (l.id === id ? label : l))
          : [...book.labels.filter(l => l.id !== id), label];
      save({ ...book, labels }, nextId);
    }
  }
  function archive(label: Label) {
    const issue = label.archived ? validateLabel(label, book) : "";
    if (issue) {
      setError(label.name + " could not be restored. " + issue);
      return;
    }
    save(
      {
        ...book,
        labels: book.labels.map(l => (l === label ? { ...l, archived: !l.archived } : l)),
      },
      undefined,
      label.name + (label.archived ? " restored." : " archived. Existing sessions keep this label.")
    );
  }
  function move(item: DragItem, group: string, before?: string) {
    setDrag(undefined);
    setOver(undefined);
    if (item.kind === "group") {
      save({ ...book, groups: relocate(book.groups, item.id, before) }, item.id);
      return;
    }
    const label = book.labels.find(l => l.id === item.id);
    if (!label || label.archived) return;
    const updated = { ...label, group };
    const next = {
      ...book,
      labels: relocate(
        book.labels.map(l => (l === label ? updated : l)),
        item.id,
        before
      ),
    };
    if (conflicts(next, s.rows, s.owner).length) setDraft({ kind: "label", value: updated });
    save(next, item.id);
  }
  function step(item: DragItem, amount: number, group = "") {
    const siblings =
      item.kind === "group"
        ? book.groups
        : book.labels.filter(l => !l.archived && l.group === group);
    const i = siblings.findIndex(l => l.id === item.id);
    if (i + amount < 0 || i + amount >= siblings.length) return;
    move(item, group, siblings[i + (amount > 0 ? 2 : -1)]?.id);
  }
  function resolve(row: Entry) {
    if (row.parent) return;
    patch({
      screen: "list",
      scope: row.computer,
      current: row.id,
      query: "",
      project: "",
      filters: [],
      shelf: row.shelf,
      picks: [row.id],
      selected: [],
      focusSession: false,
      scenario: "recovered",
    });
  }
  return {
    book,
    readonly,
    archived,
    setArchived,
    query,
    setQuery,
    draft,
    edit,
    create,
    error,
    setError,
    blocked,
    stale,
    reload,
    saving,
    submit,
    archive,
    drag,
    setDrag,
    over,
    setOver,
    move,
    step,
    filtered,
    resolve,
  };
}
export type Manager = ReturnType<typeof useCatalog>;
