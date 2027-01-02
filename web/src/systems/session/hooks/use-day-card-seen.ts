import { useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import { agentKeys, type AgentDayCard, type AgentInstancePayload } from "@/systems/agent";

import { dayCardNotice } from "../lib/session-notice";
import { useNoticeSeen } from "./use-notice-seen";

/** Sends the receipt of the card on the screen. The result is the ref of what shows the card. */
export function useDayCardSeen(
  instance: AgentInstancePayload | null | undefined,
  computerId: ComputerId | undefined,
  card: AgentDayCard | null
) {
  const client = useQueryClient();
  return useNoticeSeen(dayCardNotice(instance, computerId, card), ({ newItemsOf }) => {
    if (!newItemsOf) return;
    // The next read has no "New". No read starts now, because the person still reads the card.
    void client.invalidateQueries({
      queryKey: agentKeys.forComputer(computerId).dayCardReads(newItemsOf),
      refetchType: "none",
    });
  });
}
