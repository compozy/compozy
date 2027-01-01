import type { AgentMessagePeer } from "@compozy/client-core/transcript";
import { humanizeAgentSlug } from "@compozy/client-core/identity";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { useCallback, useMemo, useSyncExternalStore } from "react";

import { useOptionalDataSource } from "@/data/data-source-context";
import type { SessionRef, SessionSummary } from "@/data/sessions";
import { agentFacesStoreFor, type AgentFacesStore } from "@/features/agents/agent-faces-store";
import { useAgentInk } from "@/features/agents/session-agent-face";

import { loadedSession } from "../list/session-list-model";
import { sessionsListStoreFor, type SessionsListStore } from "../list/sessions-list-store";
import { sessionTitle } from "../session-status";
import {
  peerSessionsStoreFor,
  type PeerSession,
  type PeerSessionsStore,
} from "./peer-sessions-store";

/** The agent of a session, in the place that knows its saved face. */
export interface PeerAgent {
  computerId: string;
  workspaceId: string;
  agentName: string;
}

export interface AgentPeer {
  /** What the user reads: the agent of an always-on session, or the title of any other one. */
  name: string;
  /** Null without an agent name, and for a deleted session. */
  agent: PeerAgent | null;
  /** The color of the name when the session writes. Null means the color of the text. */
  ink: string | null;
  /** An always-on agent that is paused gets its messages later. */
  paused: boolean;
  /** The session to open. Null when this phone cannot read it there. */
  ref: SessionRef | null;
  /** The sentence for a device that no agent can answer. */
  noReply: string | null;
}

interface PeerStores {
  peers: PeerSessionsStore;
  faces: AgentFacesStore;
  list: SessionsListStore;
}

/**
 * The session of a peer on the computer of the transcript. Null for another computer: the record
 * has the ID that the account gives it, and the message already has the title.
 */
function localRef(peer: AgentMessagePeer, session: SessionRef | null): SessionRef | null {
  if (!session || !peer.sessionId) return null;
  if (peer.computerName && !peer.computerId) return null;
  if (peer.computerId && peer.computerId !== session.computerId) return null;
  return {
    computerId: session.computerId,
    workspaceId: peer.workspaceId || session.workspaceId,
    sessionId: peer.sessionId,
  };
}

const onComputer = (peer: AgentMessagePeer, session: SessionRef | null) =>
  Boolean(peer.computerName) ||
  Boolean(peer.computerId && session && peer.computerId !== session.computerId);

/** An always-on agent speaks as itself, and not as its session. The read of one session has no
 * summary of its agent, but it names the agent. */
function currentTitle(
  current: SessionSummary,
  computerId: string,
  faces: AgentFacesStore | null,
  locale: Locale
): string {
  if (!current.instance_id) return sessionTitle(current, locale);
  const { agent_name: agentName, workspace_id: workspaceId } = current;
  return faces?.displayName(computerId, workspaceId, agentName) ?? humanizeAgentSlug(agentName);
}

function peerName(
  peer: AgentMessagePeer,
  current: PeerSession,
  {
    session,
    faces,
    locale,
  }: { session: SessionRef | null; faces: AgentFacesStore | null; locale: Locale }
): string {
  if (current === "deleted") return m.transcript_messages_a_deleted_session({}, { locale });
  if (current && session) return currentTitle(current, session.computerId, faces, locale);
  const phrase =
    peer.titleAtSend ||
    (peer.agentName && humanizeAgentSlug(peer.agentName)) ||
    m.transcript_messages_agent_session_pending({}, { locale });
  if (!onComputer(peer, session)) return phrase;
  const computer = peer.computerName ?? m.transcript_messages_another_computer({}, { locale });
  return m.transcript_messages_phrase_on_computer({ phrase, computer }, { locale });
}

function usePeerStores(): PeerStores | null {
  const data = useOptionalDataSource();
  return useMemo(
    () =>
      data && {
        peers: peerSessionsStoreFor(data.sessions),
        faces: agentFacesStoreFor(data),
        list: sessionsListStoreFor(data.sessions),
      },
    [data]
  );
}

/** Follows the session of each peer, and the saved name of its agent. */
function watchPeer(
  { peers, faces }: PeerStores,
  ref: SessionRef,
  listener: () => void
): () => void {
  let stopFace: (() => void) | null = null;
  const watchFace = () => {
    const current = peers.get(ref);
    if (stopFace || !current || current === "deleted" || !current.instance_id) return;
    const { workspace_id: workspaceId, agent_name: agentName } = current;
    stopFace = faces.watch(ref.computerId, workspaceId, listener, agentName);
  };
  const stopPeer = peers.watch(ref, () => {
    watchFace();
    listener();
  });
  watchFace();
  return () => {
    stopPeer();
    stopFace?.();
  };
}

const SEPARATOR = "\n";

/** The names of sessions, in order. They change when a computer answers. */
export function useAgentPeerNames(
  peers: readonly AgentMessagePeer[],
  session: SessionRef | null
): readonly string[] {
  const locale = useLocale();
  const stores = usePeerStores();
  const watch = useCallback(
    (listener: () => void) => {
      const refs = peers.flatMap(peer => localRef(peer, session) ?? []);
      // The stores keep each callback once, so each peer needs its own.
      const stops = stores ? refs.map(ref => watchPeer(stores, ref, () => listener())) : [];
      return () => stops.forEach(stop => stop());
    },
    [peers, session, stores]
  );
  // One string, because the store compares its values by identity.
  const read = useCallback(
    () =>
      peers
        .map(peer => {
          const ref = localRef(peer, session);
          const current = ref && stores ? stores.peers.get(ref) : null;
          const name = peerName(peer, current, { session, faces: stores?.faces ?? null, locale });
          return name.replaceAll(SEPARATOR, " ");
        })
        .join(SEPARATOR),
    [peers, session, stores, locale]
  );
  return useSyncExternalStore(watch, read).split(SEPARATOR);
}

/** The session of a peer as its computer has it now. */
function useCurrentSession(ref: SessionRef | null, stores: PeerStores | null): PeerSession {
  const { computerId = "", workspaceId = "", sessionId = "" } = ref ?? {};
  const peers = sessionId ? stores?.peers : undefined;
  const watch = useCallback(
    (listener: () => void) =>
      peers?.watch({ computerId, workspaceId, sessionId }, listener) ?? (() => undefined),
    [peers, computerId, workspaceId, sessionId]
  );
  const read = useCallback(
    () => peers?.get({ computerId, workspaceId, sessionId }) ?? null,
    [peers, computerId, workspaceId, sessionId]
  );
  return useSyncExternalStore(watch, read);
}

/** The face of a session: its agent now, or the agent that the message recorded. */
function peerAgent(
  peer: AgentMessagePeer,
  ref: SessionRef | null,
  current: PeerSession
): PeerAgent | null {
  if (current === "deleted") return null;
  const agentName = current?.agent_name || peer.agentName;
  if (!agentName) return null;
  return {
    computerId: ref?.computerId ?? "",
    workspaceId: current?.workspace_id ?? ref?.workspaceId ?? "",
    agentName,
  };
}

/** The session list has the state of each always-on agent. This reads what the list loaded. */
function usePaused(ref: SessionRef | null, stores: PeerStores | null): boolean {
  const { computerId = "", sessionId = "" } = ref ?? {};
  const list = sessionId ? stores?.list : undefined;
  const watch = useCallback(
    (listener: () => void) => list?.subscribe(listener) ?? (() => undefined),
    [list]
  );
  const read = useCallback(() => {
    const state = list?.getSnapshot().list;
    if (state?.status !== "ready") return false;
    const rows = state.computers.find(({ computer }) => computer.computer.id === computerId);
    return Boolean(rows && loadedSession(rows, sessionId)?.instance_summary?.state === "paused");
  }, [list, computerId, sessionId]);
  return useSyncExternalStore(watch, read);
}

function noReplyText(peer: AgentMessagePeer, locale: Locale): string | null {
  const device = peer.computerId ? null : peer.computerName;
  if (!device) return null;
  const title =
    peer.titleAtSend ||
    peer.agentName ||
    m.transcript_messages_agent_session_pending({}, { locale });
  return m.transcript_messages_no_direct_reply({ title, device }, { locale });
}

const NO_AGENT: PeerAgent = { computerId: "", workspaceId: "", agentName: "" };

/** The other session of a message: its name now, its face, and the way to open it. */
export function useAgentPeer(peer: AgentMessagePeer, session: SessionRef | null): AgentPeer {
  const locale = useLocale();
  const ref = localRef(peer, session);
  const stores = usePeerStores();
  const current = useCurrentSession(ref, stores);
  const paused = usePaused(ref, stores);
  const peers = useMemo(() => [peer], [peer]);
  const [name = ""] = useAgentPeerNames(peers, session);
  const agent = peerAgent(peer, ref, current);
  const ink = useAgentInk(agent ?? NO_AGENT);
  const known = current === "deleted" ? null : current;
  return {
    name,
    agent,
    ink,
    paused,
    ref: known && ref ? { ...ref, workspaceId: known.workspace_id } : null,
    noReply: noReplyText(peer, locale),
  };
}
