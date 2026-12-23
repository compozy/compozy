import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { findComputerById, useComputers } from "@/systems/computers";
import { useOpenSessionTerminal } from "@/systems/os";
import { useProfileReadScopeParams } from "@/systems/profiles";
import type { TerminalInputRequest } from "@/systems/terminal/parts";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

import { useSessionTerminalInputs } from "../hooks/use-session-terminal-inputs";
import type { SessionPayload } from "../types";
import { SessionTerminalInputList } from "./session-terminal-input-list";
import { SessionTerminalInputOutput } from "./session-terminal-input-output";

/** Shows the terminals of the session and its subagents that wait for the person. */
export function SessionTerminalInputDock({
  session,
  computerId,
  enabled,
}: {
  session: SessionPayload;
  computerId: ComputerId;
  enabled: boolean;
}) {
  const locale = useLocale();
  const scope = {
    // The terminals of a session without a project live in User.
    workspaceId: workspaceSelectorForScope(ownerDataScope(session.workspace_id)),
    profile: session.profile_name,
    computerId,
  };
  const { items, terminals, answer, refuse, leave } = useSessionTerminalInputs({
    scope,
    sessionId: session.id,
    enabled,
  });
  const openTerminal = useOpenSessionTerminal();
  const isRemote = isRemoteComputerId(computerId);
  const { computers } = useComputers({ enabled: isRemote && items.length > 0 });
  // All profiles only reads, as in the Terminal window and the buttons of the header.
  const canAnswer =
    !useProfileReadScopeParams().all_profiles &&
    (!isRemote ||
      findComputerById(computers, computerId)?.scopes.includes("terminal:operate") === true);
  const showTerminal = openTerminal
    ? (request: TerminalInputRequest) => {
        openTerminal({
          workspaceId: session.workspace_id ?? "",
          computerId,
          terminalId: request.terminal_id,
          siblingIds: terminals.flatMap(({ terminal }) =>
            terminal.id === request.terminal_id ? [] : [terminal.id]
          ),
        }).catch(() => toast.error(m.session_work_terminal_open_failed({}, { locale })));
      }
    : undefined;
  return (
    <SessionTerminalInputList
      canAnswer={canAnswer}
      items={items}
      onAnswer={answer}
      onLeave={leave}
      onOpenTerminal={showTerminal}
      onRefuse={refuse}
      renderOutput={({ request, program }) => (
        <SessionTerminalInputOutput
          request={request}
          scope={scope}
          title={program ?? request.terminal_id}
        />
      )}
      sessionId={session.id}
    />
  );
}
