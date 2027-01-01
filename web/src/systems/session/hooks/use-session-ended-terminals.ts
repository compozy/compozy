import { useAuiState } from "@assistant-ui/react";
import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";

import { useWorktreeScopeId } from "@/hooks/use-window-scope";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { findComputerById, useComputers } from "@/systems/computers";
import { useOpenSessionTerminal } from "@/systems/os";
import { useProfileReadScopeParams } from "@/systems/profiles";
import {
  terminalRunAgainRefusalNote,
  useSessionTerminals,
  useTerminalRunAgain,
} from "@/systems/terminal/parts";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import { latestPartTimestampMs } from "../lib/message-part-timestamp";
import { agentWorkedSince, sessionEndedTerminals } from "../lib/session-ended-terminals";
import { requestSessionTerminalList } from "../lib/session-terminal-toggle-request";
import type { SessionPayload } from "../types";

const WORK_PARTS = new Set(["text", "reasoning", "tool-call"]);

/** When the conversation last moved. A restart writes its own events, and they are no work. */
function useLastWorkAt(): number | null {
  return useAuiState(({ thread }) =>
    latestPartTimestampMs(
      thread.messages.at(-1)?.content.filter(part => WORK_PARTS.has(part.type)) ?? []
    )
  );
}

export interface UseSessionEndedTerminalsOptions {
  session: SessionPayload;
  computerId: ComputerId;
  enabled: boolean;
  /** The conversation only reads, so no command runs from it. */
  readOnly: boolean;
}

/** The terminals of one session that a restart ended, and what this person can do with them. */
export function useSessionEndedTerminals({
  session,
  computerId,
  enabled,
  readOnly,
}: UseSessionEndedTerminalsOptions) {
  const locale = useLocale();
  const windowId = useWorktreeScopeId();
  const lastWorkAt = useLastWorkAt();
  // The terminals of a session without a project live in User.
  const workspaceId = workspaceSelectorForScope(ownerDataScope(session.workspace_id));
  const model = useSessionTerminals(
    { workspaceId, profile: session.profile_name, computerId },
    session.id,
    { enabled }
  );
  const terminals = sessionEndedTerminals(model.terminals, session.id);
  const openTerminal = useOpenSessionTerminal();
  const isRemote = isRemoteComputerId(computerId);
  const { computers } = useComputers({ enabled: isRemote && terminals.length > 0 });
  const allProfiles = useProfileReadScopeParams().all_profiles;
  const canOpen =
    openTerminal !== null &&
    (!isRemote ||
      findComputerById(computers, computerId)?.scopes.includes("terminal:operate") === true);

  const open = (terminalId: string) => {
    openTerminal?.({
      workspaceId: session.workspace_id ?? "",
      computerId,
      terminalId,
      siblingIds: model.terminals.flatMap(({ terminal }) =>
        terminal.id === terminalId ? [] : [terminal.id]
      ),
    }).catch(() => toast.error(m.session_work_terminal_open_failed({}, { locale })));
  };
  const again = useTerminalRunAgain({
    workspaceId,
    computerId,
    onStarted: terminal => open(terminal.id),
    onRefused: (refusal, { ended }) => {
      if (ended) toast.error(terminalRunAgainRefusalNote(refusal, ended, locale));
    },
  });

  const [first] = terminals;
  const canOperate = canOpen && !readOnly && !session.archived_at && !allProfiles;
  return {
    terminals,
    agentKnows: first !== undefined && agentWorkedSince(lastWorkAt, first),
    starting: first !== undefined && again.isStarting(first.terminal),
    open: canOpen ? open : undefined,
    runAgain: canOperate && first?.ended.can_run_again ? again.runAgain : undefined,
    showAll: canOpen ? () => requestSessionTerminalList(windowId) : undefined,
  };
}
