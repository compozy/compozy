import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import type { AgentIdentityScope } from "@/systems/agent/lib/agent-identity-context";
import type { SessionPeerComputer } from "../../lib/session-peer-computer";
import type { ReportAgent } from "../../lib/session-report-identity";

// The other session a session-message surface names (S1–S4), and the copy
// built from it. COPY.md §6 "Session Message Terms".

/**
 * The other session a message names: its current title, or `null` once its
 * detail read settled as gone ("a deleted session", no link).
 */
export interface SessionMessageParty {
  sessionId: string;
  workspaceId: string;
  /** A resolved User destination and an unknown owner both have an empty workspace ID. */
  ownerResolved?: boolean;
  /**
   * `null` = deleted: the label reads "a deleted session" and is not a link —
   * unless `pending`, when the read has not answered yet and nothing is named.
   */
  title: string | null;
  /** The detail read is in flight and no title was recorded: the label waits (aria-busy). */
  pending?: boolean;
  /** The session's agent; names it and falls back as the avatar mark when no provider is known. */
  agentName: string | null;
  /**
   * The session's runtime provider (effective, then selected): a custom agent such as
   * `billing-reviewer` running on Claude still draws the Claude mark.
   */
  provider?: string | null;
  /**
   * The always-on agent this session is the current main of (S12): its face, from the instance as in
   * its reports, replaces the provider's mark.
   */
  alwaysOn?: ReportAgent | null;
  /** The profile that owns the session and gives its agent a face; absent when it is not known. */
  profileName?: string | null;
  /** Set only when the party lives in another workspace than this transcript (Gap 5). */
  workspaceName?: string | null;
  /** Set only when the party runs on another computer than this transcript. */
  computer?: SessionPeerComputer | null;
}

export interface SessionMessageOpenOptions {
  /** ⌘/Ctrl held: open the session in a new window. */
  newWindow: boolean;
}

export type SessionMessageOpen = (
  party: SessionMessageParty,
  options: SessionMessageOpenOptions
) => void;

export const getDeletedSessionLabel = m.transcript_messages_a_deleted_session;

/** Static parties can supply a workspace directly. User navigation requires a resolved owner. */
export function canOpenSessionParty(party: SessionMessageParty): boolean {
  return (
    !party.pending && party.title !== null && (party.ownerResolved ?? party.workspaceId !== "")
  );
}

/** Provider mark for the avatar; `null` draws the bot glyph. */
export function sessionPartyMark(party: SessionMessageParty): string | null {
  return party.provider || party.agentName;
}

/** The face of the session in its avatar: its agent, and the provider mark behind it. */
export interface SessionPartyFace {
  agent: string | null;
  agentScope?: AgentIdentityScope;
  provider: string | null;
}

/**
 * An agent of the same name can have another face in another place. So a session reads the agents of
 * its own computer, workspace and profile, and one that this app cannot reach has no face. When the
 * profile is not known, no catalog is read: the profile of the reader says nothing about the sender.
 */
export function sessionPartyFace(party: SessionMessageParty): SessionPartyFace {
  const { agentName: agent, computer, workspaceId } = party;
  const profile = party.profileName || null;
  const provider = sessionPartyMark(party);
  if (computer?.id === null) return { agent: null, provider };
  return {
    agent,
    agentScope: {
      ...(computer ? { computerId: computer.id } : {}),
      workspace: workspaceId || null,
      profile,
      enabled: profile !== null,
    },
    provider,
  };
}

/** The verb phrases that name the other session in an accessible name. */
export type SessionPartyVerb =
  | "Message from"
  | "Reply from"
  | "Sending to"
  | "Sent to"
  | "Could not send to";

const PARTY_VERB: Record<SessionPartyVerb, typeof m.transcript_messages_message_from> = {
  "Message from": m.transcript_messages_message_from,
  "Reply from": m.transcript_messages_reply_from,
  "Sending to": m.transcript_messages_sending_to,
  "Sent to": m.transcript_messages_sent_to,
  "Could not send to": m.transcript_messages_could_not_send_to,
};

export function sessionPartyVerb(verb: SessionPartyVerb, locale: Locale): string {
  return PARTY_VERB[verb]({}, { locale });
}

// While the label read is pending nothing is named, so each verb phrase
// stands alone as a noun phrase instead of dangling ("Reply from, …").
const PENDING_PHRASE = (locale: Locale): Record<SessionPartyVerb, string> => ({
  get "Message from"() {
    return m.transcript_messages_message({}, { locale });
  },
  get "Reply from"() {
    return m.transcript_messages_reply({}, { locale });
  },
  get "Sending to"() {
    return m.transcript_messages_sending_message({}, { locale });
  },
  get "Sent to"() {
    return m.transcript_messages_sent_message({}, { locale });
  },
  get "Could not send to"() {
    return m.transcript_messages_message_not_sent({}, { locale });
  },
});

/**
 * "{verb} {title}" for accessible names; the deleted form never names a title,
 * and a pending one names nothing until the read settles ("Reply", "Sent message").
 */
export function sessionPartyPhrase(
  verb: SessionPartyVerb,
  party: SessionMessageParty,
  locale: Locale
): string {
  if (party.pending) return PENDING_PHRASE(locale)[verb];
  const phrase = `${sessionPartyVerb(verb, locale)} ${party.title ?? getDeletedSessionLabel({}, { locale })}`;
  if (!party.computer) return phrase;
  return m.transcript_messages_phrase_on_computer(
    { phrase, computer: peerComputerName(party.computer, locale) },
    { locale }
  );
}

/** The name of the other computer; a record without a name still says that it is another one. */
export function peerComputerName(computer: SessionPeerComputer, locale: Locale): string {
  return computer.name ?? m.transcript_messages_another_computer({}, { locale });
}

/** The sentence for a sender without a computer address; `null` when a reply can reach it. */
export function sessionPartyNoReply(party: SessionMessageParty, locale: Locale): string | null {
  if (!party.computer || party.computer.addressed || party.pending) return null;
  return m.transcript_messages_no_direct_reply(
    {
      title: party.title ?? getDeletedSessionLabel({}, { locale }),
      device: peerComputerName(party.computer, locale),
    },
    { locale }
  );
}

/** The left-aligned card frame of agent-authored turns: the subagent card's grammar. */
export const SESSION_MESSAGE_FRAME_CLASS =
  "w-full max-w-140 self-start rounded-md border border-line-soft bg-canvas-soft text-fg";
