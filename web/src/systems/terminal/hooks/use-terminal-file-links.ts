import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useQueryClient } from "@tanstack/react-query";

import { terminalFileTarget, type TerminalFileLinks } from "../lib/terminal-links";
import type { TerminalWindowActions } from "../lib/terminal-window-actions";
import type { useTerminalActivity } from "./use-terminal-activity";

/** Opens the files that the output names, or nothing when this window cannot open a file. */
export function useTerminalFileLinks({
  root,
  cwd,
  running,
  activityOptions,
  openFile,
}: {
  root: TerminalFileLinks["root"] | null | undefined;
  cwd: string | undefined;
  running: boolean;
  activityOptions: ReturnType<typeof useTerminalActivity>["options"];
  openFile: TerminalWindowActions["onOpenFile"];
}): TerminalFileLinks | undefined {
  const locale = useLocale();
  const queryClient = useQueryClient();
  if (!root || !openFile) return undefined;
  return {
    root,
    cwd,
    open(target, source) {
      if (!running || terminalFileTarget(source, root)) {
        openFile(target);
        return;
      }
      // A shell can change directories between hover and click.
      void queryClient.fetchQuery(activityOptions).then(
        current => {
          if (!current.cwd) {
            toast.error(m.terminal_cwd_unavailable({}, { locale }));
            return;
          }
          const destination = terminalFileTarget(source, root, current.cwd);
          if (destination) openFile(destination);
          else toast.error(m.terminal_file_outside_project({}, { locale }));
        },
        () => toast.error(m.terminal_cwd_unavailable({}, { locale }))
      );
    },
  };
}
