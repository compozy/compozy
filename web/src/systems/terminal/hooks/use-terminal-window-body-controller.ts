"use client";

import type { ComputerId } from "@/lib/computer-scope";

import type { TerminalActivity } from "../lib/terminal-contract-schema";
import type { TerminalFileLinks } from "../lib/terminal-links";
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
import { useTerminalFileLinks } from "./use-terminal-file-links";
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
  const files = useTerminalFileLinks({
    root,
    cwd: activity?.cwd,
    running,
    activityOptions,
    openFile: actions.onOpenFile,
  });
  const verbs = useTerminalVerbs({
    terminal,
    actions,
    readOnly,
    handleRef: connection.handleRef,
  });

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
    ...verbs,
  };
}

/** The verbs of one terminal. A reader gets none, and an ended terminal can only stop a recording. */
function useTerminalVerbs({
  terminal,
  actions,
  readOnly,
  handleRef,
}: Pick<UseTerminalWindowBodyControllerOptions, "terminal" | "actions" | "readOnly"> & {
  handleRef: TerminalWindowConnection["handleRef"];
}): Pick<TerminalWindowBodyController, "startRecording" | "stop" | "stopRecording"> {
  const { onStartRecording, onStopRecording } = actions;
  const running = terminal.state === "running";
  function record(action: (id: string) => void) {
    action(terminal.id);
    handleRef.current?.focus();
  }
  if (readOnly) return {};
  return {
    startRecording: running && onStartRecording ? () => record(onStartRecording) : undefined,
    stop: running ? () => actions.onStop(terminal.id) : undefined,
    stopRecording: onStopRecording ? () => record(onStopRecording) : undefined,
  };
}
