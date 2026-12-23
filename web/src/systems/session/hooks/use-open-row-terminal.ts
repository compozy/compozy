import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import { toast } from "@compozy/ui";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { findComputerById, useComputers } from "@/systems/computers";
import { useOpenSessionTerminal } from "@/systems/os";

export interface UseOpenRowTerminalOptions {
  terminalId: string;
  /** The session's project. It binds the window, so All projects resolves it, live or reaped. */
  workspaceId?: string;
  computerId?: ComputerId;
  /** The other terminals of the session. A window that shows one of them is used again. */
  siblingIds?: readonly string[];
}

/** Opens the terminal of a transcript row beside its session, when this person may operate it. */
export function useOpenRowTerminal({
  terminalId,
  workspaceId,
  computerId: requestedComputerId,
  siblingIds,
}: UseOpenRowTerminalOptions): { computerId: ComputerId; open?: () => void } {
  const locale = useLocale();
  const computerId = useCurrentComputerId(requestedComputerId);
  const isRemote = isRemoteComputerId(computerId);
  const computers = useComputers({ enabled: isRemote });
  const canOperate =
    !isRemote ||
    findComputerById(computers.computers, computerId)?.scopes.includes("terminal:operate") === true;
  const openTerminal = useOpenSessionTerminal();
  if (!openTerminal || !canOperate) return { computerId };
  return {
    computerId,
    open: () => {
      openTerminal({ workspaceId, computerId, terminalId, siblingIds }).catch(() =>
        toast.error(m.transcript_cards_terminal_open_failed({}, { locale }))
      );
    },
  };
}
