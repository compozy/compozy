import * as m from "@compozy/i18n/messages/mobile_session";
import { useLocale } from "@compozy/i18n/react";
import * as Crypto from "expo-crypto";
import {
  createElement,
  useCallback,
  useEffect,
  useMemo,
  useState,
  useSyncExternalStore,
} from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef, SessionSummary } from "@/data/sessions";
import { useAgentName } from "@/features/agents/session-agent-face";
import { useNow } from "@/lib/use-now";

import { TalkLink } from "./agent-messages/talk-link";
import type { TalkTarget } from "./agent-messages/talk-target";
import { discardImage } from "./composer/prepare-image";
import { useSessionComposer } from "./composer/use-session-composer";
import { shareOpenSession } from "./details/open-sessions";
import { forkSource } from "./details/session-details-model";
import { useOpenSessionActions } from "./details/use-open-session-actions";
import { agentSummary, rowSignal } from "./list/session-agent-rows";
import { useForkSession } from "./list/use-fork-session";
import { useFreshSessionsList } from "./list/use-sessions-list";
import { openSessionViewReader } from "./open-session-view";
import type { SessionScreenProps } from "./session-screen";
import { sessionScreenModel } from "./session-screen-state";
import { sessionPlace, sessionTitle, staleStatus } from "./session-status";
import { SessionStore } from "./session-store";
import { LiveTranscript } from "./transcript/live-transcript";

const createId = () => Crypto.randomUUID();

interface HeaderInput {
  initialTitle?: string;
  computerName: string;
  /** The session with the state of its always-on agent. Null before it loads. */
  summary: SessionSummary | null;
  /** The words for a computer that does not answer. */
  staleLabel: string | null;
  ready: boolean;
}

/** Who the session is. An always-on session shows its agent, with the state of its list row. */
function useSessionHeader(
  ref: SessionRef,
  { initialTitle, computerName, summary, staleLabel, ready }: HeaderInput
) {
  const locale = useLocale();
  const now = useNow();
  const alwaysOn = Boolean(summary?.instance_id);
  // Only the list read has the state of an always-on agent.
  useFreshSessionsList(alwaysOn);
  const agentLabel = useAgentName({ ...ref, agentName: summary?.agent_name ?? "" });
  const base = { session: ref, computerName };
  if (!summary) {
    const title = initialTitle ?? m.mobile_session_title({}, { locale });
    return { ...base, title, projectName: null, agentName: null, status: null };
  }
  const status = staleLabel
    ? staleStatus(staleLabel)
    : rowSignal(summary, agentSummary(summary, now, locale), locale);
  return {
    ...base,
    title: alwaysOn ? agentLabel : sessionTitle(summary, locale),
    projectName: sessionPlace(summary, locale),
    agentName: summary.agent_name,
    status: ready ? status : null,
  };
}

/** Connects one session to its screen. The route gives it a new instance for each session. */
export function useSessionScreen(
  ref: SessionRef,
  {
    initialTitle,
    onClosed,
    onOpenTalk,
  }: { initialTitle?: string; onClosed(): void; onOpenTalk(target: TalkTarget): void }
) {
  const locale = useLocale();
  const { sessions, storage } = useDataSource();
  const [store] = useState(
    () => new SessionStore(ref, { api: sessions, storage, createId, discardImage })
  );
  const [readView] = useState(() => openSessionViewReader(store.getSnapshot));
  const session = useSyncExternalStore(store.subscribe, readView);
  const [retrying, setRetrying] = useState(false);
  const fork = useForkSession();
  const { computerId, workspaceId, sessionId } = ref;

  useEffect(
    () => shareOpenSession({ computerId, workspaceId, sessionId }, store),
    [computerId, workspaceId, sessionId, store]
  );

  const { summary } = session;
  const { computerName, live, staleLabel, listed, target, verbs, onAction } = useOpenSessionActions(
    {
      session: ref,
      store,
      summary,
      onClosed,
    }
  );
  const model = useMemo(() => sessionScreenModel(session), [session]);
  // The draft lives in this hook, so it stays while a request takes the place of the composer.
  const composer = useSessionComposer({ session: ref, store, view: session, computerName });

  const header = useSessionHeader(ref, {
    initialTitle,
    computerName,
    summary: target?.session ?? null,
    staleLabel,
    ready: model.state.status === "ready",
  });

  const worktreeId = summary?.worktree_id;
  const canFork = verbs.some(group => group.some(({ action }) => action === "fork"));

  const retry = useCallback(async () => {
    setRetrying(true);
    await store.connect().finally(() => setRetrying(false));
  }, [store]);
  // The rows of the transcript get this function. A new one draws all of them again.
  const forkAt = useCallback(
    (messageId: string) =>
      void fork({ computerId, workspaceId, sessionId }, { messageId, worktreeId }),
    [computerId, fork, sessionId, workspaceId, worktreeId]
  );

  const renderTranscript: SessionScreenProps["renderTranscript"] = props =>
    createElement(LiveTranscript, { ...props, store, computerName });

  return {
    /** Null while there is no session to act on. */
    menu: summary && model.state.status === "ready" ? { verbs, onAction, live } : null,
    /** The line of the source stands above the first message, so it waits for that message. */
    source: summary && session.atStart ? forkSource({ computerId, summary, listed, locale }) : null,
    header,
    screen: {
      state: model.state,
      computerName,
      retrying,
      onRetry: () => void retry(),
      onLoadOlder: () => void store.loadOlder(),
      onRetryPrompt: store.retryPrompt,
      loadAttachment: store.loadAttachment,
      renderTranscript,
      asks: {
        session: ref,
        computerName,
        place: [header.projectName, computerName].filter(Boolean).join(" · "),
        interactions: model.interactions,
        permissions: model.permissions,
        onChanged: store.refresh,
        renderTalk: (turnId: string) =>
          createElement(TalkLink, { store, turnId, onOpen: onOpenTalk }),
      },
      composer: composer.props,
      onQuote: composer.onQuote,
      onOpenTalk,
      onFork: canFork ? forkAt : undefined,
      forkDisabled: model.interactions.length > 0 || session.queued.length > 0,
    },
  };
}
