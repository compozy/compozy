import { isSuspended } from "./api-error";
import type { SessionListChange, StreamHandle, StreamHandlers } from "./sessions";

type ListHandlers = StreamHandlers<SessionListChange>;
type WatchList = (computerId: string, handlers: ListHandlers) => StreamHandle;
type Join = (handlers: ListHandlers) => StreamHandle;

/**
 * Gives every owner in the app the same change stream of a computer: the session list, the open
 * session, and "Needs you". The last owner closes it. A stream that drops ends for all of them, so
 * the next owner opens a new one.
 */
export function sharedListStream(open: WatchList): WatchList {
  const streams = new Map<string, Join>();

  function start(computerId: string): Join {
    // An object names each owner, because one caller can pass the same handlers two times.
    const owners = new Set<{ handlers: ListHandlers }>();
    let ended = false;

    const join: Join = handlers => {
      const owner = { handlers };
      owners.add(owner);
      return {
        close() {
          if (!owners.delete(owner) || owners.size > 0 || ended) return;
          end();
          source.close();
        },
      };
    };

    function end() {
      ended = true;
      if (streams.get(computerId) === join) streams.delete(computerId);
    }

    const source: StreamHandle = open(computerId, {
      onEvent: change => {
        for (const { handlers } of owners) handlers.onEvent(change);
      },
      onError: error => {
        // A stream that waits for the foreground goes on by itself.
        const dropped = !isSuspended(error);
        if (dropped) {
          end();
          source.close();
        }
        for (const { handlers } of owners) handlers.onError(error);
        if (dropped) closeOwners();
      },
      onClose: () => {
        end();
        closeOwners();
      },
    });

    /** Only the owners that did not close by themselves are left. */
    function closeOwners() {
      for (const { handlers } of owners) handlers.onClose();
      owners.clear();
    }

    return join;
  }

  return (computerId, handlers) => {
    const join = streams.get(computerId) ?? start(computerId);
    streams.set(computerId, join);
    return join(handlers);
  };
}
