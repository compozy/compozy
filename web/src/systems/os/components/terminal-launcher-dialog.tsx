import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { CommandDialog } from "@compozy/ui";

import { useTerminalLauncher } from "../hooks/use-terminal-launcher";
import { TerminalLauncher } from "./terminal-launcher";

export interface TerminalLauncherDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

function TerminalLauncherDialogBody({ onClose }: { onClose: () => void }) {
  const launcher = useTerminalLauncher({ enabled: true, onOpened: onClose });
  return <TerminalLauncher {...launcher} />;
}

/** The Terminal rail item on All projects: choose where it opens, without a window. */
export function TerminalLauncherDialog({ open, onOpenChange }: TerminalLauncherDialogProps) {
  const locale = useLocale();
  return (
    <CommandDialog
      className="sm:max-w-lg"
      description={m.shell_start_a_terminal_in_a_project_or_worktree({}, { locale })}
      onOpenChange={onOpenChange}
      open={open}
      title={m.shell_open_a_terminal({}, { locale })}
    >
      {open ? <TerminalLauncherDialogBody onClose={() => onOpenChange(false)} /> : null}
    </CommandDialog>
  );
}
