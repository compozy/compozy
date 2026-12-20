import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { use, useEffect, useEffectEvent, type ComponentProps, type ReactElement } from "react";
import { MoreHorizontal } from "@compozy/ui/icons";
import {
  Button,
  ConfirmDialog,
  ContextMenu,
  ContextMenuContent,
  ContextMenuTrigger,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
  MenuTreeItems,
  type MenuTreeHost,
} from "@compozy/ui";
import { WorkspaceApiError } from "@/systems/workspace/adapters/workspace-api";
import { ProjectMenuHostContext } from "@/systems/workspace/contexts/project-menu-host-context";
import {
  useWorkspaceProjectAction,
  type WorkspaceProjectAction,
  type WorkspaceProjectActionFlow,
} from "@/systems/workspace/hooks/use-workspace-project-action";
import {
  hasProjectMenuVerbs,
  mergeProjectMenuVerbs,
  projectMenuTree,
  type ProjectMenuVerbs,
} from "@/systems/workspace/lib/project-menu";
import type { WorkspacePayload } from "@/systems/workspace/types";

type ProjectAction = WorkspaceProjectAction;

/** The confirm every project action passes through, with the daemon's refusal. */
function WorkspaceProjectActionDialog({
  workspace,
  flow,
  finalFocus,
}: {
  workspace: WorkspacePayload;
  flow: WorkspaceProjectActionFlow;
  /** Where focus lands on close when the element that opened the confirm has unmounted. */
  finalFocus?: ComponentProps<typeof DropdownMenuContent>["finalFocus"];
}) {
  const locale = useLocale();

  const { action, archived, pending, failure } = flow;
  const copy = projectActionCopy(action, archived, locale);
  return (
    <ConfirmDialog
      open={action !== null}
      onOpenChange={open => {
        if (!open) flow.dismiss();
      }}
      title={`${copy.verb} ${workspace.name}?`}
      description={copy.description}
      confirmLabel={m.workspace_verb_project({ verb: copy.verb }, { locale })}
      cancelLabel={m.workspace_cancel({}, { locale })}
      tone={copy.tone}
      contentProps={finalFocus ? { finalFocus } : undefined}
      isPending={pending}
      onConfirm={flow.submit}
      // A project that left the catalog can no longer be acted on; its failure stays readable.
      confirmButtonProps={flow.listed ? undefined : { disabled: true }}
      error={
        failure instanceof WorkspaceApiError && failure.code === "workspace_busy"
          ? m.workspace_stop_active_work_before_archiving_this_project({}, { locale })
          : failure?.message
      }
      // An empty body still draws the dialog's body band; it renders only with blockers.
      body={
        flow.blockers.length > 0 ? <WorkspaceArchiveBlockers blockers={flow.blockers} /> : undefined
      }
      footNote={
        action === "remove" && !archived ? (
          <Button
            variant="ghost"
            disabled={pending || !flow.listed}
            onClick={() => flow.choose("archive")}
          >
            {m.workspace_archive_instead({}, { locale })}
          </Button>
        ) : undefined
      }
    />
  );
}

/**
 * A project's menu: a context menu on `children` (right-click; the child
 * owns Shift+F10 by dispatching `contextmenu`), or a `…` button without one.
 */
export function WorkspaceProjectActions({
  workspace,
  onLeave,
  children,
}: {
  workspace: WorkspacePayload;
  /** After a verb that opens something elsewhere (a session, Files, a folder dialog). */
  onLeave?: () => void;
  children?: ReactElement;
}) {
  const locale = useLocale();

  const flow = useWorkspaceProjectAction(workspace);
  if (children) {
    return (
      <WorkspaceProjectContextMenu workspace={workspace} onLeave={onLeave}>
        {children}
      </WorkspaceProjectContextMenu>
    );
  }
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              variant="ghost"
              size="icon"
              aria-label={m.workspace_manage_name({ name: workspace.name }, { locale })}
            />
          }
        >
          <MoreHorizontal />
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <ProjectMenuItems
            workspace={workspace}
            choose={flow.choose}
            host="dropdown"
            onLeave={onLeave}
          />
        </DropdownMenuContent>
      </DropdownMenu>
      <WorkspaceProjectActionDialog workspace={workspace} flow={flow} />
    </>
  );
}

/**
 * Right-click (and Shift+F10, which the child dispatches as `contextmenu`) on
 * `children` opens the project's menu. Without a project yet the trigger
 * stays mounted but inert, so the child never remounts when the project loads.
 */
export function WorkspaceProjectContextMenu({
  workspace,
  verbs,
  testId,
  onLeave,
  children,
}: {
  workspace: WorkspacePayload | undefined;
  /** The surface's own verbs, over the shell's; they keep the menu available without a project. */
  verbs?: ProjectMenuVerbs;
  /** Test id prefix of the menu's rows. */
  testId?: string;
  /** After a verb that opens something elsewhere (a session, Files, a folder dialog). */
  onLeave?: () => void;
  children: ReactElement;
}) {
  const flow = useWorkspaceProjectAction(workspace);
  const enabled = Boolean(workspace) || (verbs !== undefined && hasProjectMenuVerbs(verbs));
  return (
    <>
      <ContextMenu disabled={!enabled}>
        <ContextMenuTrigger render={children} />
        {enabled ? (
          <ContextMenuContent>
            <ProjectMenuItems
              workspace={workspace}
              verbs={verbs}
              choose={flow.choose}
              host="context"
              testId={testId}
              onLeave={onLeave}
            />
          </ContextMenuContent>
        ) : null}
      </ContextMenu>
      {workspace ? <WorkspaceProjectActionDialog workspace={workspace} flow={flow} /> : null}
    </>
  );
}

/** Where a relayed project context click landed, in viewport coordinates. */
export interface WorkspaceProjectMenuPoint {
  x: number;
  y: number;
}

/**
 * A project's actions at a point, for a surface that cannot nest a context
 * menu of its own (a menubar menu): the host relays the click and keeps this
 * mounted, so the confirm dialog outlives the menu. A menu item that already
 * chose an action (the menubar submenu's Archive project) mounts it with
 * `initialAction` and no point, opening the confirm directly.
 */
export function WorkspaceProjectPointMenu({
  workspace,
  listed,
  point,
  initialAction = null,
  finalFocus,
  onClose,
}: {
  workspace: WorkspacePayload;
  /** The catalog still lists the project; an unlisted one closes its menu and confirm. */
  listed: boolean;
  /** The open menu's position; `null` while closed. */
  point: WorkspaceProjectMenuPoint | null;
  initialAction?: ProjectAction | null;
  finalFocus?: ComponentProps<typeof DropdownMenuContent>["finalFocus"];
  onClose: () => void;
}) {
  const flow = useWorkspaceProjectAction(workspace, listed, initialAction);
  return (
    <>
      <DropdownMenu
        open={point !== null && listed}
        onOpenChange={open => {
          if (!open) onClose();
        }}
      >
        <DropdownMenuContent
          anchor={point ? pointAnchor(point) : undefined}
          finalFocus={finalFocus}
          side="bottom"
          align="start"
          sideOffset={0}
          className="w-auto"
          data-testid={`workspace-project-menu-${workspace.id}`}
        >
          <ProjectMenuItems workspace={workspace} choose={flow.choose} host="dropdown" />
        </DropdownMenuContent>
      </DropdownMenu>
      <WorkspaceProjectActionDialog workspace={workspace} flow={flow} finalFocus={finalFocus} />
    </>
  );
}

function pointAnchor({ x, y }: WorkspaceProjectMenuPoint) {
  return { getBoundingClientRect: () => DOMRect.fromRect({ x, y, width: 0, height: 0 }) };
}

/**
 * The project menu's rows, mounted only while the menu is open: the surface's verbs over the
 * shell's, then the archive/remove flow. While open, the shell reads what its verbs need.
 */
function ProjectMenuItems({
  workspace,
  verbs,
  choose,
  host,
  testId,
  onLeave,
}: {
  workspace: WorkspacePayload | undefined;
  verbs?: ProjectMenuVerbs;
  choose: (action: ProjectAction) => void;
  host: MenuTreeHost;
  testId?: string;
  onLeave?: () => void;
}) {
  const locale = useLocale();

  const shell = use(ProjectMenuHostContext);
  // Held for as long as this menu is mounted, which is as long as it is open.
  const holdMenuOpen = useEffectEvent(() => shell?.holdMenuOpen());
  useEffect(() => holdMenuOpen(), []);
  const merged = mergeProjectMenuVerbs(
    workspace && shell ? shell.verbsFor(workspace) : undefined,
    verbs
  );
  return (
    <MenuTreeItems
      host={host}
      nodes={projectMenuTree(
        {
          workspace,
          verbs: onLeave ? leavingVerbs(merged, onLeave) : merged,
          choose,
          testId,
        },
        locale
      )}
    />
  );
}

/** The verbs that open something elsewhere, followed by `leave`. */
function leavingVerbs(verbs: ProjectMenuVerbs, leave: () => void): ProjectMenuVerbs {
  const then = (verb?: () => void) =>
    verb
      ? () => {
          verb();
          leave();
        }
      : undefined;
  return {
    ...verbs,
    newSession: then(verbs.newSession),
    newFolder: then(verbs.newFolder),
    addAlwaysOn: then(verbs.addAlwaysOn),
    openFiles: then(verbs.openFiles),
  };
}

function WorkspaceArchiveBlockers({ blockers }: { blockers: WorkspaceApiError["blockers"] }) {
  const locale = useLocale();

  return (
    <div role="alert">
      <p>{m.workspace_stop_these_sessions_and_loops_or_disable_these({}, { locale })}</p>
      <ul className="mt-2 space-y-1">
        {blockers.map(blocker => (
          <li key={`${blocker.kind}:${blocker.id}`}>
            {blocker.kind}: {blocker.name || blocker.id}
          </li>
        ))}
      </ul>
    </div>
  );
}

function projectActionCopy(
  action: ProjectAction | null,
  archived: boolean,
  locale: Locale = getLocale()
) {
  if (action === "remove")
    return {
      verb: m.workspace_remove({}, { locale }),
      tone: "destructive" as const,
      description: m.workspace_stopped_session_history_is_deleted_and_window_bindings(
        {},
        { locale }
      ),
    };
  if (archived)
    return {
      verb: m.workspace_unarchive({}, { locale }),
      tone: "neutral" as const,
      description: m.workspace_restore_this_project_to_navigation_with_the_same({}, { locale }),
    };
  return {
    verb: m.workspace_archive({}, { locale }),
    tone: "neutral" as const,
    description: m.workspace_hide_this_project_from_navigation_and_all_projects({}, { locale }),
  };
}
