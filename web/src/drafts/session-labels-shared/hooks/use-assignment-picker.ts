import { useRef, useState } from "react";
import { swatches } from "@/systems/session/mocks/session-labels.fixtures";
import { useMediaQuery } from "../../always-on-agents-shared/hooks/use-media-query";
import {
  applyChange,
  matches,
  normalize,
  validateLabel,
  type Label,
  type LabelsChange,
} from "../model";
import { useLabels } from "./use-workbench";

export function useAssignmentPicker() {
  const { s, patch, targets, settings, groups } = useLabels();
  const phone = useMediaQuery("(max-width: 639.98px)");
  const first = targets[0];
  const bulk = s.selected.length > 0;
  const host = first?.computer ?? "local";
  const book = s.books[host];
  const search = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [announcement, setAnnouncement] = useState("");
  const [changes, setChanges] = useState<LabelsChange[]>([]);
  const [failure, setFailure] = useState<
    { id: string; changes: LabelsChange[]; text: string } | undefined
  >(() => {
    const high = book.labels.find(l => l.id === "local-high");
    if (s.scenario === "bulk-failure" && high && targets.some(t => t.id === "docs")) {
      return {
        id: "docs",
        changes: [{ label: high, add: true }],
        text: "Fix login updated. Update docs changed in another window.",
      };
    }
    return undefined;
  });
  const [error, setError] = useState("");
  const [draft, setDraft] = useState<Label | undefined>(() =>
    s.scenario === "create-failure"
      ? { id: "", name: "Regression", color: swatches[0]!, group: "" }
      : undefined
  );
  const close = () =>
    patch({ picks: [], fromMark: false, ...(failure ? { scenario: "recovered" } : {}) });
  const valid = Boolean(first && !targets.some(r => r.computer !== host));
  const requested = s.picks.length;
  const anchor = () => {
    if (!first) return null;
    if (bulk) return document.getElementById("bulk-labels");
    const mark = s.fromMark ? document.getElementById("marks-" + first.id) : null;
    return mark ?? document.getElementById("more-" + first.id);
  };
  const preview = (ids: string[], edits: LabelsChange[], catalog = book) =>
    edits.reduce((acc, edit) => applyChange(acc, edit, catalog), ids);
  const onRow = targets.map(r => preview(r.labels, changes));
  const members = (id: string) => onRow.filter(ids => ids.includes(id)).length;
  const all = (id: string) => members(id) === targets.length;
  const mixed = (id: string) => members(id) > 0 && !all(id);
  const replacedGroups =
    bulk && changes.length
      ? book.groups.filter(group => {
          if (group.mode !== "Single") return false;
          const options = book.labels.filter(label => label.group === group.id);
          return targets.some((row, i) => {
            const beforeSet = new Set(row.labels);
            const afterSet = new Set(onRow[i] ?? []);
            const before = options.find(label => beforeSet.has(label.id));
            const after = options.find(label => afterSet.has(label.id));
            return before && after && before.id !== after.id;
          });
        })
      : [];

  function apply(edits: LabelsChange[], catalog = book, created?: Label, retry?: string) {
    if (!first) return;
    const failed = !retry && created && s.scenario === "create-failure" ? first.id : undefined;
    const targetIds = new Set(targets.map(t => t.id));
    const rows = s.rows.map(row =>
      row.id === failed || !targetIds.has(row.id) || (retry && row.id !== retry)
        ? row
        : { ...row, labels: preview(row.labels, edits, catalog) }
    );
    const last = edits.at(-1);
    const firstLabels = new Set(first.labels);
    const replaced =
      last?.add && catalog.groups.some(g => g.id === last.label.group && g.mode === "Single")
        ? catalog.labels.find(
            l => l.group === last.label.group && l.id !== last.label.id && firstLabels.has(l.id)
          )
        : undefined;
    const message = bulk
      ? "Labels updated."
      : last
        ? replaced
          ? last.label.name + " replaced " + replaced.name + "."
          : last.label.name + (last.add ? " added." : " removed.")
        : "";
    const hidden = rows.some(row => row.id === first.id && !matches(row, groups, s.filters));
    if (hidden) requestAnimationFrame(() => document.getElementById("session-search")?.focus());
    setAnnouncement(message);
    patch({
      rows,
      books: { ...s.books, [host]: catalog },
      ...(failed || retry ? { scenario: "recovered" } : {}),
      ...(hidden
        ? { picks: [], fromMark: false, notice: { text: message + " Hidden by your filters." } }
        : {}),
      ...(bulk && !failed ? { picks: [], selected: [], notice: { text: message } } : {}),
    });
    if (failed && created)
      setFailure({
        id: failed,
        changes: edits,
        text: created.name + " was created but could not be applied to " + first.session.name + ".",
      });
    else setFailure(undefined);
    setChanges([]);
  }

  function change(edits: LabelsChange[]) {
    if (failure && bulk) return;
    if (bulk) setChanges([...changes, ...edits]);
    else apply(edits);
  }

  function create() {
    if (!draft) return;
    const issue = validateLabel(draft, book);
    if (issue) {
      setError(issue);
      return;
    }
    const label = { ...draft, id: crypto.randomUUID(), name: draft.name.trim() };
    const next = { ...book, labels: [...book.labels, label] };
    apply([{ label, add: true }], next, label);
    setDraft(undefined);
    setQuery("");
    setError("");
  }

  const visible = book.labels.filter(
    l => (!l.archived || members(l.id) > 0) && normalize(l.name).includes(normalize(query))
  );
  const canCreate =
    !bulk && !book.labels.some(l => !l.archived && normalize(l.name) === normalize(query));
  const begin = () => setDraft({ id: "", name: query.trim(), color: swatches[0]!, group: "" });

  return {
    s,
    valid,
    first,
    bulk,
    host,
    book,
    phone,
    targets,
    settings,
    search,
    query,
    setQuery,
    announcement,
    changes,
    failure,
    error,
    setError,
    draft,
    setDraft,
    close,
    requested,
    anchor,
    members,
    all,
    mixed,
    replacedGroups,
    apply,
    change,
    create,
    visible,
    canCreate,
    begin,
  };
}
