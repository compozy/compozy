import { useLocale } from "@compozy/i18n/react";
import { useMemo, useSyncExternalStore } from "react";

import type { SessionStore } from "../session-store";
import { SessionTranscript, type SessionTranscriptProps } from "./session-transcript";
import { transcriptRows } from "./transcript-model";
import { useDayCards } from "./use-day-cards";

interface LiveTranscriptProps extends Omit<SessionTranscriptProps, "rows"> {
  store: SessionStore;
  computerName: string;
}

/** The transcript of an open session. New text renders this part of the screen only. */
export function LiveTranscript({ store, computerName, ...props }: LiveTranscriptProps) {
  const locale = useLocale();
  const entries = useSyncExternalStore(store.subscribe, () => store.getSnapshot().entries);
  const turnRunning = useSyncExternalStore(
    store.subscribe,
    () => store.getSnapshot().summary?.turn_running ?? false
  );
  const atStart = useSyncExternalStore(store.subscribe, () => store.getSnapshot().atStart);
  const dayCards = useDayCards(props.session, entries);
  const rows = useMemo(
    () => transcriptRows(entries, turnRunning, locale, computerName, atStart, dayCards),
    [entries, turnRunning, locale, computerName, atStart, dayCards]
  );
  return <SessionTranscript {...props} rows={rows} />;
}
