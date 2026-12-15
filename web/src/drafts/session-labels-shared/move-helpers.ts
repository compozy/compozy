import { computerName } from "@/systems/session/mocks/session-labels.fixtures";
import { normalize, type Choice, type Entry, type Facet, type Machine, type Tree } from "./model";
import type { Move, Workbench } from "./workbench";

export const OPTION_ROW_CLASS =
  "flex min-h-9 cursor-pointer items-center gap-2.5 rounded-md px-2 text-small-body hover:bg-surface-2 focus-within:bg-surface-2";

export type Destination = { group: Facet; option?: Choice; band?: Machine };

export function rollupFor(node: Tree) {
  const direct = node.children.filter(n => !n.row.roster);
  const counts = {
    total: direct.length,
    working: 0,
    needs_you: 0,
    waiting: 0,
    in_review: 0,
    done: 0,
  };
  for (const n of direct) counts[n.row.session.board_column]++;
  return counts;
}

export function proposed(
  row: Entry,
  { group, option, band }: Destination,
  wb: Workbench
): { hint: string; move?: Move } {
  const host = row.computer;
  const book = wb.s.books[host];
  const id = group.groups[host];
  if (row.parent || row.roster || !wb.canEdit(host)) return { hint: "This session is read-only." };
  if (band && host !== band) return { hint: "Sessions stay on the computer that runs them." };
  if (!id) return { hint: "This computer has no matching single group." };
  if (option?.label.archived) return { hint: "Archived labels can’t accept sessions." };
  const rowLabels = new Set(row.labels);
  const current = book.labels.find(l => l.group === id && rowLabels.has(l.id));
  const target = option && book.labels.find(l => l.id === option.ids[host]);
  if ((!option && !current) || (target && current?.id === target.id))
    return { hint: "Already here" };
  const move: Move = { id: row.id, group: id, label: target };
  if (!option) return { hint: "Clear " + group.group.name, move };
  if (!target) {
    const name = option.label.name;
    if (
      book.labels.some(l => normalize(l.name) === normalize(name)) ||
      book.labels.filter(l => !l.archived).length >= 100
    )
      return { hint: "Resolve the label conflict on " + computerName(host) + " first." };
    return {
      hint: "Create " + name + " on " + computerName(host) + " and move…",
      move: { ...move, label: option.label, create: true },
    };
  }
  return { hint: "Set " + group.group.name + " to " + target.name, move };
}

export function focusBoardCard(id: string, sourceId?: string) {
  requestAnimationFrame(() => {
    const target =
      document
        .getElementById("card-" + id)
        ?.querySelector<HTMLButtonElement>("button[data-session-id]") ??
      (sourceId ? document.getElementById(sourceId)?.querySelector("button") : null) ??
      document.getElementById("session-search");
    target?.focus();
  });
}

export function requestMove(wb: Workbench, row: Entry, dest: Destination) {
  if (wb.s.pending) return;
  const { move, hint } = proposed(row, dest, wb);
  if (!move) {
    if (hint !== "Already here") wb.patch({ notice: { text: hint } });
    return;
  }
  move.sourceId = document.getElementById("card-" + row.id)?.closest("section")?.id;
  if (move.create) wb.patch({ confirm: move, notice: undefined });
  else wb.patch({ pending: move, notice: undefined });
}
