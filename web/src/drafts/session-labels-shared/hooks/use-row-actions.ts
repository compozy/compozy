import type { MenuTreeNode } from "@compozy/ui";
import { ArrowRightLeft, ListTree, Pin, PinOff, Tag } from "@compozy/ui/icons";
import type { Entry } from "../model";
import { useLabels } from "./use-workbench";

export function useRowActions(row: Entry) {
  const { patch, update, open, board } = useLabels();
  const nodes: MenuTreeNode[] = [];
  if (!row.parent)
    nodes.push({
      id: "labels",
      kind: "item",
      label: "Labels",
      icon: Tag,
      onSelect: () => patch({ picks: [row.id], fromMark: false }),
    });
  nodes.push({ id: "open", kind: "item", label: "Open session", onSelect: () => open(row.id) });
  if (row.roster) return nodes;
  if (!board && row.shelf === "active") {
    nodes.push({
      id: "pin",
      kind: "item",
      icon: row.pinned ? PinOff : Pin,
      label: row.pinned ? "Unpin" : "Pin",
      onSelect: () => update(row, { pinned: !row.pinned }),
    });
    if (row.parent)
      nodes.push({
        id: "detach",
        kind: "item",
        label: "Make top-level",
        icon: ListTree,
        onSelect: () => {
          update(row, { parent: undefined });
          patch({ notice: { text: "“" + row.session.name + "” is top-level again." } });
        },
      });
    else
      nodes.push({
        id: "nest",
        kind: "item",
        label: "Move under…",
        icon: ListTree,
        onSelect: () => patch({ request: { kind: "move", id: row.id } }),
      });
  }
  if (!row.parent)
    nodes.push({
      id: "transfer",
      kind: "item",
      icon: ArrowRightLeft,
      label: "Move to computer…",
      onSelect: () => patch({ request: { kind: "transfer", id: row.id } }),
    });
  return nodes;
}
