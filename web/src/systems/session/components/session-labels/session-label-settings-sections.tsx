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

import type { SessionLabelGroupPayload, SessionLabelPayload } from "../../lib/session-labels-types";

export interface SettingsDragItem {
  kind: "group" | "label";
  id: string;
}

export interface SessionLabelSettingsSectionProps {
  group: SessionLabelGroupPayload | null;
  groupIndex: number;
  groupCount: number;
  labels: readonly SessionLabelPayload[];
  archivedView: boolean;
  searching: boolean;
  readonly: boolean;
  saving: boolean;
  stale: boolean;
  collapsed: boolean;
  dragItem: SettingsDragItem | null;
  dragOver: string | null;
  onToggleFold: () => void;
  onSetDragItem: (item: SettingsDragItem | null) => void;
  onSetDragOver: (target: string | null) => void;
  onCreateLabel: (groupId: string | null) => void;
  onEditLabel: (label: SessionLabelPayload) => void;
  onEditGroup: (group: SessionLabelGroupPayload) => void;
  onDeleteGroup: (group: SessionLabelGroupPayload) => void;
  onArchiveOrRestoreLabel: (label: SessionLabelPayload) => void;
  onStepOrder: (item: SettingsDragItem, delta: -1 | 1, groupId: string | null) => void;
  onDropItem: (item: SettingsDragItem, targetGroupId: string | null, beforeId?: string) => void;
}

function orderingItems(
  item: SettingsDragItem,
  groupId: string | null,
  index: number,
  count: number,
  disabled: boolean,
  onStepOrder: (item: SettingsDragItem, delta: -1 | 1, groupId: string | null) => void
) {
  return (
    <>
      <DropdownMenuItem
        disabled={disabled || index <= 0}
        onClick={() => onStepOrder(item, -1, groupId)}
      >
        <ArrowUp />
        Move up
      </DropdownMenuItem>
      <DropdownMenuItem
        disabled={disabled || index >= count - 1}
        onClick={() => onStepOrder(item, 1, groupId)}
      >
        <ArrowDown />
        Move down
      </DropdownMenuItem>
    </>
  );
}

/** One group (or Ungrouped) section inside Settings → Labels (`_uiux.md` §A). */
export function SessionLabelSettingsSection({
  group,
  groupIndex,
  groupCount,
  labels,
  archivedView,
  searching,
  readonly,
  saving,
  stale,
  collapsed,
  dragItem,
  dragOver,
  onToggleFold,
  onSetDragItem,
  onSetDragOver,
  onCreateLabel,
  onEditLabel,
  onEditGroup,
  onDeleteGroup,
  onArchiveOrRestoreLabel,
  onStepOrder,
  onDropItem,
}: SessionLabelSettingsSectionProps) {
  if (labels.length === 0 && (searching || archivedView)) return null;

  const groupId = group?.id ?? null;
  const groupKey = groupId ?? "ungrouped";
  const groupName = group?.name ?? "Ungrouped";
  const showEditControls = !readonly && !archivedView;
  const canMutate = showEditControls && !saving && !stale;
  const groupDraggable = canMutate && !searching && group !== null;
  const open = !collapsed || searching;

  const startDrag = (item: SettingsDragItem) => (event: DragEvent) => {
    event.stopPropagation();
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", item.id);
    onSetDragItem(item);
  };

  const endDrag = () => {
    onSetDragOver(null);
    onSetDragItem(null);
  };

  return (
    <ListGroup
      data-testid={`session-label-settings-section-${groupKey}`}
      className={cn(
        "rounded-lg border border-line-soft",
        dragOver === `group-${groupKey}` && "border-line-strong bg-selected"
      )}
      draggable={groupDraggable}
      onDragStart={group ? startDrag({ kind: "group", id: group.id }) : undefined}
      onDragEnd={endDrag}
      onDragOver={event => {
        if (!dragItem) return;
        event.preventDefault();
        onSetDragOver(`group-${groupKey}`);
      }}
      onDrop={event => {
        event.preventDefault();
        if (dragItem) {
          onDropItem(dragItem, groupId, dragItem.kind === "group" ? group?.id : undefined);
        }
        endDrag();
      }}
      headerProps={{
        className: cn(
          "flex-nowrap rounded-t-lg border-line-soft bg-sunken px-3 py-2",
          !open && "rounded-b-lg border-none"
        ),
      }}
      itemsProps={{ className: "divide-y divide-line-soft" }}
      label={
        <span className="flex min-w-0 items-center gap-2">
          {groupDraggable ? (
            <GripVertical className="size-3.5 shrink-0 cursor-grab text-faint" aria-hidden="true" />
          ) : null}
          <button
            type="button"
            id={`settings-label-group-${groupKey}`}
            title={groupName}
            aria-expanded={open}
            onClick={onToggleFold}
            className="flex min-h-7 min-w-0 cursor-pointer items-center gap-1 rounded-sm py-1 text-small-body font-medium text-fg focus-visible:shadow-focus-ring pointer-coarse:min-h-10"
          >
            {open ? (
              <ChevronDown className="size-3.5 shrink-0 text-subtle" />
            ) : (
              <ChevronRight className="size-3.5 shrink-0 text-subtle" />
            )}
            <span className="truncate">{groupName}</span>
          </button>
          {group ? (
            <Pill size="xs" form="hollow">
              {group.mode === "single" ? "Single" : "Multiple"}
            </Pill>
          ) : null}
        </span>
      }
      actions={
        showEditControls ? (
          <div className="flex items-center gap-1">
            <Button
              size="icon-sm"
              variant="quiet"
              className="pointer-coarse:size-9"
              disabled={!canMutate}
              aria-label={`New label in ${groupName}`}
              onClick={() => onCreateLabel(groupId)}
            >
              <Plus />
            </Button>
            {group ? (
              <DropdownMenu>
                <DropdownMenuTrigger
                  id={`settings-label-group-actions-${group.id}`}
                  aria-label={`Actions for ${group.name}`}
                  disabled={stale}
                  render={
                    <Button variant="quiet" size="icon-sm" className="pointer-coarse:size-9" />
                  }
                >
                  <Ellipsis />
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="min-w-48">
                  <DropdownMenuItem disabled={!canMutate} onClick={() => onEditGroup(group)}>
                    <Pencil />
                    Edit group
                  </DropdownMenuItem>
                  {!searching
                    ? orderingItems(
                        { kind: "group", id: group.id },
                        group.id,
                        groupIndex,
                        groupCount,
                        !canMutate,
                        onStepOrder
                      )
                    : null}
                  <DropdownMenuSeparator />
                  <DropdownMenuItem disabled={!canMutate} onClick={() => onDeleteGroup(group)}>
                    <Trash2 />
                    Delete group…
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            ) : null}
          </div>
        ) : undefined
      }
    >
      {open
        ? labels.map((label, index) => {
            const labelItem: SettingsDragItem = { kind: "label", id: label.id };
            const labelDraggable = canMutate && !searching;
            return (
              <Item
                key={label.id}
                data-testid={`session-label-settings-row-${label.id}`}
                className={cn(
                  "min-h-12 flex-nowrap gap-2.5 rounded-none border-0 px-3 py-1.5 hover:bg-hover",
                  dragOver === `before-${label.id}` && "border-t border-fg bg-selected",
                  dragOver === `after-${label.id}` && "border-b border-fg bg-selected"
                )}
                draggable={labelDraggable}
                onDragStart={startDrag(labelItem)}
                onDragEnd={endDrag}
                onDragOver={event => {
                  if (dragItem?.kind !== "label") return;
                  event.preventDefault();
                  event.stopPropagation();
                  const rect = event.currentTarget.getBoundingClientRect();
                  const pos = event.clientY >= rect.top + rect.height / 2 ? "after" : "before";
                  onSetDragOver(`${pos}-${label.id}`);
                }}
                onDrop={event => {
                  if (dragItem?.kind !== "label") return;
                  event.preventDefault();
                  event.stopPropagation();
                  const beforeId =
                    dragOver === `after-${label.id}` ? labels[index + 1]?.id : label.id;
                  onDropItem(dragItem, groupId, beforeId);
                  endDrag();
                }}
              >
                {labelDraggable ? (
                  <GripVertical
                    className="size-3.5 shrink-0 cursor-grab text-faint"
                    aria-hidden="true"
                  />
                ) : null}
                <Pill.Dot color={label.color} className="size-2.5" />
                <button
                  type="button"
                  id={`settings-label-edit-${label.id}`}
                  disabled={!canMutate}
                  onClick={() => onEditLabel(label)}
                  title={label.name}
                  className="min-h-9 min-w-0 flex-1 truncate rounded-sm py-2 text-left text-small-body font-medium enabled:cursor-pointer focus-visible:shadow-focus-ring pointer-coarse:min-h-11"
                >
                  {label.name}
                </button>
                {showEditControls ? (
                  <>
                    <Button
                      variant="quiet"
                      size="icon-sm"
                      className="pointer-coarse:size-9"
                      disabled={!canMutate}
                      aria-label={`Edit ${label.name}`}
                      onClick={() => onEditLabel(label)}
                    >
                      <Pencil />
                    </Button>
                    <DropdownMenu>
                      <DropdownMenuTrigger
                        id={`settings-label-actions-${label.id}`}
                        aria-label={`Actions for ${label.name}`}
                        disabled={stale}
                        render={
                          <Button
                            variant="quiet"
                            size="icon-sm"
                            className="pointer-coarse:size-9"
                          />
                        }
                      >
                        <Ellipsis />
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end" className="min-w-48">
                        <DropdownMenuItem disabled={!canMutate} onClick={() => onEditLabel(label)}>
                          <Pencil />
                          Edit label
                        </DropdownMenuItem>
                        {!searching
                          ? orderingItems(
                              labelItem,
                              groupId,
                              index,
                              labels.length,
                              !canMutate,
                              onStepOrder
                            )
                          : null}
                        <DropdownMenuSeparator />
                        <DropdownMenuItem
                          disabled={!canMutate}
                          onClick={() => onArchiveOrRestoreLabel(label)}
                        >
                          <Archive />
                          Archive label
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </>
                ) : null}
                {archivedView && !readonly ? (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={saving || stale}
                    onClick={() => onArchiveOrRestoreLabel(label)}
                  >
                    <ArchiveRestore />
                    Restore
                  </Button>
                ) : null}
              </Item>
            );
          })
        : null}
      {open && labels.length === 0 ? (
        <div className="px-5 py-4 text-small-body text-subtle">No labels in this group.</div>
      ) : null}
    </ListGroup>
  );
}
