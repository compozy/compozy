import { queryOptions, type QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { rereadWithoutAbort } from "@/lib/reread-without-abort";

import { fetchSessionMessages } from "../adapters/session-messages-api";
import type { SessionMessageItem } from "../types";
import { sessionKeys } from "./query-keys";
import { REMOTE_SESSION_REFETCH_MS } from "./session-catalog-options";
import { remoteCatalogRefetchInterval } from "./session-remote-catalog-live";

/** Longer than a view shows a message, because the clock of another computer can differ. */
const KEPT_MS = 2 * 60_000;

/**
 * The recent messages of one computer. Null when its version does not have the list. The catalog
 * stream adds each new message, so a poll runs only for a computer without a live stream.
 */
export function sessionMessagesOptions(computerId: ComputerId = LOCAL_COMPUTER_ID) {
  const remote = isRemoteComputerId(computerId);
  const pollInterval = remoteCatalogRefetchInterval(computerId, REMOTE_SESSION_REFETCH_MS);
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).messages(),
    queryFn: ({ signal }): Promise<SessionMessageItem[] | null> =>
      fetchSessionMessages(new Date(Date.now() - KEPT_MS), signal, remote ? computerId : undefined),
    refetchInterval: query => (!remote || query.state.data === null ? false : pollInterval(query)),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** Adds a message of the stream to the list of the computer that received it. */
export function addSessionMessage(
  client: QueryClient,
  message: SessionMessageItem,
  computerId?: ComputerId
): void {
  const { queryKey } = sessionMessagesOptions(computerId);
  const oldestMs = Date.now() - KEPT_MS;
  client.setQueryData(queryKey, known => {
    // Without a list no view shows the messages.
    if (!known) return known;
    const others = known.filter(
      ({ id, created_at }) => id !== message.id && Date.parse(created_at) >= oldestMs
    );
    return [...others, message];
  });
  // A read in progress can miss this message and then replace the list.
  if (client.isFetching({ queryKey, exact: true }) > 0) {
    void rereadWithoutAbort(client, { queryKey, exact: true });
  }
}
