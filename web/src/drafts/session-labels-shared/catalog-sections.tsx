import type { DragEvent } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Item,
  ListGroup,
  Pill,
  cn,
} from "@compozy/ui";
import {
  Archive,
  ArchiveRestore,
  ArrowDown,
  ArrowUp,
  ChevronDown,
  ChevronRight,
  Ellipsis,
  GripVertical,
  Pencil,
  Plus,
  Trash2,
} from "@compozy/ui/icons";
import type { Group, Label } from "./model";
import type { DragItem, Manager } from "./catalog";

function ordering(m: Manager, item: DragItem, group: string, index: number, count: number) {
  return (
    <>
      <DropdownMenuItem disabled={!index} onClick={() => m.step(item, -1, group)}>
        <ArrowUp />
        Move up
      </DropdownMenuItem>
      <DropdownMenuItem disabled={index >= count - 1} onClick={() => m.step(item, 1, group)}>
        <ArrowDown />
        Move down
      </DropdownMenuItem>
    </>
  );
}

function start(m: Manager, item: DragItem) {
  return (event: DragEvent) => {
    event.stopPropagation();
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", item.id);
    m.setDrag(item);
  };
}
function dragEnd(m: Manager) {
  m.setOver(undefined);
  m.setDrag(undefined);
}
function CatalogRow({
  manager: m,
  label,
  index,
  count,
}: {
  manager: Manager;
  label: Label;
  index: number;
  count: number;
}) {
  const item: DragItem = { kind: "label", id: label.id };
  const edit = () => m.edit({ kind: "label", value: label });
  const editable = !m.readonly && !m.archived && !m.saving && !m.stale;
  const dragging = editable && !m.query;
  return (
    <Item
      className={cn(
        "min-h-12 flex-nowrap gap-2.5 rounded-none border-0 px-3 py-1.5 hover:bg-hover",
        m.over === "before-" + label.id && "border-t border-fg bg-selected",
        m.over === "after-" + label.id && "border-b border-fg bg-selected"
      )}
      draggable={dragging}
      onDragStart={start(m, item)}
      onDragEnd={() => dragEnd(m)}
      onDragOver={e => {
        if (m.drag?.kind !== "label") return;
        e.preventDefault();
        e.stopPropagation();
        const rect = e.currentTarget.getBoundingClientRect();
        m.setOver((e.clientY >= rect.top + rect.height / 2 ? "after-" : "before-") + label.id);
      }}
      onDrop={e => {
        if (m.drag?.kind !== "label") return;
        e.preventDefault();
        e.stopPropagation();
        const peers = m.filtered.filter(l => l.group === label.group);
        const before = m.over === "after-" + label.id ? peers[index + 1]?.id : label.id;
        m.move(m.drag, label.group, before);
      }}
    >
      {dragging && <GripVertical className="size-3.5 shrink-0 cursor-grab text-faint" />}
      <Pill.Dot color={label.color} className="size-2.5" />
      <button
        type="button"
        id={"edit-" + label.id}
        disabled={!editable}
        onClick={edit}
        title={label.name}
        className="min-w-0 flex-1 truncate rounded-sm py-1.5 text-left text-small-body font-medium enabled:cursor-pointer focus-visible:shadow-focus-ring"
      >
        {label.name}
      </button>
      {editable && (
        <>
          <Button variant="quiet" size="icon-sm" aria-label={"Edit " + label.name} onClick={edit}>
            <Pencil />
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger
              aria-label={"Actions for " + label.name}
              render={<Button variant="quiet" size="icon-sm" />}
            >
              <Ellipsis />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="min-w-48">
              <DropdownMenuItem onClick={edit}>
                <Pencil />
                Edit label
              </DropdownMenuItem>
              {!m.query && ordering(m, item, label.group, index, count)}
              <DropdownMenuSeparator />
              <DropdownMenuItem onClick={() => m.archive(label)}>
                <Archive />
                Archive label
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </>
      )}
      {m.archived && !m.readonly && (
        <Button size="sm" variant="outline" disabled={m.saving} onClick={() => m.archive(label)}>
          <ArchiveRestore />
          Restore
        </Button>
      )}
    </Item>
  );
}

function CatalogSectionLabel({
  group,
  dragging,
  open,
  onFold,
}: {
  group: Group;
  dragging: boolean;
  open: boolean;
  onFold: () => void;
}) {
  return (
    <span className="flex min-w-0 items-center gap-2">
      {dragging && <GripVertical className="size-3.5 shrink-0 cursor-grab text-faint" />}
      <button
        type="button"
        id={"edit-" + group.id}
        title={group.name}
        aria-expanded={open}
        onClick={onFold}
        className="flex min-w-0 cursor-pointer items-center gap-1 rounded-sm text-small-body font-medium text-fg focus-visible:shadow-focus-ring"
      >
        {open ? (
          <ChevronDown className="size-3.5 shrink-0 text-subtle" />
        ) : (
          <ChevronRight className="size-3.5 shrink-0 text-subtle" />
        )}
        <span className="truncate">{group.name}</span>
      </button>
      {group.id && (
        <Pill size="xs" form="hollow">
          {group.mode}
        </Pill>
      )}
    </span>
  );
}

function CatalogSectionActions({
  manager: m,
  group,
  item,
  index,
}: {
  manager: Manager;
  group: Group;
  item: DragItem;
  index: number;
}) {
  return (
    <div className="flex items-center gap-1">
      <Button
        size="icon-sm"
        variant="quiet"
        aria-label={"New label in " + group.name}
        onClick={() => m.create(group.id)}
      >
        <Plus />
      </Button>
      {group.id && (
        <DropdownMenu>
          <DropdownMenuTrigger
            aria-label={"Actions for " + group.name}
            render={<Button variant="quiet" size="icon-sm" />}
          >
            <Ellipsis />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-48">
            <DropdownMenuItem onClick={() => m.edit({ kind: "group", value: group })}>
              <Pencil />
              Edit group
            </DropdownMenuItem>
            {!m.query && ordering(m, item, group.id, index, m.book.groups.length)}
            <DropdownMenuSeparator />
            <DropdownMenuItem onClick={() => m.edit({ kind: "delete", value: group })}>
              <Trash2 />
              Delete group…
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      )}
    </div>
  );
}

function resolveCatalogSectionFlags(m: Manager, group: Group, collapsed: boolean) {
  const labels = m.filtered.filter(l => l.group === group.id);
  const hidden = !labels.length && (Boolean(m.query) || m.archived);
  const editable = !m.readonly && !m.archived && !m.saving && !m.stale;
  const dragging = editable && !m.query && Boolean(group.id);
  const open = !collapsed || Boolean(m.query);
  return { labels, hidden, editable, dragging, open };
}

export function CatalogSection({
  manager: m,
  group,
  index,
  collapsed,
  onFold,
}: {
  manager: Manager;
  group: Group;
  index: number;
  collapsed: boolean;
  onFold: () => void;
}) {
  const { labels, hidden, editable, dragging, open } = resolveCatalogSectionFlags(
    m,
    group,
    collapsed
  );
  if (hidden) return null;
  const item: DragItem = { kind: "group", id: group.id };
  const handleDrop = (e: React.DragEvent) => {
    e.preventDefault();
    if (!m.drag) return;
    const target = m.drag.kind === "group" ? group.id || undefined : undefined;
    m.move(m.drag, group.id, target);
  };
  return (
    <ListGroup
      className={cn(
        "rounded-lg border border-line-soft",
        m.over === "group-" + group.id && "border-line-strong bg-selected"
      )}
      draggable={dragging}
      onDragStart={start(m, item)}
      onDragEnd={() => dragEnd(m)}
      onDragOver={e => {
        if (m.drag) {
          e.preventDefault();
          m.setOver("group-" + group.id);
        }
      }}
      onDrop={handleDrop}
      headerProps={{
        className: cn(
          "flex-nowrap rounded-t-lg border-line-soft bg-sunken px-3 py-2",
          !open && "rounded-b-lg border-none"
        ),
      }}
      itemsProps={{ className: "divide-y divide-line-soft" }}
      label={<CatalogSectionLabel group={group} dragging={dragging} open={open} onFold={onFold} />}
      actions={
        editable ? (
          <CatalogSectionActions manager={m} group={group} item={item} index={index} />
        ) : undefined
      }
    >
      {open &&
        labels.map((l, i) => (
          <CatalogRow manager={m} key={l.id} label={l} index={i} count={labels.length} />
        ))}
      {open && !labels.length && (
        <div className="px-5 py-4 text-small-body text-subtle">No labels in this group.</div>
      )}
    </ListGroup>
  );
}
