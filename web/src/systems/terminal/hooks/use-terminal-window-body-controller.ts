"use client";

import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { TerminalActivity } from "../lib/terminal-contract-schema";
import {
  terminalFileRoot,
  terminalFileTarget,
  type TerminalFileLinks,
} from "../lib/terminal-links";
import { terminalActivityQuery, terminalScope } from "../lib/query-options";
import type { TerminalInfo, TerminalViewerIdentity } from "../types";
import type { TerminalWindowActions } from "../lib/terminal-window-actions";
import type { TerminalAttachmentSocketFactory } from "./use-terminal-attachment";
import {
  useTerminalWindowConnection,
  type TerminalWindowConnection,
} from "./use-terminal-window-connection";

export interface UseTerminalWindowBodyControllerOptions {
  terminal: TerminalInfo;
  workspaceId: string;
  profile: string;
  computerId?: ComputerId;
  viewer?: TerminalViewerIdentity | null;
  readOnly: boolean;
  socketFactory?: TerminalAttachmentSocketFactory;
  actions: TerminalWindowActions;
}

export interface TerminalWindowBodyController {
  connection: TerminalWindowConnection;
  stop?: () => void;
  startRecording?: () => void;
  stopRecording?: () => void;
  files?: TerminalFileLinks;
  activity?: TerminalActivity;
}

/** Owns the live connection and terminal actions bound to its id. */
export function useTerminalWindowBodyController({
  terminal,
  workspaceId,
  profile,
  computerId,
  viewer,
  readOnly,
  socketFactory,
  actions,
}: UseTerminalWindowBodyControllerOptions): TerminalWindowBodyController {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const scope = terminalScope(workspaceId, terminal.profile_name, false, computerId);
  const activityOptions = terminalActivityQuery(scope, terminal.id);
  const running = terminal.state === "running";
  const { data: activity } = useQuery({
    ...activityOptions,
    enabled: running && Boolean(workspaceId && terminal.profile_name && terminal.id),
  });
  const root = terminalFileRoot(terminal, actions);
  const openFile = actions.onOpenFile;
  const files: TerminalFileLinks | undefined =
    root && openFile
      ? {
          root,
          cwd: activity?.cwd || terminal.cwd,
          open(target, source) {
            if (!running) {
              openFile(target);
              return;
            }
            // A shell can change directories between hover and click.
            void queryClient.fetchQuery(activityOptions).then(
              current => {
                const destination = terminalFileTarget(source, root, current.cwd || terminal.cwd);
                if (destination) openFile(destination);
                else toast.error(m.terminal_file_outside_project({}, { locale }));
              },
              () => toast.error(m.terminal_cwd_unavailable({}, { locale }))
            );
          },
        }
      : undefined;
  const { onStartRecording: startRecording, onStopRecording: stopRecording } = actions;
  const connection = useTerminalWindowConnection({
    terminal,
    workspaceId,
    profile,
    computerId,
    viewer,
    socketFactory,
    readOnly,
  });

  return {
    connection,
    activity,
    files,
    startRecording:
      !readOnly && running && startRecording ? () => startRecording(terminal.id) : undefined,
    stop: readOnly ? undefined : () => actions.onStop(terminal.id),
    stopRecording: !readOnly && stopRecording ? () => stopRecording(terminal.id) : undefined,
  };
}
