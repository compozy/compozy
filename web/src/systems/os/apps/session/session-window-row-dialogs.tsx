import {
  DeferredSessionLaterDialog,
  SessionProcessChoiceDialog,
  SessionRenameDialog,
} from "@/systems/session";

import { ShellOverlayBoundary } from "../../components/shell-overlay-boundary";
import { SessionClearDialog } from "./session-window-dialogs";
import type { useSessionWindowController } from "./use-session-window-controller";
import type { SessionWindowSidebarModel } from "./use-session-window-sidebar";

/** The lifecycle dialogs the rail's rows raise over the window. */
export function SessionWindowRowDialogs({ sidebar }: { sidebar: SessionWindowSidebarModel }) {
  return (
    <>
      {sidebar.rowProcessDialog.open ? (
        <SessionProcessChoiceDialog {...sidebar.rowProcessDialog} />
      ) : null}
      {sidebar.rowLaterDialog.open ? (
        <ShellOverlayBoundary onClose={() => sidebar.rowLaterDialog.onOpenChange(false)}>
          <DeferredSessionLaterDialog {...sidebar.rowLaterDialog} />
        </ShellOverlayBoundary>
      ) : null}
      {sidebar.rowRenameDialog.open && sidebar.rowRenameDialog.session ? (
        <SessionRenameDialog
          open
          onOpenChange={sidebar.rowRenameDialog.onOpenChange}
          session={sidebar.rowRenameDialog.session}
          isRenaming={sidebar.rowRenameDialog.isRenaming}
          onConfirm={sidebar.rowRenameDialog.onConfirm}
        />
      ) : null}
    </>
  );
}

/** The clear command's confirmation over the window. */
export function SessionWindowClearDialog({
  clearDialog,
  controls,
}: Pick<ReturnType<typeof useSessionWindowController>, "clearDialog" | "controls">) {
  return (
    <>
      {clearDialog.open ? (
        <SessionClearDialog
          open
          onOpenChange={clearDialog.setOpen}
          available={controls.canClear}
          error={controls.clearError}
          isClearing={controls.isClearing}
          onConfirm={clearDialog.confirmClear}
        />
      ) : null}
    </>
  );
}
