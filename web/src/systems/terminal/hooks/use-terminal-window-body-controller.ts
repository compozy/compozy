"use client";

import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";
import { useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { TerminalActivity } from "../lib/terminal-contract-schema";
import { terminalFileTarget, type TerminalFileLinks } from "../lib/terminal-links";
import { terminalScope } from "../lib/query-options";
import type { TerminalInfo, TerminalViewerIdentity } from "../types";
import type {
  TerminalDirectoryActions,
  TerminalWindowActions,
} from "../lib/terminal-window-actions";
import { useTerminalActivity } from "./use-terminal-activity";
import { useTerminalBell } from "./use-terminal-bell";
import { useTerminalDirectory } from "./use-terminal-directory";
import { useTerminalEarlyInput } from "./use-terminal-early-input";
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
  /** An open question hides its answer, so nothing typed may wait in this browser. */
  asksForSecret?: boolean;
  socketFactory?: TerminalAttachmentSocketFactory;
  actions: TerminalWindowActions;
}

export interface TerminalWindowBodyController {
  connection: TerminalWindowConnection;
  /** Keys typed now wait for the first connection. */
  holdingInput: boolean;
  stop?: () => void;
  startRecording?: () => void;
  stopRecording?: () => void;
  files?: TerminalFileLinks;
  activity?: TerminalActivity;
  directory: TerminalDirectoryActions;
  bell: ReturnType<typeof useTerminalBell>;
}

/** Owns the live connection and terminal actions bound to its id. */
export function useTerminalWindowBodyController({
  terminal,
  workspaceId,
  profile,
  computerId,
  viewer,
  readOnly,
  asksForSecret = false,
  socketFactory,
  actions,
}: UseTerminalWindowBodyControllerOptions): TerminalWindowBodyController {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const scope = terminalScope(workspaceId, terminal.profile_name || profile, false, computerId);
  const {
    activity,
    observeInput,
    options: activityOptions,
  } = useTerminalActivity(scope, terminal, actions.visible ?? true);
  const bell = useTerminalBell(actions.focused ?? true);
  const running = terminal.state === "running";
  const connection = useTerminalWindowConnection({
    terminal,
    workspaceId,
    profile,
    computerId,
    viewer,
    socketFactory,
    visible: actions.visible,
    readOnly,
  });
  const { pane } = connection;
  const early = useTerminalEarlyInput({
    inputEnabled: pane?.inputEnabled ?? false,
    canHold: !readOnly && running && !asksForSecret && !pane?.exit && !pane?.errorCode,
    send(data) {
      connection.attachment.sendInput(data);
      observeInput(data);
    },
  });
  const { directory, root } = useTerminalDirectory({
    terminal,
    actions,
    profile,
    readOnly,
    current: activity?.cwd,
    handleRef: connection.handleRef,
  });
  const openFile = actions.onOpenFile;
  const files: TerminalFileLinks | undefined =
    root && openFile
      ? {
          root,
          cwd: activity?.cwd,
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
        }
      : undefined;
  const { onStartRecording: startRecording, onStopRecording: stopRecording } = actions;
  function record(action: (id: string) => void) {
    action(terminal.id);
    connection.handleRef.current?.focus();
  }

  return {
    connection: {
      ...connection,
      attachment: {
        ...connection.attachment,
        sendInput: early.sendInput,
      },
    },
    holdingInput: early.holding,
    bell,
    activity,
    directory,
    files,
    startRecording:
      !readOnly && running && startRecording ? () => record(startRecording) : undefined,
    stop: readOnly || !running ? undefined : () => actions.onStop(terminal.id),
    stopRecording: !readOnly && stopRecording ? () => record(stopRecording) : undefined,
  };
}
