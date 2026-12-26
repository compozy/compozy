import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { ArrowDown, ArrowUp, Folder, Pencil, Plus, Trash2 } from "@compozy/ui/icons";
import type * as React from "react";

import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
  Icon,
  TreeBranch,
} from "@compozy/ui";

import { cn } from "@/lib/utils";
import { openContextMenuFromKeyboard } from "@/systems/os/lib/context-menu-keyboard";

import type { SessionDragHandlers, SessionDropPosition } from "../../hooks/use-session-list-dnd";
import { onDisclosureArrowKey } from "../../lib/session-list-stops";
import { SessionListDisclosureMark } from "./session-list-disclosure-mark";

export interface SessionListFolderProps {
  folder: { id: string; name: string };
  /** Matching sessions or projects, once counted. */
  count?: number;
  /** Member rows working; a collapsed folder shows it in the leading column (#1926). */
  running?: number;
  /** Member rows needing you; outranks `running` in the collapsed leading glyph. */
  needsYou?: number;
  /**
   * What the folder holds. A project folder (issue #1044) starts no sessions and
   * hangs its projects on a tree rail; a session folder indents its threads.
   */
  holds?: "sessions" | "projects";
  expanded: boolean;
  onToggle: () => void;
  onNewSession?: () => void;
  onRename: () => void;
  onDelete: () => void;
  onMoveUp?: () => void;
  onMoveDown?: () => void;
  drag?: SessionDragHandlers;
  /** The whole folder as the drop target for a dragged selection. */
  dropZone?: SessionDragHandlers;
  dropEdge?: SessionDropPosition | "into" | null;
  dragging?: boolean;
  /** Offline or lacking `sessions:operate`: renders cached tree with no verbs or drag (`F10`, `F11`). */
  readOnly?: boolean;
  testIdPrefix: string;
  children: React.ReactNode;
}

/**
 * One session folder: a collapsible header that is also a drop target, the
 * member threads, and a trailing row that starts a session inside the folder.
 */
export function SessionListFolder({
  folder,
  count,
  running,
  needsYou,
  holds = "sessions",
  expanded,
  onToggle,
  onNewSession,
  onRename,
  onDelete,
  onMoveUp,
  onMoveDown,
  drag,
  dropZone,
  dropEdge = null,
  dragging = false,
  readOnly = false,
  testIdPrefix,
  children,
}: SessionListFolderProps) {
  const testId = `${testIdPrefix}-folder-${folder.id}`;
  const header = (
    <div
      {...(readOnly ? {} : drag)}
      data-testid={`${testId}-header`}
      data-drop={dropEdge ?? undefined}
      data-dragging={dragging || undefined}
      className={cn(
        "relative flex min-h-7 items-center rounded-md transition-colors",
        dropEdge === "into" && "bg-brand-tint ring-1 ring-brand ring-inset",
        dragging && "opacity-50"
      )}
    >
      <FolderDropLine edge={dropEdge} />
      <FolderDisclosure
        testId={testId}
        folder={folder}
        holds={holds}
        expanded={expanded}
        onToggle={onToggle}
        count={count}
        needsYou={needsYou}
        running={running}
      />
    </div>
  );
  return (
    <div {...(readOnly ? {} : dropZone)} data-testid={testId} role="group" aria-label={folder.name}>
      {readOnly ? (
        header
      ) : (
        <ContextMenu>
          <ContextMenuTrigger
            data-testid={`${testId}-menu`}
            render={header}
            onKeyDown={openContextMenuFromKeyboard}
          />
          <SessionListFolderMenu
            testId={testId}
            holds={holds}
            onNewSession={onNewSession}
            onRename={onRename}
            onDelete={onDelete}
            onMoveUp={onMoveUp}
            onMoveDown={onMoveDown}
          />
        </ContextMenu>
      )}
      {expanded ? (
        <SessionListFolderBody
          testId={testId}
          holds={holds}
          onNewSession={readOnly ? undefined : onNewSession}
          readOnly={readOnly}
        >
          {children}
        </SessionListFolderBody>
      ) : null}
    </div>
  );
}

function FolderDropLine({ edge }: { edge: SessionListFolderProps["dropEdge"] }) {
  if (edge !== "before" && edge !== "after") return null;
  return (
    <span
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute inset-x-1 z-10 h-0.5 rounded-full bg-brand",
        edge === "before" ? "-top-px" : "-bottom-px"
      )}
    />
  );
}

function FolderDisclosure({
  testId,
  folder,
  holds,
  expanded,
  onToggle,
  count,
  needsYou = 0,
  running = 0,
}: Pick<
  SessionListFolderProps,
  "folder" | "holds" | "expanded" | "onToggle" | "count" | "needsYou" | "running"
> & { testId: string }) {
  return (
    <>
      <button
        type="button"
        aria-expanded={expanded}
        data-testid={`${testId}-toggle`}
        data-sidebar-stop={holds === "projects" ? "project-folder" : "folder"}
        onClick={onToggle}
        onKeyDown={event => onDisclosureArrowKey(event, expanded, onToggle)}
        className="group/disclosure flex min-w-0 flex-1 items-center gap-1.5 rounded-md px-2 py-1 text-left text-small-body text-muted-foreground transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
      >
        <SessionListDisclosureMark
          open={expanded}
          signal={{ needsYou, working: running, slot: "session-folder" }}
        />
        <Icon as={Folder} size="sm" className="shrink-0 text-faint" />
        <span className="min-w-0 flex-1 truncate font-medium text-fg">{folder.name}</span>
        <span
          className="shrink-0 text-eyebrow text-subtle tabular-nums"
          data-testid={`${testId}-count`}
        >
          {count}
        </span>
      </button>
      {holds === "projects" ? (
        <span aria-hidden="true" className="ms-1 size-button-icon-xs shrink-0" />
      ) : null}
    </>
  );
}

type FolderVerbs = Pick<
  SessionListFolderProps,
  "holds" | "onNewSession" | "onRename" | "onDelete" | "onMoveUp" | "onMoveDown"
> & { testId: string };

/** The folder header's context menu: start a session (session folders), rename, move, delete. */
function SessionListFolderMenu({
  testId,
  holds,
  onNewSession,
  onRename,
  onDelete,
  onMoveUp,
  onMoveDown,
}: FolderVerbs) {
  const locale = useLocale();

  return (
    <ContextMenuContent className="min-w-52">
      {holds === "sessions" ? (
        <ContextMenuItem
          data-testid={`${testId}-menu-new-session`}
          disabled={!onNewSession}
          onClick={onNewSession}
        >
          <Plus aria-hidden="true" className="size-3" />
          {m.session_sidebar_new_session_in_folder({}, { locale })}
        </ContextMenuItem>
      ) : null}
      <ContextMenuItem data-testid={`${testId}-menu-rename`} onClick={onRename}>
        <Pencil aria-hidden="true" className="size-3" />
        {m.session_sidebar_rename_folder_2({}, { locale })}
      </ContextMenuItem>
      {onMoveUp !== undefined || onMoveDown !== undefined ? (
        <>
          <ContextMenuItem
            data-testid={`${testId}-menu-up`}
            disabled={onMoveUp === undefined}
            onClick={onMoveUp}
          >
            <ArrowUp aria-hidden="true" className="size-3" />
            {m.session_sidebar_move_folder_up({}, { locale })}
          </ContextMenuItem>
          <ContextMenuItem
            data-testid={`${testId}-menu-down`}
            disabled={onMoveDown === undefined}
            onClick={onMoveDown}
          >
            <ArrowDown aria-hidden="true" className="size-3" />
            {m.session_sidebar_move_folder_down({}, { locale })}
          </ContextMenuItem>
        </>
      ) : null}
      <ContextMenuSeparator />
      <ContextMenuItem
        data-testid={`${testId}-menu-delete`}
        variant="destructive"
        onClick={onDelete}
      >
        <Trash2 aria-hidden="true" className="size-3" />
        {m.session_sidebar_delete_folder_3({}, { locale })}
      </ContextMenuItem>
    </ContextMenuContent>
  );
}

/**
 * An open folder's members: a project folder hangs its projects on the tree
 * rail; a session folder indents its threads above a New session row.
 */
function SessionListFolderBody({
  testId,
  holds,
  onNewSession,
  readOnly = false,
  children,
}: Pick<FolderVerbs, "testId" | "holds" | "onNewSession"> & {
  readOnly?: boolean;
  children: React.ReactNode;
}) {
  const locale = useLocale();

  if (holds === "projects") {
    return <TreeBranch className="flex flex-col gap-1 pt-0.5">{children}</TreeBranch>;
  }
  return (
    <div className="flex flex-col gap-1 pt-0.5 pl-2.5">
      {children}
      {readOnly ? null : (
        <button
          type="button"
          data-testid={`${testId}-new-session`}
          disabled={!onNewSession}
          onClick={onNewSession}
          className="flex items-center gap-2 rounded-md px-2 py-1 text-left text-small-body text-subtle transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
        >
          <Icon as={Plus} size="sm" />
          {m.session_sidebar_new_session({}, { locale })}
        </button>
      )}
    </div>
  );
}
