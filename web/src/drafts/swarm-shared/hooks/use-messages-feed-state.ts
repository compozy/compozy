/**
 * Stateful model for S8 Messages: member fade-focus, kind/mentions filter, search with
 * match count, load-older prepending, citation jump + 1,400 ms flash ring, pause/resume
 * held-wake delivery, and live composer send.
 */
import { useEffect, useState } from "react";

import { selectLiveMembers, selectMessagesByMember, selectMessagesMentioning } from "../fixtures/selectors";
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

export function useMessagesFeedState({
  swarm,
  initialMessages,
  earlierMessages = [],
  initialUnreadFromSeq,
  initialMemberFilter = null,
  initialKindFilter = "all",
  initialSearch = "",
  initialMarkedSeq = null,
  initialFlashSeq = null,
  stoppedMembers = [],
}: UseMessagesFeedStateOptions) {
  const [messages, setMessages] = useState<readonly SwarmMessage[]>(initialMessages);
  const [earlier, setEarlier] = useState<readonly SwarmMessage[]>(earlierMessages);
  const [paused, setPaused] = useState(swarm.state === "paused");
  const [focusedMember, setFocusedMember] = useState<string | null>(initialMemberFilter);
  const [kindFilter, setKindFilter] = useState<MessagesKindFilter>(initialKindFilter);
  const [searchQuery, setSearchQuery] = useState(initialSearch);
  const [unreadFromSeq, setUnreadFromSeq] = useState<number | undefined>(initialUnreadFromSeq);
  const [markedSeq, setMarkedSeq] = useState<number | null>(initialMarkedSeq);
  const [flashingSeq, setFlashingSeq] = useState<number | null>(initialFlashSeq);
  const [flashNonce, setFlashNonce] = useState(0);

  useEffect(() => {
    if (flashingSeq === null) return undefined;
    const timer = window.setTimeout(() => setFlashingSeq(null), FLASH_DURATION_MS);
    return () => window.clearTimeout(timer);
  }, [flashingSeq, flashNonce]);

  const bySeq = new Map<number, SwarmMessage>();
  for (const msg of earlier) bySeq.set(msg.seq, msg);
  for (const msg of messages) bySeq.set(msg.seq, msg);

  const afterMember = focusedMember
    ? selectMessagesByMember(messages, focusedMember)
    : messages;
  const memberMatchSet = focusedMember ? new Set(afterMember.map(m => m.id)) : null;

  const afterKind =
    kindFilter === "all"
      ? afterMember
      : kindFilter === "mentions_me"
        ? selectMessagesMentioning(afterMember, "operator")
        : afterMember.filter(m => m.kind === kindFilter);

  const needle = searchQuery.trim().toLowerCase();
  const visibleMessages =
    needle.length === 0
      ? afterKind
      : afterKind.filter(
          msg =>
            msg.text.toLowerCase().includes(needle) ||
            msg.author.name.toLowerCase().includes(needle) ||
            msg.recipients.some(r => r.toLowerCase().includes(needle)) ||
            `#${msg.seq}`.includes(needle)
        );

  const liveMembers = selectLiveMembers(swarm.members);
  const groupMemberCounts = new Map<string, number>();
  for (const member of liveMembers) {
    if (member.groupId) {
      groupMemberCounts.set(member.groupId, (groupMemberCounts.get(member.groupId) ?? 0) + 1);
    }
  }
  const mentionCandidates: ComposerMentionCandidate[] = [
    { id: "cand-lead", name: "lead", kind: "member", subtitle: swarm.lead.model },
    ...liveMembers.map(member => ({
      id: `cand-member-${member.id}`,
      name: member.name,
      kind: "member" as const,
      subtitle: member.helperOf ? `Helper of ${member.helperOf}` : member.model,
    })),
    ...swarm.groups.map(group => {
      const count = groupMemberCounts.get(group.id) ?? 0;
      return {
        id: `cand-group-${group.id}`,
        name: group.name,
        kind: "group" as const,
        subtitle: count === 1 ? "1 member" : `${count} members`,
      };
    }),
    {
      id: "cand-all",
      name: "all",
      kind: "all",
      subtitle: liveMembers.length === 1 ? "1 live member" : `${liveMembers.length} live members`,
    },
  ];

  const loadOlder = () => {
    if (earlier.length === 0) return;
    setMessages(prev => [...earlier, ...prev]);
    setEarlier([]);
  };

  const toggleMemberFilter = (name: string | null) => {
    setFocusedMember(prev => (name === null || prev === name ? null : name));
  };

  const clearFilters = () => {
    setFocusedMember(null);
    setKindFilter("all");
    setSearchQuery("");
  };

  const togglePaused = () => {
    const next = !paused;
    setPaused(next);
    if (!next) {
      setMessages(list =>
        list.map(msg =>
          msg.heldWhilePaused
            ? { ...msg, heldWhilePaused: false, deliveredAfterResume: true }
            : msg
        )
      );
    }
  };

  const markCited = (seq: number) => {
    setMarkedSeq(seq);
    setFlashingSeq(seq);
    setFlashNonce(n => n + 1);
  };

  const sendMessage = (payload: { text: string; recipients: string[]; mentions: string[] }) => {
    const nextSeq = messages.reduce((max, msg) => Math.max(max, msg.seq), 0) + 1;
    const stoppedSet = new Set(stoppedMembers);
    const notWoken = payload.mentions
      .filter(name => stoppedSet.has(name))
      .map(name => ({ name, reason: "stopped" as const }));
    const woken = payload.mentions.filter(name => !stoppedSet.has(name));
    const entry: SwarmMessage = {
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
    setMessages(prev => [...prev, entry]);
    setUnreadFromSeq(undefined);
  };

  const unreadCount =
    unreadFromSeq === undefined
      ? 0
      : messages.filter(msg => msg.seq >= unreadFromSeq).length;

  return {
    messages,
    visibleMessages,
    earlierCount: earlier.length,
    bySeq,
    paused,
    focusedMember,
    memberMatchSet,
    kindFilter,
    searchQuery,
    hasActiveFilter: focusedMember !== null || kindFilter !== "all" || needle.length > 0,
    matchCount: visibleMessages.length,
    focusedMatchCount: memberMatchSet ? memberMatchSet.size : visibleMessages.length,
    unreadFromSeq,
    unreadCount,
    markedSeq,
    flashingSeq,
    liveMembers,
    mentionCandidates,
    setKindFilter,
    setSearchQuery,
    toggleMemberFilter,
    clearFilters,
    loadOlder,
    togglePaused,
    markCited,
    clearMark: () => setMarkedSeq(null),
    clearUnread: () => setUnreadFromSeq(undefined),
    sendMessage,
  };
}
