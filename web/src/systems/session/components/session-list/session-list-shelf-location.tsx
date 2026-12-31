import type { ReactNode } from "react";

import type { WorkspaceBadgeIdentity } from "@/systems/workspace";

import { usePinnedSessionLocations } from "../../hooks/use-pinned-session-locations";
import type { SessionListShelf } from "../../lib/session-list-shelf";
import { SessionListLocationContext, sessionRowLocation } from "../../lib/session-row-location";
import type { SessionPayload } from "../../types";

interface SessionListShelfLocationProps {
  shelf: SessionListShelf;
  sessions: readonly SessionPayload[];
  /** The project segment's identity; absent in a single-project list, which implies it. */
  badgeOf: ((session: SessionPayload) => WorkspaceBadgeIdentity) | undefined;
  /** False for a computer that is offline or read-only: its lines read nothing new. */
  readable?: (session: SessionPayload) => boolean;
  /** Rows render inside their session-folder section, so the line drops that segment. */
  folderShown?: boolean;
  children: ReactNode;
}

/**
 * BR-3: the Pinned and Always-on shelves give each row its location line. Mounted only by the
 * ungrouped bodies (Group by None, no label Group by); a group header already says where a row is.
 */
export function SessionListShelfLocation(props: SessionListShelfLocationProps) {
  if (props.shelf !== "pinned" && props.shelf !== "always_on") return props.children;
  return <ShelfLocationProvider {...props} />;
}

function ShelfLocationProvider({
  sessions,
  badgeOf,
  readable,
  folderShown = false,
  children,
}: SessionListShelfLocationProps) {
  const locationOf = usePinnedSessionLocations(sessions, badgeOf, readable);
  const value = folderShown
    ? (session: SessionPayload) => {
        const location = locationOf(session);
        return sessionRowLocation({
          project: location?.project,
          workspaceFolder: location?.workspaceFolder,
          sessionFolder: undefined,
        });
      }
    : locationOf;
  return <SessionListLocationContext value={value}>{children}</SessionListLocationContext>;
}

/** Every row a thread list renders: roots and their children. */
export function shelfLocationSessions(
  threads: readonly { session: SessionPayload; childSessions: readonly SessionPayload[] }[]
): SessionPayload[] {
  return threads.flatMap(thread => [thread.session, ...thread.childSessions]);
}

/** One computer's ungrouped body: a read-only or offline computer reads no folders. */
export function shelfLocationOfBody(body: {
  view: { shelf: SessionListShelf; badgeOf?: (session: SessionPayload) => WorkspaceBadgeIdentity };
  threads: Parameters<typeof shelfLocationSessions>[0];
  readOnly?: boolean;
}) {
  return {
    shelf: body.view.shelf,
    sessions: shelfLocationSessions(body.threads),
    badgeOf: body.view.badgeOf,
    readable: body.readOnly ? () => false : undefined,
  };
}
