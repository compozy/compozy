import { useLocale } from "@compozy/i18n/react";
import { useLocalSearchParams } from "expo-router";

import { useDataSource } from "@/data/data-source-context";
import { SessionLaterSheet, type LaterInput } from "@/features/sessions/list/session-later-sheet";
import {
  sessionRefOf,
  type SessionRouteParams,
} from "@/features/sessions/list/session-sheet-routes";
import { offerLaterUndo } from "@/features/sessions/list/use-session-actions";
import { useSessionChange } from "@/features/sessions/list/use-session-change";
import { untitledSession } from "@/features/sessions/session-status";
import { useSheetClose } from "@/features/shell/use-sheet-close";
import { useNow } from "@/lib/use-now";

/** "Move to Later". `title` names the session in the text. */
export default function SessionLaterRoute() {
  const { close } = useSheetClose();
  const { sessions } = useDataSource();
  const locale = useLocale();
  const params = useLocalSearchParams<SessionRouteParams & { title?: string }>();
  const ref = sessionRefOf(params);
  const now = useNow();
  const { busy, error, submit } = useSessionChange(ref);
  const move = async (input: LaterInput) => {
    const moved = await submit(async api => {
      const { later, pinned_at } = await api.moveToLater(ref, input);
      return { later, pinned_at };
    });
    if (!moved) return;
    close();
    offerLaterUndo(sessions, ref);
  };
  return (
    <SessionLaterSheet
      title={params.title ?? untitledSession(locale)}
      now={now}
      busy={busy}
      error={error}
      onConfirm={input => void move(input)}
    />
  );
}
