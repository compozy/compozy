import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_moves";
import { formatRelativeClock } from "@/systems/agent/companion-view";
import type { ComputerPayload, ComputerStatus } from "@/systems/computers/types";

import type { SessionMoveComputer, SessionMoveTargetRow } from "./session-move-view";

/** Why a computer of the account cannot take the agent now, before the daemon checks the plan. */
function connectionRefusal(
  name: string,
  status: ComputerStatus,
  lastConnectedAt: string | null | undefined,
  now: number,
  locale: Locale
): string | null {
  switch (status) {
    case "connected":
    case "connecting":
      return null;
    case "offline": {
      const when = formatRelativeClock(lastConnectedAt, now, locale);
      return when
        ? m.agent_moves_refuse_offline_seen({ target: name, when }, { locale })
        : m.agent_moves_refuse_offline({ target: name }, { locale });
    }
    case "disabled":
      return m.agent_moves_refuse_off({ target: name }, { locale });
    case "incompatible":
      return m.agent_moves_refuse_version({ target: name }, { locale });
    case "needs_pro":
      return m.agent_moves_refuse_pro({}, { locale });
    default:
      return m.agent_moves_refuse_connection({ target: name }, { locale });
  }
}

export interface AgentMoveTargetInput {
  computers: readonly Pick<ComputerPayload, "id" | "last_connected_at">[];
  /** The computer that has the agent. It is never a target. */
  sourceId: string;
  /** This computer, by its account ID, when the agent runs on another one. */
  local: { id: string; computer: SessionMoveComputer } | null;
  describe: (computerId: string) => { computer: SessionMoveComputer; status: ComputerStatus };
  /** The refusal of the daemon for the chosen computer. */
  refused: { computerId: string; sentence: string } | null;
  now: number;
}

/** The computers of the account as rows of the picker of the session move. */
export function agentMoveTargets(
  input: AgentMoveTargetInput,
  locale: Locale
): SessionMoveTargetRow[] {
  const refusal = (computerId: string) =>
    input.refused?.computerId === computerId ? input.refused.sentence : null;
  const rows = input.computers.flatMap(({ id, last_connected_at }) => {
    if (id === input.sourceId || id === input.local?.id) return [];
    const { computer, status } = input.describe(id);
    return [
      {
        ...computer,
        computerId: id,
        status,
        refusal:
          connectionRefusal(computer.name, status, last_connected_at, input.now, locale) ??
          refusal(id),
      },
    ];
  });
  if (!input.local) return rows;
  const { id, computer } = input.local;
  return [
    {
      ...computer,
      computerId: id,
      status: "connected",
      refusal: refusal(id),
      isThisComputer: true,
    },
    ...rows,
  ];
}
