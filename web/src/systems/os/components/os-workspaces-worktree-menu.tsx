import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import {
  useWorktreeRemovalSelection,
  WorktreeSelectionToolbar,
  type WorktreeRemovalBatch,
} from "@/systems/workspace";
import { useState, type KeyboardEvent } from "react";
import { Plus } from "@compozy/ui/icons";

import { cn } from "@compozy/ui";

import {
  WORKSPACES_MENU_CREATE_KEY,
  type OsWorkspacesWorktreeMenuModel,
} from "../lib/workspaces-overview-model";
import { OsWorkspacesWorktreeRow } from "./os-workspaces-worktree-row";
import {
  canRemoveWorktree,
  WorktreeNest,
  WorktreeNestRow,
  type WorktreeNestEntry,
} from "@/systems/workspace";

const MENU_GLASS_CLASS = cn(
  "w-workspaces-menu max-w-workspaces-menu-max rounded-lg bg-popover shadow-pop"
);

export interface OsWorkspacesWorktreeMenuProps {
  model: OsWorkspacesWorktreeMenuModel;
  /** Display-contracts home-rooted row paths (`~`); actions keep absolute paths. */
  userHomeDir?: string;
  /** Menu-layer roving focus target, `null` while the strip owns focus. */
  focusedRowKey: string | null;
  scopedRowKey: string | null;
  reducedMotion: boolean;
  registerRow: (key: string) => (element: HTMLElement | null) => void;
  rowHandlers: (navIndex: number) => { onClick: () => void };
  canCreate: boolean;
  onRemoveWorktrees?: (batch: WorktreeRemovalBatch) => void;
  onResolveMissing?: (entry: WorktreeNestEntry) => void;
  onDeleteRow: (entry: WorktreeNestEntry) => void;
}

/** Moves real DOM focus among selection controls, including rows absent from navigation. */
function moveSelectionFocus(event: KeyboardEvent<HTMLElement>) {
  // Selection owns keyboard focus, including missing rows that navigation excludes.
  event.stopPropagation();
  if (!["ArrowDown", "ArrowUp", "Home", "End", "Tab"].includes(event.key)) return;
  const controls = Array.from(
    event.currentTarget.querySelectorAll<HTMLElement>(
      'button:not(:disabled), [role="menuitem"][tabindex="0"]'
    )
  );
  if (!controls.length) return;
  event.preventDefault();
  const index = controls.indexOf(document.activeElement as HTMLElement);
  const direction = event.key === "ArrowUp" || (event.key === "Tab" && event.shiftKey) ? -1 : 1;
  const next =
    event.key === "Home"
      ? 0
      : event.key === "End"
        ? controls.length - 1
        : (index + direction + controls.length) % controls.length;
  controls[next]?.focus();
}

/**
 * The focused git-backed workspace's worktrees as a quiet vertical menu —
 * always visible, no disclosure gesture, never a horizontal strip. Git-backed
 * with zero worktrees renders only the lone dashed create button.
 */
export function OsWorkspacesWorktreeMenu({
  model,
  userHomeDir,
  focusedRowKey,
  scopedRowKey,
  reducedMotion,
  registerRow,
  rowHandlers,
  canCreate,
  onDeleteRow,
  onRemoveWorktrees,
  onResolveMissing,
}: OsWorkspacesWorktreeMenuProps) {
  const locale = useLocale();
  const selection = useWorktreeRemovalSelection(
    model.node.workspace.id,
    model.visible,
    onRemoveWorktrees
  );
  const navIndexByKey = new Map(model.navRows.map((row, index) => [row.key, index]));
  const createNavIndex = navIndexByKey.get(WORKSPACES_MENU_CREATE_KEY);

  if (model.visible.length === 0) {
    if (!canCreate) return null;
    return (
      <button
        type="button"
        data-testid="os-workspaces-worktree-new"
        ref={registerRow(WORKSPACES_MENU_CREATE_KEY)}
        tabIndex={focusedRowKey === WORKSPACES_MENU_CREATE_KEY ? 0 : -1}
        className={cn(
          "mt-2 inline-flex h-button-sm items-center gap-1.5 rounded-md border border-dashed border-line-strong px-3",
          "text-form-label font-medium whitespace-nowrap text-muted-foreground",
          "transition-colors duration-base ease-out",
          "hover:bg-surface-2 hover:text-fg-strong",
          "focus-visible:bg-surface-2 focus-visible:text-fg-strong focus-visible:outline-none",
          !reducedMotion && "os-wsov-menu-in"
        )}
        onClick={createNavIndex === undefined ? undefined : rowHandlers(createNavIndex).onClick}
      >
        <Plus aria-hidden="true" className="size-3.5" />
        {m.shell_new_worktree({}, { locale })}
      </button>
    );
  }

  return (
    <WorktreeNest
      onKeyDown={event => {
        selection.onKeyDown(event);
        if (!selection.mode || event.defaultPrevented) return;
        moveSelectionFocus(event);
      }}
      role="menu"
      aria-label={m.shell_worktrees_of({ name: model.node.workspace.name }, { locale })}
      data-slot="os-workspaces-worktree-menu"
      data-testid="os-workspaces-worktree-menu"
      className={cn(
        MENU_GLASS_CLASS,
        "mt-1 p-workspaces-menu-gap",
        !reducedMotion && "os-wsov-menu-in"
      )}
      viewportClassName="max-h-workspaces-menu-max"
      footer={
        <>
          <WorktreeSelectionToolbar selection={selection} />
          <WorktreeCreationFooter
            ruled={!selection.enabled}
            selectionMode={selection.mode}
            canCreate={canCreate}
            focusedRowKey={focusedRowKey}
            registerRow={registerRow}
            onCreate={
              createNavIndex === undefined ? undefined : rowHandlers(createNavIndex).onClick
            }
          />
        </>
      }
    >
      <WorktreeMenuRows
        model={model}
        selection={selection}
        onResolveMissing={onResolveMissing}
        onDeleteRow={onDeleteRow}
        userHomeDir={userHomeDir}
        scopedRowKey={scopedRowKey}
        focusedRowKey={focusedRowKey}
        registerRow={registerRow}
        rowHandlers={rowHandlers}
      />
    </WorktreeNest>
  );
}

/** Toggles an eligible row without navigating or adopting a discovered checkout. */
function SelectableWorktreeRow({
  entry,
  selection,
  userHomeDir,
}: {
  entry: WorktreeNestEntry;
  selection: ReturnType<typeof useWorktreeRemovalSelection>;
  userHomeDir?: string;
}) {
  const locale = useLocale();
  const reason = selection.reason(entry);
  return (
    // A menu row in the navigable rows' grammar (os-workspaces-worktree-row):
    // same inset, height and hover plate, so selection mode never swaps the
    // rows for button-shaped controls.
    <button
      type="button"
      role="menuitemcheckbox"
      aria-checked={selection.selectedIds.has(entry.key)}
      aria-label={m.shell_select({ name: entry.name }, { locale })}
      disabled={Boolean(reason)}
      title={reason ?? undefined}
      className={cn(
        "group/wtnest grid min-h-11 w-full min-w-0 items-center rounded-md px-2 py-1.5 text-left select-none",
        "transition-colors duration-base ease-out hover:bg-surface-2",
        "focus-visible:bg-surface-2 focus-visible:outline-none",
        "disabled:cursor-default disabled:text-subtle disabled:hover:bg-transparent"
      )}
      onClick={event => selection.toggle(entry, event.shiftKey)}
      onKeyDown={event => {
        if (event.key === "Enter" || event.key === " ") event.stopPropagation();
      }}
    >
      <WorktreeNestRow
        entry={{ ...entry, adoptable: false }}
        userHomeDir={userHomeDir}
        selection={{ selected: selection.selectedIds.has(entry.key), reason }}
      />
    </button>
  );
}

/** Projects either selection controls or navigable rows whose refused actions name their reason. */
function WorktreeMenuRows({
  model,
  selection,
  onResolveMissing,
  onDeleteRow,
  userHomeDir,
  scopedRowKey,
  focusedRowKey,
  registerRow,
  rowHandlers,
}: Pick<
  OsWorkspacesWorktreeMenuProps,
  | "model"
  | "onResolveMissing"
  | "onDeleteRow"
  | "userHomeDir"
  | "scopedRowKey"
  | "focusedRowKey"
  | "registerRow"
  | "rowHandlers"
> & { selection: ReturnType<typeof useWorktreeRemovalSelection> }) {
  // One popover at a time by construction: a single open-key owns them all.
  const [actionsKey, setActionsKey] = useState<string | null>(null);
  const navIndexByKey = new Map(model.navRows.map((row, index) => [row.key, index]));
  return (
    <>
      {model.visible.map(entry => {
        const navIndex = navIndexByKey.get(entry.key);
        if (selection.mode) {
          return (
            <SelectableWorktreeRow
              key={entry.key}
              entry={entry}
              selection={selection}
              userHomeDir={userHomeDir}
            />
          );
        }
        return (
          <OsWorkspacesWorktreeRow
            key={entry.key}
            entry={entry}
            cleanupReason={selection.reason(entry)}
            onResolveMissing={
              entry.displayState === "missing" && onResolveMissing
                ? () => onResolveMissing(entry)
                : undefined
            }
            userHomeDir={userHomeDir}
            scoped={entry.key === scopedRowKey}
            focused={entry.key === focusedRowKey}
            actionsOpen={actionsKey === entry.key}
            onActionsOpenChange={open => setActionsKey(open ? entry.key : null)}
            onDelete={
              // Adopted ready records and discovered checkouts (by Git path).
              canRemoveWorktree(entry) ? () => onDeleteRow(entry) : undefined
            }
            registerRow={registerRow(entry.key)}
            onSelect={navIndex === undefined ? undefined : rowHandlers(navIndex).onClick}
          />
        );
      })}
    </>
  );
}

/** Activates creation locally so selection focus cannot trigger the outer navigation cursor. */
function WorktreeCreationFooter({
  ruled,
  selectionMode,
  canCreate,
  focusedRowKey,
  registerRow,
  onCreate,
}: Pick<OsWorkspacesWorktreeMenuProps, "canCreate" | "focusedRowKey" | "registerRow"> & {
  onCreate: (() => void) | undefined;
  /** The selection toolbar opens with its own hairline; draw one only without it. */
  ruled: boolean;
  selectionMode: boolean;
}) {
  const locale = useLocale();
  return (
    <>
      {canCreate ? (
        <>
          {ruled ? <hr className="mx-1.5 my-1 h-px border-0 bg-line-soft" /> : null}
          <div
            ref={registerRow(WORKSPACES_MENU_CREATE_KEY)}
            role="menuitem"
            aria-label={m.shell_new_worktree({}, { locale })}
            tabIndex={selectionMode || focusedRowKey === WORKSPACES_MENU_CREATE_KEY ? 0 : -1}
            data-testid="os-workspaces-worktree-create"
            data-on={focusedRowKey === WORKSPACES_MENU_CREATE_KEY ? "true" : undefined}
            className={cn(
              "group/wsov-foot grid min-h-7.5 w-full grid-cols-[16px_minmax(0,1fr)] items-center gap-2 rounded-md px-2 py-1",
              "text-left outline-none select-none",
              "transition-colors duration-base ease-out hover:bg-surface-2",
              "focus-visible:bg-selected focus-visible:outline-none",
              focusedRowKey === WORKSPACES_MENU_CREATE_KEY && "bg-selected"
            )}
            onClick={onCreate}
            onKeyDown={event => {
              if (event.key !== "Enter" && event.key !== " ") return;
              event.preventDefault();
              event.stopPropagation();
              onCreate?.();
            }}
          >
            <Plus aria-hidden="true" className="size-3.5 justify-self-center text-subtle" />
            <b
              className={cn(
                "truncate text-small-body font-normal text-muted-foreground",
                "group-hover/wsov-foot:text-fg-strong",
                focusedRowKey === WORKSPACES_MENU_CREATE_KEY && "text-fg-strong"
              )}
            >
              {m.shell_new_worktree({}, { locale })}
            </b>
          </div>
        </>
      ) : null}
    </>
  );
}
