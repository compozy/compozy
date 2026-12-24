import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useLayoutEffect, useRef } from "react";
import { useSelector } from "@xstate/store-react";

import { CommandDialog, ConfirmDialog, SkeletonRegion, SkeletonText } from "@compozy/ui";

import { cn } from "@/lib/utils";

import type { useCmdPaletteDispatch } from "../hooks/use-cmd-palette-dispatch";
import { useCmdPaletteApproval } from "../hooks/use-cmd-palette-approval";
import {
  cmdPaletteExecutionStore,
  type CmdPaletteApprovalIntent,
} from "../stores/cmd-palette-execution-store";
import { useOsPaletteSurface } from "../hooks/use-os-palette-surface";
import { paletteViewDefinition } from "../lib/palette-view-registry";
import { paletteBreadcrumb } from "../lib/palette-view-stack";
import type { WindowManagerRegisteredClientView } from "../lib/window-manager-types";
import { PaletteActionPanel } from "./os-palette-action-panel";
import { PaletteArgsBar } from "./os-palette-args-bar";
import { PaletteConfirmation } from "./os-palette-confirmation";
import { focusActivePaletteFrame } from "./os-command-palette-focus";
import { OsPaletteFooter } from "./os-palette-footer";
import { OsPaletteRootFrame } from "./os-palette-root-frame";
import { OsPaletteViewStack } from "./os-palette-view-stack";

export interface OsCommandPaletteProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The bound dispatch seam; the shell owns the coordinators it closes over. */
  dispatch: ReturnType<typeof useCmdPaletteDispatch>;
  /** The authenticated desktop attachment that owns programmable view sessions. */
  client?: WindowManagerRegisteredClientView | null;
}

const DIALOG_CLASS = "top-[9dvh] shell-wide:top-[12dvh] sm:max-w-(--width-modal-md)";
const WIDE_DIALOG_CLASS =
  "top-[7dvh] shell-wide:top-[14dvh] sm:max-w-[min(var(--width-modal-xl),calc(100vw-4rem))]";

/** Base UI reports the dismissal with its reason and lets a listener cancel it. */
interface DismissDetails {
  reason?: string;
  cancel?: () => void;
}

/**
 * The global ⌘K palette: a desktop-level overlay above the win-layer.
 *
 * Every row is a projection of the one client registry (ADR-001), so this
 * component owns presentation and nothing else — no command lists, no
 * availability rules, no dispatch branches.
 *
 * It does own one piece of behavior, because nothing else can: the Escape
 * ladder. Escape means "leave the innermost thing", and only this level knows
 * what that currently is — the action panel, then an argument or confirmation
 * step, then the whole surface. Cancelling the dismissal keeps a click outside
 * closing everything, which is what an operator means by clicking away.
 */
export function OsCommandPalette({
  client = null,
  open,
  onOpenChange,
  dispatch,
}: OsCommandPaletteProps) {
  const locale = useLocale();
  const entry = useSelector(cmdPaletteExecutionStore, snapshot => snapshot.context.entry);
  const surface = useOsPaletteSurface({
    open: open && entry?.kind !== "approval",
    onOpenChange,
    dispatch,
  });
  const { root, execution, viewStack } = surface;
  const activeFrameRef = useRef<HTMLDivElement | null>(null);
  const activeView =
    viewStack.activeViewId === null ? null : paletteViewDefinition(viewStack.activeViewId, locale);

  useLayoutEffect(() => {
    if (viewStack.activeViewId === null) return;
    focusActivePaletteFrame(activeFrameRef.current);
  }, [viewStack.activeViewId, viewStack.stack.length]);

  const handleOpenChange = (next: boolean, details?: DismissDetails) => {
    if (!next && details?.reason === "escape-key" && execution.escape()) {
      details.cancel?.();
      return;
    }
    onOpenChange(next);
  };

  const body = () => {
    if (execution.mode === "confirm" && execution.confirm !== null) {
      return (
        <PaletteConfirmation
          confirmation={execution.confirm.confirmation}
          destructive={execution.confirm.destructive}
          invalidatedReason={execution.confirm.invalidatedReason}
          onCancel={execution.cancel}
          onConfirm={execution.confirmNow}
        />
      );
    }
    if (execution.mode === "args" && execution.args !== null) {
      return (
        <>
          <PaletteArgsBar
            state={execution.args}
            onChange={execution.changeArg}
            onSubmit={execution.submit}
          />
          <OsPaletteFooter enterHint="run" />
        </>
      );
    }
    if (viewStack.activeViewId !== null) {
      const activeFrame = viewStack.stack.at(-1);
      let framePath = "";
      const mountedFrames = viewStack.stack.map(frame => {
        framePath = `${framePath}/${frame.viewId}`;
        return { frame, key: framePath };
      });
      return (
        <>
          {mountedFrames.map(({ frame, key }) => (
            <div
              key={key}
              hidden={frame !== activeFrame}
              ref={node => {
                if (frame === activeFrame) activeFrameRef.current = node;
              }}
            >
              <OsPaletteViewStack
                breadcrumb={paletteBreadcrumb(
                  key
                    .slice(1)
                    .split("/")
                    .map(id => paletteViewDefinition(id, locale)?.title ?? id)
                )}
                client={client}
                dispatch={dispatch}
                initialSearch={frame.search}
                viewId={frame.viewId}
                onDismiss={() => onOpenChange(false)}
                onPop={viewStack.pop}
                openDomainRow={root.openDomainRow}
              />
            </div>
          ))}
        </>
      );
    }
    return (
      <>
        <OsPaletteRootFrame
          contentRef={surface.contentRef}
          model={root}
          pending={surface.pending}
          selected={surface.selected}
          values={surface.values}
          onSelectionChange={surface.onSelectionChange}
        />
        <PaletteActionPanel
          anchor={execution.panel.anchor}
          filter={execution.panel.filter}
          model={execution.panel.model}
          open={execution.panel.open}
          onFilterChange={execution.setPanelFilter}
          onOpenChange={execution.setPanelOpen}
          onRun={execution.runAction}
        />
      </>
    );
  };

  const wide = execution.mode === "search" && activeView?.wide === true;
  // The root and a wide view scroll their results only, so nothing around them scrolls.
  const fixedFrame = wide || (execution.mode === "search" && viewStack.activeViewId === null);

  if (entry?.kind === "approval" && entry.approval && entry.confirmation) {
    return (
      <PaletteApprovalDialog
        key={entry.approval.id}
        approval={entry.approval}
        title={entry.confirmation.title}
        description={entry.confirmation.body}
        destructive={entry.destructive}
        open={open}
        onOpenChange={onOpenChange}
      />
    );
  }

  return (
    <CommandDialog
      className={wide ? WIDE_DIALOG_CLASS : DIALOG_CLASS}
      description={
        activeView?.description ??
        (!root.destination
          ? m.shell_search_apps_sessions_and_actions({}, { locale })
          : root.destinationWindowId === null
            ? m.shell_choose_what_to_open_on_this_desktop({}, { locale })
            : m.shell_choose_what_to_open_in_this_tab({}, { locale }))
      }
      open={open}
      title={
        activeView?.title ??
        (root.destination
          ? m.shell_choose_a_destination({}, { locale })
          : m.shell_command_palette({}, { locale }))
      }
      onOpenChange={handleOpenChange}
    >
      <div
        className={cn("min-w-0", !fixedFrame && "max-h-[82dvh] overflow-y-auto overscroll-contain")}
      >
        {body()}
      </div>
    </CommandDialog>
  );
}

/** The note's one line before the approval's status is read: a text bar under one busy region. */
function ApprovalNoteSkeleton() {
  const locale = useLocale();
  return (
    <SkeletonRegion label={m.shell_loading_approval({}, { locale })}>
      <SkeletonText className="w-52" />
    </SkeletonRegion>
  );
}

export function PaletteApprovalDialog({
  approval,
  title,
  description,
  destructive,
  open,
  onOpenChange,
}: {
  approval: CmdPaletteApprovalIntent;
  title: string;
  description?: string;
  destructive: boolean;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}) {
  const locale = useLocale();
  const model = useCmdPaletteApproval(approval);
  return (
    <ConfirmDialog
      open={open}
      onOpenChange={(next, details) => {
        if (!next && details.reason === "close-press" && model.canDecide) {
          details.cancel();
          model.decide("denied");
          return;
        }
        onOpenChange(next);
      }}
      title={title}
      description={description}
      footNote={m.shell_profile({ profile: approval.profile }, { locale })}
      note={model.loading ? <ApprovalNoteSkeleton /> : model.message}
      error={model.error}
      tone={destructive && model.canDecide ? "destructive" : "neutral"}
      confirmLabel={m.shell_approve({}, { locale })}
      confirmButtonProps={{ disabled: !model.canDecide }}
      cancelLabel={model.canDecide ? m.shell_deny({}, { locale }) : m.shell_close_2({}, { locale })}
      isPending={model.isPending}
      onConfirm={() => model.decide("approved")}
    />
  );
}
