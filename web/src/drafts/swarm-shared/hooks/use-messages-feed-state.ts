/**
 * Stateful model for S8 Messages: member fade-focus, kind/mentions filter, search with
 * match count, load-older prepending, citation jump + 1,400 ms flash ring, pause/resume
 * held-wake delivery, and live composer send.
 */
import { useEffect, useState } from "react";

import {
  selectLiveMembers,
  selectMessagesByMember,
  selectMessagesMentioning,
} from "../fixtures/selectors";
import { SWARM_NOW_ISO } from "../fixtures/time";
import type { SwarmMessage, SwarmSnapshot } from "../model";
import type { ComposerMentionCandidate } from "./use-message-composer";

export type MessagesKindFilter = "all" | "mentions_me" | "blocked" | "done" | "error";

export interface UseMessagesFeedStateOptions {
  swarm: SwarmSnapshot;
  initialMessages: readonly SwarmMessage[];
  earlierMessages?: readonly SwarmMessage[];
  initialUnreadFromSeq?: number;
  initialMemberFilter?: string | null;
  initialKindFilter?: MessagesKindFilter;
  initialSearch?: string;
  initialMarkedSeq?: number | null;
  initialFlashSeq?: number | null;
  stoppedMembers?: readonly string[];
}

const FLASH_DURATION_MS = 1400;
const NO_MESSAGES: readonly SwarmMessage[] = [];
const NO_MEMBERS: readonly string[] = [];

type SendPayload = { text: string; recipients: string[]; mentions: string[] };
type LiveMembers = ReturnType<typeof selectLiveMembers>;

function indexBySeq(
  earlier: readonly SwarmMessage[],
  messages: readonly SwarmMessage[]
): Map<number, SwarmMessage> {
  const bySeq = new Map<number, SwarmMessage>();
  for (const msg of earlier) bySeq.set(msg.seq, msg);
  for (const msg of messages) bySeq.set(msg.seq, msg);
  return bySeq;
}

function filterByKind(
  list: readonly SwarmMessage[],
  kindFilter: MessagesKindFilter
): readonly SwarmMessage[] {
  if (kindFilter === "all") return list;
  if (kindFilter === "mentions_me") return selectMessagesMentioning(list, "operator");
  return list.filter(m => m.kind === kindFilter);
}

function messageMatches(msg: SwarmMessage, needle: string): boolean {
  return (
    msg.text.toLowerCase().includes(needle) ||
    msg.author.name.toLowerCase().includes(needle) ||
    msg.recipients.some(r => r.toLowerCase().includes(needle)) ||
    `#${msg.seq}`.includes(needle)
  );
}

function filterBySearch(list: readonly SwarmMessage[], needle: string): readonly SwarmMessage[] {
  return needle.length === 0 ? list : list.filter(msg => messageMatches(msg, needle));
}

function countLabel(count: number, noun: string): string {
  return count === 1 ? `1 ${noun}` : `${count} ${noun}s`;
}

function mentionCandidatesFor(
  swarm: SwarmSnapshot,
  liveMembers: LiveMembers
): ComposerMentionCandidate[] {
  const groupMemberCounts = new Map<string, number>();
  for (const member of liveMembers) {
    if (member.groupId) {
      groupMemberCounts.set(member.groupId, (groupMemberCounts.get(member.groupId) ?? 0) + 1);
    }
  }
  return [
    { id: "cand-lead", name: "lead", kind: "member", subtitle: swarm.lead.model },
    ...liveMembers.map(member => ({
      id: `cand-member-${member.id}`,
      name: member.name,
      kind: "member" as const,
      subtitle: member.helperOf ? `Helper of ${member.helperOf}` : member.model,
    })),
    ...swarm.groups.map(group => ({
      id: `cand-group-${group.id}`,
      name: group.name,
      kind: "group" as const,
      subtitle: countLabel(groupMemberCounts.get(group.id) ?? 0, "member"),
    })),
    {
      id: "cand-all",
      name: "all",
      kind: "all",
      subtitle: countLabel(liveMembers.length, "live member"),
    },
  ];
}

/** Resume delivers every message held while the swarm was paused. */
function deliverHeld(list: readonly SwarmMessage[]): readonly SwarmMessage[] {
  return list.map(msg =>
    msg.heldWhilePaused ? { ...msg, heldWhilePaused: false, deliveredAfterResume: true } : msg
  );
}

function operatorMessage(
  messages: readonly SwarmMessage[],
  payload: SendPayload,
  stoppedMembers: readonly string[]
): SwarmMessage {
  const nextSeq = messages.reduce((max, msg) => Math.max(max, msg.seq), 0) + 1;
  const stoppedSet = new Set(stoppedMembers);
  const notWoken: { name: string; reason: "stopped" }[] = [];
  const woken: string[] = [];
  for (const name of payload.mentions) {
    if (stoppedSet.has(name)) notWoken.push({ name, reason: "stopped" });
    else woken.push(name);
  }
  return {
    id: `msg-${nextSeq}`,
    seq: nextSeq,
    time: SWARM_NOW_ISO,
    author: { name: "operator", kind: "operator" },
    recipients: payload.recipients,
    kind: "note",
    text: payload.text,
    mentions: payload.mentions,
    cites: [],
    wakeResult: notWoken.length > 0 ? { woken, notWoken } : undefined,
  };
}

function countUnread(messages: readonly SwarmMessage[], unreadFromSeq: number | undefined): number {
  return unreadFromSeq === undefined ? 0 : messages.filter(msg => msg.seq >= unreadFromSeq).length;
}

/** Citation mark plus a flash ring that clears itself after `FLASH_DURATION_MS`. */
function useCitationFlash(initialMarkedSeq: number | null, initialFlashSeq: number | null) {
  const [markedSeq, setMarkedSeq] = useState<number | null>(initialMarkedSeq);
  const [flashingSeq, setFlashingSeq] = useState<number | null>(initialFlashSeq);
  const [flashNonce, setFlashNonce] = useState(0);

  useEffect(() => {
    if (flashingSeq === null) return undefined;
    const timer = window.setTimeout(() => setFlashingSeq(null), FLASH_DURATION_MS);
    return () => window.clearTimeout(timer);
  }, [flashingSeq, flashNonce]);

  return {
    markedSeq,
    flashingSeq,
    markCited: (seq: number) => {
      setMarkedSeq(seq);
      setFlashingSeq(seq);
      setFlashNonce(n => n + 1);
    },
    clearMark: () => setMarkedSeq(null),
  };
}

/** Member focus, kind filter, and search, with the visible list they select. */
function useFeedFilters(
  messages: readonly SwarmMessage[],
  initial: { member: string | null; kind: MessagesKindFilter; search: string }
) {
  const [focusedMember, setFocusedMember] = useState<string | null>(initial.member);
  const [kindFilter, setKindFilter] = useState<MessagesKindFilter>(initial.kind);
  const [searchQuery, setSearchQuery] = useState(initial.search);

  const afterMember = focusedMember ? selectMessagesByMember(messages, focusedMember) : messages;
  const memberMatchSet = focusedMember ? new Set(afterMember.map(m => m.id)) : null;
  const needle = searchQuery.trim().toLowerCase();
  const visibleMessages = filterBySearch(filterByKind(afterMember, kindFilter), needle);

  return {
    visibleMessages,
    focusedMember,
    memberMatchSet,
    kindFilter,
    searchQuery,
    hasActiveFilter: focusedMember !== null || kindFilter !== "all" || needle.length > 0,
    matchCount: visibleMessages.length,
    focusedMatchCount: memberMatchSet ? memberMatchSet.size : visibleMessages.length,
    setKindFilter,
    setSearchQuery,
    toggleMemberFilter: (name: string | null) => {
      setFocusedMember(prev => (name === null || prev === name ? null : name));
    },
    clearFilters: () => {
      setFocusedMember(null);
      setKindFilter("all");
      setSearchQuery("");
    },
  };
}

export function useMessagesFeedState({
  swarm,
  initialMessages,
  earlierMessages = NO_MESSAGES,
  initialUnreadFromSeq,
  initialMemberFilter = null,
  initialKindFilter = "all",
  initialSearch = "",
  initialMarkedSeq = null,
  initialFlashSeq = null,
  stoppedMembers = NO_MEMBERS,
}: UseMessagesFeedStateOptions) {
  const [messages, setMessages] = useState<readonly SwarmMessage[]>(initialMessages);
  const [earlier, setEarlier] = useState<readonly SwarmMessage[]>(earlierMessages);
  const [paused, setPaused] = useState(swarm.state === "paused");
  const [unreadFromSeq, setUnreadFromSeq] = useState<number | undefined>(initialUnreadFromSeq);
  const citation = useCitationFlash(initialMarkedSeq, initialFlashSeq);
  const filters = useFeedFilters(messages, {
    member: initialMemberFilter,
    kind: initialKindFilter,
    search: initialSearch,
  });
  const liveMembers = selectLiveMembers(swarm.members);

  const loadOlder = () => {
    if (earlier.length === 0) return;
    setMessages(prev => [...earlier, ...prev]);
    setEarlier([]);
  };

  const togglePaused = () => {
    const next = !paused;
    setPaused(next);
    if (!next) setMessages(deliverHeld);
  };

  const sendMessage = (payload: SendPayload) => {
    const entry = operatorMessage(messages, payload, stoppedMembers);
    setMessages(prev => [...prev, entry]);
    setUnreadFromSeq(undefined);
  };

  return {
    messages,
    earlierCount: earlier.length,
    bySeq: indexBySeq(earlier, messages),
    paused,
    ...filters,
    unreadFromSeq,
    unreadCount: countUnread(messages, unreadFromSeq),
    ...citation,
    liveMembers,
    mentionCandidates: mentionCandidatesFor(swarm, liveMembers),
    loadOlder,
    togglePaused,
    clearUnread: () => setUnreadFromSeq(undefined),
    sendMessage,
  };
}
