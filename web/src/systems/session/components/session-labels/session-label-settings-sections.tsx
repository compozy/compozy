import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_labels";
import { useLocale } from "@compozy/i18n/react";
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
  onStepOrder: (item: SettingsDragItem, delta: -1 | 1, groupId: string | null) => void,
  locale: Locale = getLocale()
) {
  return (
    <>
      <DropdownMenuItem
        disabled={disabled || index <= 0}
        onClick={() => onStepOrder(item, -1, groupId)}
      >
        <ArrowUp />
        {m.session_labels_move_up({}, { locale })}
      </DropdownMenuItem>
      <DropdownMenuItem
        disabled={disabled || index >= count - 1}
        onClick={() => onStepOrder(item, 1, groupId)}
      >
        <ArrowDown />
        {m.session_labels_move_down({}, { locale })}
      </DropdownMenuItem>
    </>
  );
}

function SettingsSectionHeaderLabel({
  group,
  groupKey,
  groupName,
  groupDraggable,
  open,
  onToggleFold,
}: {
  group: SessionLabelGroupPayload | null;
  groupKey: string;
  groupName: string;
  groupDraggable: boolean;
  open: boolean;
  onToggleFold: () => void;
}) {
  const locale = useLocale();

  return (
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
          {group.mode === "single"
            ? m.session_labels_single({}, { locale })
            : m.session_labels_multiple({}, { locale })}
        </Pill>
      ) : null}
    </span>
  );
}

function SettingsSectionHeaderActions({
  group,
  groupId,
  groupName,
  groupIndex,
  groupCount,
  canMutate,
  stale,
  searching,
  onCreateLabel,
  onEditGroup,
  onDeleteGroup,
  onStepOrder,
}: {
  group: SessionLabelGroupPayload | null;
  groupId: string | null;
  groupName: string;
  groupIndex: number;
  groupCount: number;
  canMutate: boolean;
  stale: boolean;
  searching: boolean;
  onCreateLabel: (groupId: string | null) => void;
  onEditGroup: (group: SessionLabelGroupPayload) => void;
  onDeleteGroup: (group: SessionLabelGroupPayload) => void;
  onStepOrder: (item: SettingsDragItem, delta: -1 | 1, groupId: string | null) => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex items-center gap-1">
      <Button
        size="icon-sm"
        variant="quiet"
        className="pointer-coarse:size-9"
        disabled={!canMutate}
        aria-label={m.session_labels_new_label_in_group_name({ group_name: groupName }, { locale })}
        onClick={() => onCreateLabel(groupId)}
      >
        <Plus />
      </Button>
      {group ? (
        <DropdownMenu>
          <DropdownMenuTrigger
            id={`settings-label-group-actions-${group.id}`}
            aria-label={m.session_labels_actions_for_name({ name: group.name }, { locale })}
            disabled={stale}
            render={<Button variant="quiet" size="icon-sm" className="pointer-coarse:size-9" />}
          >
            <Ellipsis />
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" className="min-w-48">
            <DropdownMenuItem disabled={!canMutate} onClick={() => onEditGroup(group)}>
              <Pencil />
              {m.session_labels_edit_group({}, { locale })}
            </DropdownMenuItem>
            {!searching
              ? orderingItems(
                  { kind: "group", id: group.id },
                  group.id,
                  groupIndex,
                  groupCount,
                  !canMutate,
                  onStepOrder,
                  locale
                )
              : null}
            <DropdownMenuSeparator />
            <DropdownMenuItem disabled={!canMutate} onClick={() => onDeleteGroup(group)}>
              <Trash2 />
              {m.session_labels_delete_group_2({}, { locale })}
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </div>
  );
}

function SettingsSectionLabelRow({
  label,
  index,
  labels,
  groupId,
  props,
  showEditControls,
  canMutate,
  startDrag,
  endDrag,
}: {
  label: SessionLabelPayload;
  index: number;
  labels: readonly SessionLabelPayload[];
  groupId: string | null;
  props: SessionLabelSettingsSectionProps;
  showEditControls: boolean;
  canMutate: boolean;
  startDrag: (item: SettingsDragItem) => (event: DragEvent) => void;
  endDrag: () => void;
}) {
  const locale = useLocale();

  const labelItem: SettingsDragItem = { kind: "label", id: label.id };
  const labelDraggable = canMutate && !props.searching;
  return (
    <Item
      data-testid={`session-label-settings-row-${label.id}`}
      className={cn(
        "min-h-12 flex-nowrap gap-2.5 rounded-none border-0 px-3 py-1.5 hover:bg-hover",
        props.dragOver === `before-${label.id}` && "border-t border-fg bg-selected",
        props.dragOver === `after-${label.id}` && "border-b border-fg bg-selected"
      )}
      draggable={labelDraggable}
      onDragStart={startDrag(labelItem)}
      onDragEnd={endDrag}
      onDragOver={event => {
        if (props.dragItem?.kind !== "label") return;
        event.preventDefault();
        event.stopPropagation();
        const rect = event.currentTarget.getBoundingClientRect();
        const pos = event.clientY >= rect.top + rect.height / 2 ? "after" : "before";
        props.onSetDragOver(`${pos}-${label.id}`);
      }}
      onDrop={event => {
        if (props.dragItem?.kind !== "label") return;
        event.preventDefault();
        event.stopPropagation();
        const beforeId = props.dragOver === `after-${label.id}` ? labels[index + 1]?.id : label.id;
        props.onDropItem(props.dragItem, groupId, beforeId);
        endDrag();
      }}
    >
      {labelDraggable ? (
        <GripVertical className="size-3.5 shrink-0 cursor-grab text-faint" aria-hidden="true" />
      ) : null}
      <Pill.Dot color={label.color} className="size-2.5" />
      <button
        type="button"
        id={`settings-label-edit-${label.id}`}
        disabled={!canMutate}
        onClick={() => props.onEditLabel(label)}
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
            aria-label={m.session_labels_edit_name({ name: label.name }, { locale })}
            onClick={() => props.onEditLabel(label)}
          >
            <Pencil />
          </Button>
          <DropdownMenu>
            <DropdownMenuTrigger
              id={`settings-label-actions-${label.id}`}
              aria-label={m.session_labels_actions_for_name({ name: label.name }, { locale })}
              disabled={props.stale}
              render={<Button variant="quiet" size="icon-sm" className="pointer-coarse:size-9" />}
            >
              <Ellipsis />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end" className="min-w-48">
              <DropdownMenuItem disabled={!canMutate} onClick={() => props.onEditLabel(label)}>
                <Pencil />
                {m.session_labels_edit_label({}, { locale })}
              </DropdownMenuItem>
              {!props.searching
                ? orderingItems(
                    labelItem,
                    groupId,
                    index,
                    labels.length,
                    !canMutate,
                    props.onStepOrder,
                    locale
                  )
                : null}
              <DropdownMenuSeparator />
              <DropdownMenuItem
                disabled={!canMutate}
                onClick={() => props.onArchiveOrRestoreLabel(label)}
              >
                <Archive />
                {m.session_labels_archive_label({}, { locale })}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </>
      ) : null}
      {props.archivedView && !props.readonly ? (
        <Button
          size="sm"
          variant="outline"
          disabled={props.saving || props.stale}
          onClick={() => props.onArchiveOrRestoreLabel(label)}
        >
          <ArchiveRestore />
          {m.session_labels_restore({}, { locale })}
        </Button>
      ) : null}
    </Item>
  );
}

function deriveSettingsSectionState(
  props: SessionLabelSettingsSectionProps,
  locale: Locale = getLocale()
) {
  const { group, archivedView, searching, readonly, saving, stale, collapsed } = props;
  const groupId = group?.id ?? null;
  const groupKey = groupId ?? "ungrouped";
  const groupName = group?.name ?? m.session_labels_ungrouped({}, { locale });
  const showEditControls = !readonly && !archivedView;
  const canMutate = showEditControls && !saving && !stale;
  const groupDraggable = canMutate && !searching && group !== null;
  const open = !collapsed || searching;
  return {
    groupId,
    groupKey,
    groupName,
    showEditControls,
    canMutate,
    groupDraggable,
    open,
  };
}

/** One group (or Ungrouped) section inside Settings → Labels (`_uiux.md` §A). */
export function SessionLabelSettingsSection(props: SessionLabelSettingsSectionProps) {
  const locale = useLocale();

  const {
    group,
    groupIndex,
    groupCount,
    labels,
    archivedView,
    searching,
    stale,
    dragItem,
    dragOver,
    onToggleFold,
    onSetDragItem,
    onSetDragOver,
    onCreateLabel,
    onEditGroup,
    onDeleteGroup,
    onStepOrder,
    onDropItem,
  } = props;
  if (labels.length === 0 && (searching || archivedView)) return null;

  const { groupId, groupKey, groupName, showEditControls, canMutate, groupDraggable, open } =
    deriveSettingsSectionState(props, locale);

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

  const handleDrop = (event: DragEvent) => {
    event.preventDefault();
    if (dragItem) {
      onDropItem(dragItem, groupId, dragItem.kind === "group" ? group?.id : undefined);
    }
    endDrag();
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
      onDrop={handleDrop}
      headerProps={{
        className: cn(
          "flex-nowrap rounded-t-lg border-line-soft bg-sunken px-3 py-2",
          !open && "rounded-b-lg border-none"
        ),
      }}
      itemsProps={{ className: "divide-y divide-line-soft" }}
      label={
        <SettingsSectionHeaderLabel
          group={group}
          groupDraggable={groupDraggable}
          groupKey={groupKey}
          groupName={groupName}
          onToggleFold={onToggleFold}
          open={open}
        />
      }
      actions={
        showEditControls ? (
          <SettingsSectionHeaderActions
            canMutate={canMutate}
            group={group}
            groupCount={groupCount}
            groupId={groupId}
            groupIndex={groupIndex}
            groupName={groupName}
            onCreateLabel={onCreateLabel}
            onDeleteGroup={onDeleteGroup}
            onEditGroup={onEditGroup}
            onStepOrder={onStepOrder}
            searching={searching}
            stale={stale}
          />
        ) : undefined
      }
    >
      {open
        ? labels.map((label, index) => (
            <SettingsSectionLabelRow
              key={label.id}
              canMutate={canMutate}
              endDrag={endDrag}
              groupId={groupId}
              index={index}
              label={label}
              labels={labels}
              props={props}
              showEditControls={showEditControls}
              startDrag={startDrag}
            />
          ))
        : null}
      {open && labels.length === 0 ? (
        <div className="px-5 py-4 text-small-body text-subtle">
          {m.session_labels_no_labels_in_this_group({}, { locale })}
        </div>
      ) : null}
    </ListGroup>
  );
}
