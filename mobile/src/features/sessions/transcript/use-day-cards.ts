import type { TranscriptEntry } from "@compozy/client-core";
import type { DayCard } from "@compozy/client-core/always-on";
import { useEffect, useMemo, useState } from "react";
import { AppState } from "react-native";

import { toComputerApiError } from "@/data/api-error";
import { useOptionalDataSource } from "@/data/data-source-context";
import type { SessionRef, SessionsApi, TranscriptMessage } from "@/data/sessions";

import { dayCardNeeds, type DayCards } from "./day-cards";

/** After a dropped stream or an unanswered read, this time passes before the next try. */
const RETRY_MS = 4_000;

/** The newest days. They hold the reports of a usual page. */
const RECENT_DAYS = 14;
/** All the days that the computer keeps and sends. */
const KEPT_DAYS = 90;

const NO_CARDS: ReadonlyMap<string, DayCard> = new Map();

async function readDayCards(
  api: SessionsApi,
  computerId: string,
  instanceId: string,
  anchors: string
): Promise<ReadonlyMap<string, DayCard>> {
  const byAnchor = (cards: readonly DayCard[]) =>
    new Map(cards.map(card => [card.anchor_report_id, card]));
  const recent = await api.dayCards(computerId, instanceId, RECENT_DAYS);
  const cards = byAnchor(recent);
  if (recent.length < RECENT_DAYS || anchors.split(" ").every(id => cards.has(id))) return cards;
  return byAnchor(await api.dayCards(computerId, instanceId, KEPT_DAYS));
}

interface HeldCards {
  /** The agent of the cards. */
  owner: string;
  /** The transcript that the last finished read was for. */
  needs: string;
  cards: ReadonlyMap<string, DayCard>;
}

/**
 * The present day cards of the always-on agent of an open session. They are read at a cold open, for
 * each new report, for each change of the agent, and when the app comes back. Old cards stay until
 * the next answer.
 */
export function useDayCards(
  session: SessionRef | undefined,
  entries: readonly TranscriptEntry<TranscriptMessage>[]
): DayCards {
  const api = useOptionalDataSource()?.sessions;
  const { computerId, sessionId } = session ?? {};
  const { instanceId, anchors, lastReport } = useMemo(() => dayCardNeeds(entries), [entries]);
  const [held, setHeld] = useState<HeldCards | null>(null);
  const [revision, setRevision] = useState(0);
  const [streamRound, setStreamRound] = useState(0);
  const owner = `${computerId}:${instanceId}`;
  const needs = `${anchors} ${lastReport}`;

  // react-doctor-disable-next-line react-doctor/effect-needs-cleanup -- The cleanup clears the timer, and a late answer cannot start one because of `current`.
  useEffect(() => {
    if (!api || !computerId || !instanceId) return;
    let current = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    readDayCards(api, computerId, instanceId, anchors).then(
      cards => {
        if (current) setHeld({ owner, needs, cards });
      },
      (error: unknown) => {
        if (!current) return;
        const { status } = toComputerApiError(error);
        // An older computer has no day cards, and a computer can refuse the agent of a profile.
        const refused = status > 0 && status < 500;
        setHeld(last => ({
          owner,
          needs,
          cards: !refused && last?.owner === owner ? last.cards : NO_CARDS,
        }));
        if (!refused) timer = setTimeout(() => setRevision(value => value + 1), RETRY_MS);
      }
    );
    return () => {
      current = false;
      clearTimeout(timer);
    };
  }, [api, computerId, instanceId, anchors, owner, needs, revision, streamRound]);

  useEffect(() => {
    if (!api || !computerId || !sessionId || !instanceId) return;
    let current = true;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const reload = () => setRevision(value => value + 1);
    const stream = api.watchList(computerId, {
      onEvent: ({ alwaysOn, sessionIds }) => {
        if (sessionIds.length === 0 || (alwaysOn && sessionIds.includes(sessionId))) reload();
      },
      // The source reconnects by itself or closes. Only a close needs a new stream.
      onError: () => undefined,
      onClose: () => {
        if (current) timer ??= setTimeout(() => setStreamRound(value => value + 1), RETRY_MS);
      },
    });
    // The stream does not repeat what changed while the app was away.
    const appState = AppState.addEventListener("change", next => {
      if (next === "active") reload();
    });
    return () => {
      current = false;
      clearTimeout(timer);
      stream.close();
      appState.remove();
    };
  }, [api, computerId, sessionId, instanceId, streamRound]);

  const cards = held?.owner === owner ? held.cards : NO_CARDS;
  const loading =
    Boolean(api && computerId && instanceId) && !(held?.owner === owner && held.needs === needs);
  return useMemo(() => ({ cards, loading }), [cards, loading]);
}
