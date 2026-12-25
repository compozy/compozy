import { useLocalSearchParams, useRouter } from "expo-router";
import { useEffect } from "react";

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
import { useSheetClose } from "@/features/shell/use-sheet-close";
import { useNow } from "@/lib/use-now";

/** The long press menu of one row. */
export default function SessionActionsRoute() {
  const router = useRouter();
  const params = useLocalSearchParams<SessionRouteParams>();
  const now = useNow();
  const run = useSessionActions();
  const row = useListedSession(sessionRefOf(params), now);
  const gone = row === null;
  const { isOpen, leave, close } = useSheetClose();

  // The session left the list on the computer while the sheet was open.
  useEffect(() => {
    if (gone) close();
  }, [close, gone]);

  if (!row) return null;

  const act = (action: SessionAction) => {
    if (!isOpen()) return;
    if (action === "share-pull-request") {
      // iOS presents the share sheet over this one, so this one closes after it.
      void run(action, row).finally(close);
    } else if (action === "open") {
      // The session takes the place of the sheet, so "Back" returns to the list.
      leave(() => router.replace({ pathname: "/session", params: titledSessionParams(row) }));
    } else if (isSheetVerb(action)) {
      leave(() => router.replace(sessionSheetHref(action, row)));
    } else {
      close();
      void run(action, row);
    }
  };

  return <SessionActionsSheet row={row} now={now} onAction={act} />;
}
