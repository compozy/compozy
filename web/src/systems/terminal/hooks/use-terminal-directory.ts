import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { toast, type TerminalViewHandle } from "@compozy/ui";
import type { RefObject } from "react";

import {
  terminalDirectoryLabel,
  terminalDirectoryTarget,
  terminalFileRoot,
} from "../lib/terminal-links";
import { terminalSessionOwner } from "../lib/terminal-owner";
import type {
  TerminalDirectoryActions,
  TerminalWindowActions,
} from "../lib/terminal-window-actions";
import type { TerminalInfo } from "../types";
import { copyTerminalText } from "./use-terminal-clipboard";

export function useTerminalDirectory({
  terminal,
  actions,
  profile,
  readOnly,
  current,
  handleRef,
}: {
  terminal: TerminalInfo;
  actions: TerminalWindowActions;
  profile: string;
  readOnly: boolean;
  current?: string;
  handleRef?: RefObject<TerminalViewHandle | null>;
}) {
  const locale = useLocale();
  const root = terminalFileRoot(terminal, actions);
  const cwd = current || terminal.cwd;
  const target = terminalDirectoryTarget(root, cwd);
  const { onOpenDirectory, onRestartTerminal } = actions;
  const owner = terminalSessionOwner(terminal);
  const directory: TerminalDirectoryActions = {
    cwd,
    label: terminalDirectoryLabel(cwd, target),
    onCopy() {
      void copyTerminalText(cwd).catch(() => toast.error(m.terminal_copy_failed({}, { locale })));
      handleRef?.current?.focus();
    },
    onOpen: target && onOpenDirectory ? () => onOpenDirectory(target) : undefined,
    // A shell can cd outside its project. In that case only reuse its admitted launch path.
    onRestart:
      !readOnly && onRestartTerminal && terminal.profile_name === profile
        ? () =>
            onRestartTerminal({
              terminalId: terminal.id,
              cwd: target ? cwd : terminal.cwd,
              worktreeId: root?.worktreeId ?? null,
              ...(owner ? { sessionId: owner.session_id } : {}),
            })
        : undefined,
  };
  return { directory, root };
}
