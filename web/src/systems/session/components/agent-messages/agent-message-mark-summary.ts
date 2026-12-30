// Summarizes the hidden agent messages and localized labels for one transcript mark (`_uiux.md` S1).

import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";

import { isSingular } from "@/lib/plural";
import type {
  AgentMessageIndex,
  AgentMessageMark as AgentMessageMarkData,
  AgentMessagePeer,
} from "@/systems/session/lib/agent-message-types";

import {
  getDeletedSessionLabel,
  peerComputerName,
  type SessionMessageParty,
} from "../session-messages/session-message-party";

const MAX_VISIBLE_FACES = 6;

export interface AgentMessageMarkFaceItem {
  key: string;
  party: SessionMessageParty;
  count: number;
  firstItemKey: string;
}

export interface AgentMessageMarkFaceSummary {
  peerKey: string;
  peer: AgentMessagePeer;
  firstItemKey: string;
  count: number;
}

export interface AgentMessageMarkSummary {
  firstItemKey: string;
  total: number;
  failedCount: number;
  visibleFaces: readonly AgentMessageMarkFaceSummary[];
  overflowCount: number;
}

function markPeerKey(peer: AgentMessagePeer): string {
  const computer = peer.computerId
    ? `id:${peer.computerId}`
    : peer.computerName
      ? `name:${peer.computerName}`
      : "";
  return `${computer}\u001f${peer.sessionId}`;
}

/** Summarizes a mark's messages in first-seen session order (one face per session, max 6). */
export function summarizeAgentMessageMark(
  mark: AgentMessageMarkData,
  index: AgentMessageIndex
): AgentMessageMarkSummary {
  const faces: AgentMessageMarkFaceSummary[] = [];
  const byPeer = new Map<string, AgentMessageMarkFaceSummary>();
  let total = 0;
  let failedCount = 0;
  for (const key of mark.itemKeys) {
    const item = index.itemByKey.get(key);
    if (!item) continue;
    total += 1;
    if (item.send === "failed") failedCount += 1;
    for (const peer of item.peers) {
      const peerKey = markPeerKey(peer);
      const existing = byPeer.get(peerKey);
      if (existing) {
        existing.count += 1;
      } else {
        const entry: AgentMessageMarkFaceSummary = {
          peerKey,
          peer,
          firstItemKey: item.key,
          count: 1,
        };
        byPeer.set(peerKey, entry);
        faces.push(entry);
      }
    }
  }
  return {
    firstItemKey: mark.itemKeys[0] ?? "",
    total,
    failedCount,
    visibleFaces: faces.slice(0, MAX_VISIBLE_FACES),
    overflowCount: Math.max(0, faces.length - MAX_VISIBLE_FACES),
  };
}

function markPartyDisplayName(party: SessionMessageParty, locale: Locale): string {
  const baseTitle = party.pending
    ? m.transcript_messages_agent_session_pending({}, { locale })
    : (party.title ?? getDeletedSessionLabel({}, { locale }));
  if (!party.computer) return baseTitle;
  return m.transcript_messages_phrase_on_computer(
    { phrase: baseTitle, computer: peerComputerName(party.computer, locale) },
    { locale }
  );
}

/** Localized accessible name and tooltip for one face button on a mark. */
export function markFaceLabel(party: SessionMessageParty, count: number, locale: Locale): string {
  const countText = count.toLocaleString(locale);
  const title = markPartyDisplayName(party, locale);
  return (
    isSingular(count, locale)
      ? m.transcript_messages_agent_face_one
      : m.transcript_messages_agent_face_other
  )({ title, count: countText }, { locale });
}

/** Compact visible count copy beside the faces of a mark. */
export function markCountLabel(total: number, overflowCount: number, locale: Locale): string {
  const count = total.toLocaleString(locale);
  const singular = isSingular(total, locale);
  if (overflowCount > 0) {
    const more = overflowCount.toLocaleString(locale);
    return (
      singular
        ? m.transcript_messages_agent_more_count_one
        : m.transcript_messages_agent_more_count_other
    )({ more, count }, { locale });
  }
  return (
    singular ? m.transcript_messages_agent_count_one : m.transcript_messages_agent_count_other
  )({ count }, { locale });
}

/** Compact visible failure count copy when any message behind a mark failed to send. */
export function markNotSentLabel(failedCount: number, locale: Locale): string {
  const count = failedCount.toLocaleString(locale);
  return (
    isSingular(failedCount, locale)
      ? m.transcript_messages_agent_not_sent_one
      : m.transcript_messages_agent_not_sent_other
  )({ count }, { locale });
}

function moreSessionsLabel(count: number, locale: Locale): string {
  const countText = count.toLocaleString(locale);
  return (
    isSingular(count, locale)
      ? m.transcript_messages_agent_more_sessions_one
      : m.transcript_messages_agent_more_sessions_other
  )({ count: countText }, { locale });
}

function pendingSessionsLabel(count: number, locale: Locale): string {
  if (count <= 1) return m.transcript_messages_agent_session_pending({}, { locale });
  return m.transcript_messages_agent_sessions_pending_other(
    { count: count.toLocaleString(locale) },
    { locale }
  );
}

function markPeersIdentity(
  parties: readonly SessionMessageParty[],
  overflowCount: number,
  locale: Locale
): string {
  const named: string[] = [];
  let pendingCount = 0;
  for (const party of parties) {
    if (party.pending && !party.computer) {
      pendingCount += 1;
    } else {
      named.push(markPartyDisplayName(party, locale));
    }
  }
  const extraCount = pendingCount + overflowCount;
  if (named.length === 0) return pendingSessionsLabel(extraCount, locale);
  const parts = extraCount > 0 ? [...named, moreSessionsLabel(extraCount, locale)] : named;
  return new Intl.ListFormat(locale, { style: "long", type: "conjunction" }).format(parts);
}

/** Localized accessible name for the mark toggle button, naming peers, total, and failures. */
export function markCountAriaLabel(
  parties: readonly SessionMessageParty[],
  total: number,
  overflowCount: number,
  failedCount: number,
  locale: Locale
): string {
  const peers = markPeersIdentity(parties, overflowCount, locale);
  const count = total.toLocaleString(locale);
  const summary = (
    isSingular(total, locale)
      ? m.transcript_messages_agent_mark_label_one
      : m.transcript_messages_agent_mark_label_other
  )({ peers, count }, { locale });
  if (failedCount <= 0) return summary;
  return m.transcript_messages_agent_mark_label_not_sent(
    { summary, notSent: markNotSentLabel(failedCount, locale) },
    { locale }
  );
}
