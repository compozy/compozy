import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Check, GitBranch, Plus } from "@compozy/ui/icons";

import { cn } from "@compozy/ui";

import type { WorkspacesSwitcher, WorkspacesSwitcherEntry } from "../hooks/use-workspaces-switcher";
import { openContextMenuFromKeyboard } from "../lib/context-menu-keyboard";
import {
  WorkspaceProjectActions,
  workspaceMonogram,
  WorkspaceWorkingDot,
  workspaceWorkingLabel,
} from "@/systems/workspace";

/** `root` = check pill; `wt` = branch badge while a worktree is the scope. */
export type OsWorkspaceTileCurrent = "root" | "wt";

/*
 * A11y contract deviation, authorized by the workspaces DESIGN-NOTES: the
 * frosted plate (`data-on`) is the SOLE focus indicator on tiles — no
 * `--shadow-focus-ring`, no border, no flat fill, and the name never grays.
 * Only the default outline is suppressed; the plate itself renders on every
 * roving-focus move, so keyboard focus is always visible.
 */
const TILE_CLASS = cn(
  "group/wsov-tile relative flex w-workspaces-tile flex-none snap-center flex-col items-center gap-workspaces-tile-gap",
  "rounded-xl border border-transparent px-1.5 pt-2 pb-workspaces-tile-gap text-center select-none",
  "shell-wide:w-workspaces-tile-wide",
  "outline-none focus-visible:outline-none",
  "transition-colors duration-base ease-out",
  "data-[on=true]:bg-selected data-[on=true]:shadow-card"
);

const WELL_CLASS = cn(
  "relative grid size-workspaces-well flex-none place-items-center rounded-lg text-fg",
  "bg-surface-2 shadow-card",
  "shell-wide:size-workspaces-well-wide",
  "transition-[background,border-color,box-shadow,transform,scale] duration-base ease-out",
  "group-hover/wsov-tile:bg-selected",
  "group-data-[on=true]/wsov-tile:-translate-y-px",
  "group-active/wsov-tile:scale-(--scale-workspaces-tile-press) group-active/wsov-tile:translate-y-0"
);

const NAME_CLASS =
  "block w-full truncate text-form-label leading-tight font-medium tracking-tight text-fg-strong";

function CurrentPill({ current }: { current: OsWorkspaceTileCurrent }) {
  const Glyph = current === "wt" ? GitBranch : Check;
  return (
    <span
      aria-hidden="true"
      data-slot="os-workspace-tile-current"
      className="absolute -right-1 -bottom-1 grid size-4 place-items-center rounded-pill bg-success text-canvas ring-2 ring-popover"
    >
      <Glyph className="size-2.5" />
    </span>
  );
}

export interface OsWorkspaceTileProps extends Omit<
  React.ComponentProps<"button">,
  "children" | "name"
> {
  name: string;
  monogram: string;
  focused: boolean;
  /** Absent while Global scope is on — no tile is current then. */
  current?: OsWorkspaceTileCurrent | null;
  /** Sessions working in this workspace; the well's top corner carries the dot. */
  workingSessions?: number;
  rootMissing?: boolean;
}

/**
 * Compact Command-Tab tile: 52px monogram well + name. Current is the success
 * pill on the well (branch glyph while a worktree is the scope); focus is the
 * frosted plate behind the whole tile.
 */
export function OsWorkspaceTile({
  name,
  monogram,
  focused,
  current = null,
  workingSessions = 0,
  rootMissing = false,
  className,
  ...props
}: OsWorkspaceTileProps) {
  const locale = useLocale();
  const identity = current ? m.shell_current({ name }, { locale }) : name;
  const label =
    workingSessions > 0
      ? `${identity}, ${workspaceWorkingLabel(workingSessions, locale)}`
      : identity;
  return (
    <button
      type="button"
      role="option"
      data-slot="os-workspace-tile"
      data-on={focused ? "true" : undefined}
      data-current={current ?? undefined}
      aria-selected={current !== null}
      aria-label={rootMissing ? m.shell_folder_not_found({ label }, { locale }) : label}
      className={cn(TILE_CLASS, className)}
      {...props}
    >
      <span aria-hidden="true" className={WELL_CLASS}>
        <span className="font-mono text-card-title font-semibold tracking-mono tabular-nums">
          {monogram}
        </span>
        {current ? <CurrentPill current={current} /> : null}
        <WorkspaceWorkingDot count={workingSessions} className="top-1 right-1 ring-0" />
      </span>
      <span className={NAME_CLASS}>{name}</span>
      {rootMissing ? (
        <span className="text-form-hint text-muted-foreground">
          {m.shell_folder_not_found_2({}, { locale })}
        </span>
      ) : null}
    </button>
  );
}

export interface OsWorkspaceAddTileProps extends Omit<React.ComponentProps<"button">, "children"> {
  focused: boolean;
}

/** Trailing dashed "New" tile — secondary by contract, never accent-filled. */
export function OsWorkspaceAddTile({ focused, className, ...props }: OsWorkspaceAddTileProps) {
  const locale = useLocale();
  return (
    <button
      type="button"
      role="option"
      data-slot="os-workspace-tile"
      data-add="true"
      data-on={focused ? "true" : undefined}
      aria-selected={false}
      aria-label={m.shell_new_project({}, { locale })}
      className={cn(TILE_CLASS, className)}
      {...props}
    >
      <span
        aria-hidden="true"
        className={cn(
          WELL_CLASS,
          "border-dashed bg-none text-muted-foreground shadow-none",
          "group-hover/wsov-tile:text-fg-strong group-hover/wsov-tile:bg-surface-2",
          "group-data-[on=true]/wsov-tile:text-fg-strong"
        )}
      >
        <Plus className="size-4.5" />
      </span>
      <span
        className={cn(NAME_CLASS, "text-muted-foreground", "group-hover/wsov-tile:text-fg-strong")}
      >
        {m.shell_new({}, { locale })}
      </span>
    </button>
  );
}

/** Keeps the active menu anchored to its workspace tile while keyboard focus moves into rows. */
export function OsWorkspaceTiles({
  entries,
  switcher,
  activeWorkspaceId,
  readySelectedWorktreeKey,
  workingSessionsByWorkspace,
  onLeave: leave,
}: {
  entries: WorkspacesSwitcherEntry[];
  switcher: WorkspacesSwitcher;
  activeWorkspaceId: string | null;
  readySelectedWorktreeKey: string | null;
  workingSessionsByWorkspace: Readonly<Record<string, number>> | undefined;
  onLeave: () => void;
}) {
  return (
    <>
      {entries.map((entry, index) => {
        const focused = switcher.layer !== "menu" && index === switcher.focusIndex;
        const anchorsMenu = index === switcher.focusIndex;
        if (entry.kind === "add") {
          return (
            <OsWorkspaceAddTile
              key={entry.key}
              data-testid="os-workspace-tile-add"
              focused={anchorsMenu}
              tabIndex={focused ? 0 : -1}
              ref={switcher.registerTile(entry.key)}
              {...switcher.tileHandlers(index)}
            />
          );
        }
        const name = entry.node.workspace.name;
        return (
          <WorkspaceProjectActions key={entry.key} workspace={entry.node.workspace} onLeave={leave}>
            <OsWorkspaceTile
              data-testid={`os-workspace-tile-${entry.key}`}
              name={name}
              rootMissing={entry.node.workspace.root_missing}
              monogram={workspaceMonogram(name)}
              workingSessions={workingSessionsByWorkspace?.[entry.key] ?? 0}
              // The plate stays on the focused tile while the menu owns
              // key focus — it anchors which workspace the menu belongs to.
              focused={anchorsMenu}
              tabIndex={focused ? 0 : -1}
              current={
                activeWorkspaceId !== null && entry.key === activeWorkspaceId
                  ? readySelectedWorktreeKey
                    ? "wt"
                    : "root"
                  : null
              }
              ref={switcher.registerTile(entry.key)}
              {...switcher.tileHandlers(index)}
              onKeyDown={openContextMenuFromKeyboard}
            />
          </WorkspaceProjectActions>
        );
      })}
    </>
  );
}
