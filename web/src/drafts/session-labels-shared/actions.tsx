import type { ReactElement } from "react";
import {
  Button,
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  MenuTreeItems,
} from "@compozy/ui";
import { Ellipsis, Tag, X } from "@compozy/ui/icons";
import { SessionLabelMarks } from "@/systems/session/components/session-labels/session-label-marks";
import type {
  SessionLabelGroupPayload,
  SessionLabelPayload,
} from "@/systems/session/lib/session-labels-types";
import { assigned, normalize, type Entry } from "./model";
import { useRowActions } from "./hooks/use-row-actions";
import { useLabels } from "./workbench";

export function Marks({
  row,
  editable = true,
  layout = "board",
}: {
  row: Entry;
  editable?: boolean;
  layout?: "inline" | "board";
}) {
  const { s, patch, canEdit } = useLabels();
  const book = s.books[row.computer];
  const labels: SessionLabelPayload[] = assigned(row, book).map((label, index) => ({
    id: label.id,
    name: label.name,
    name_key: normalize(label.name),
    color: label.color,
    group_id: label.group || null,
    position: index,
    archived: Boolean(label.archived),
  }));
  const groups: SessionLabelGroupPayload[] = book.groups.map((group, index) => ({
    id: group.id,
    name: group.name,
    name_key: normalize(group.name),
    mode: group.mode === "Single" ? "single" : "multiple",
    position: index,
  }));
  const enabled = editable && canEdit(row.computer) && !s.selected.length;
  return (
    <SessionLabelMarks
      sessionId={row.id}
      labels={labels}
      groups={groups}
      layout={layout}
      editable={enabled}
      onOpenPicker={enabled ? () => patch({ picks: [row.id], fromMark: true }) : undefined}
    />
  );
}

export function RowMenu({ row }: { row: Entry }) {
  const nodes = useRowActions(row);
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        id={"more-" + row.id}
        aria-label={"More actions for " + row.session.name}
        render={<Button variant="ghost" size="icon-sm" />}
      >
        <Ellipsis />
      </DropdownMenuTrigger>
      <DropdownMenuContent className="min-w-52" align="end">
        <MenuTreeItems host="dropdown" nodes={nodes} />
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
export function RowContext({ row, children }: { row: Entry; children: ReactElement }) {
  const nodes = useRowActions(row);
  const { s, patch, eligible } = useLabels();
  const multi = new Set(eligible.map(r => r.computer)).size > 1;
  return (
    <ContextMenu>
      <ContextMenuTrigger render={children} />
      <ContextMenuContent className="min-w-52">
        <MenuTreeItems
          host="context"
          nodes={
            s.selected.length
              ? [
                  {
                    id: "labels",
                    kind: "item",
                    label: "Labels",
                    disabled: multi || !eligible.length,
                    onSelect: () => patch({ picks: s.selected }),
                  },
                ]
              : nodes
          }
        />
      </ContextMenuContent>
    </ContextMenu>
  );
}
export function BulkBar() {
  const { s, patch, eligible } = useLabels();
  const mixed = new Set(eligible.map(r => r.computer)).size > 1;
  return (
    <div className="flex flex-wrap items-center gap-2 px-3 py-1.5 text-small-body">
      <Button
        size="icon-sm"
        variant="quiet"
        aria-label="Clear selection"
        onClick={() => patch({ selected: [], picks: [] })}
      >
        <X />
      </Button>
      <span className="flex-1">{s.selected.length} selected</span>
      <Button
        size="sm"
        variant="outline"
        id="bulk-labels"
        disabled={mixed || !eligible.length}
        onClick={() => patch({ picks: s.selected })}
      >
        <Tag />
        Labels
      </Button>
      {(mixed || !eligible.length) && (
        <span className="w-full pb-1 text-eyebrow text-subtle">
          {mixed
            ? "Select sessions on one computer."
            : "Select a top-level session to change labels."}
        </span>
      )}
    </div>
  );
}
