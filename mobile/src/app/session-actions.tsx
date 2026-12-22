import { useLocalSearchParams, useRouter } from "expo-router";
import { useEffect, useRef } from "react";

import { SessionActionsSheet } from "@/features/sessions/list/session-actions-sheet";
import type { SessionAction } from "@/features/sessions/list/session-menu";
import {
  isSheetVerb,
  sessionRefOf,
  sessionSheetHref,
  titledSessionParams,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";
import { useListedSession } from "@/features/sessions/list/use-session-search";
import { useSessionActions } from "@/features/sessions/list/use-session-actions";
import { useNow } from "@/lib/use-now";

/** The long press menu of one row. */
export default function SessionActionsRoute() {
  const router = useRouter();
  const params = useLocalSearchParams<SessionRouteParams>();
  const now = useNow();
  const run = useSessionActions();
  const row = useListedSession(sessionRefOf(params), now);
  const gone = row === null;
  /** The sheet closes once. A second "back" would close the screen under it. */
  const closed = useRef(false);

  // The session left the list on the computer while the sheet was open.
  useEffect(() => {
    if (!gone || closed.current || !router.canGoBack()) return;
    closed.current = true;
    router.back();
  }, [gone, router]);

  if (!row) return null;

  const act = (action: SessionAction) => {
    if (closed.current) return;
    if (action === "share-pull-request") {
      // iOS presents the share sheet over this one, so this one closes after it.
      void run(action, row).finally(() => {
        if (closed.current) return;
        closed.current = true;
        router.back();
      });
      return;
    }
    closed.current = true;
    if (action === "open") {
      // The session takes the place of the sheet, so "Back" returns to the list.
      router.replace({ pathname: "/session", params: titledSessionParams(row) });
    } else if (isSheetVerb(action)) {
      router.replace(sessionSheetHref(action, row));
    } else {
      router.back();
      void run(action, row);
    }
  };

  return <SessionActionsSheet row={row} now={now} onAction={act} />;
}
