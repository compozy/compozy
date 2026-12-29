import { useQueries } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";
import type { ComputerFixture, LocalComputerFixture } from "@/systems/computers/types";

import { isRemoteSessionScopeDenied } from "../lib/session-list-computer-filter";
import { sessionMessagesOptions } from "../lib/session-messages-options";
import type { SessionMessageItem } from "../types";

interface MessagesResult {
  data?: SessionMessageItem[] | null;
  dataUpdatedAt: number;
}

/** Only plain data, so the shared result keeps its identity until a read changes. */
function messageResults(results: readonly MessagesResult[]): MessagesResult[] {
  return results.map(({ data, dataUpdatedAt }) => ({ data, dataUpdatedAt }));
}

function answersMessages(computer: ComputerFixture | LocalComputerFixture): boolean {
  if (!("status" in computer)) return true;
  return (
    computer.enabled && computer.status === "connected" && !isRemoteSessionScopeDenied(computer)
  );
}

/**
 * The recent messages of each computer. A computer that cannot give them has no entry, because a
 * view without these messages is still complete.
 */
export function useSessionMessages(computers: readonly (ComputerFixture | LocalComputerFixture)[]) {
  const answering = computers.filter(answersMessages);
  const results = useQueries({
    queries: answering.map(({ id }) => sessionMessagesOptions(id)),
    combine: messageResults,
  });
  const byComputer = new Map<ComputerId, readonly SessionMessageItem[]>();
  for (const [index, { id }] of answering.entries()) {
    const messages = results[index]?.data;
    if (messages) byComputer.set(id, messages);
  }
  return {
    byComputer,
    /** When the newest answer or event came, in milliseconds. */
    updatedAtMs: Math.max(0, ...results.map(({ dataUpdatedAt }) => dataUpdatedAt)),
  };
}
