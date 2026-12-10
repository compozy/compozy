import { useEffect, useRef, useState } from "react";

import type { SwarmAttentionItem } from "../model";

function sortOldestFirst(items: readonly SwarmAttentionItem[]): SwarmAttentionItem[] {
  return [...items].sort((a, b) => Date.parse(a.since) - Date.parse(b.since));
}

export interface UseAttentionQueueResult {
  items: readonly SwarmAttentionItem[];
  openId: string | null;
  drafts: Readonly<Record<string, string>>;
  announcement: string;
  openCount: number;
  setOpenId: (id: string | null) => void;
  setDraft: (id: string, text: string) => void;
  answerItem: (id: string, answerText: string) => void;
  retryItem: (id: string) => void;
}

/**
 * Interactive queue state for S7 Attention items (ported from AffectUI `decision-card-clean.tsx`
 * and `agent-inbox-clean.tsx`): oldest first, answer in place, fold answered item to one line,
 * retry failed answers.
 */
export function useAttentionQueue(
  initialItems: readonly SwarmAttentionItem[],
  startExpanded = true
): UseAttentionQueueResult {
  const [items, setItems] = useState<SwarmAttentionItem[]>(() => sortOldestFirst(initialItems));
  const [openId, setOpenId] = useState<string | null>(() => {
    if (!startExpanded) return null;
    const first = sortOldestFirst(initialItems).find(item => item.status !== "answered");
    return first?.id ?? null;
  });
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [announcement, setAnnouncement] = useState("");
  const retryTimers = useRef<number[]>([]);

  useEffect(() => {
    const timers = retryTimers.current;
    return () => {
      for (const id of timers) window.clearTimeout(id);
      timers.length = 0;
    };
  }, []);

  const setDraft = (id: string, text: string) => {
    setDrafts(prev => ({ ...prev, [id]: text }));
  };

  const answerItem = (id: string, answerText: string) => {
    const nextOpen = items.find(item => item.id !== id && item.status !== "answered");
    setItems(prev =>
      prev.map(item =>
        item.id === id
          ? { ...item, status: "answered" as const, answerText, errorCause: undefined }
          : item
      )
    );
    setOpenId(nextOpen?.id ?? null);
    setDrafts(prev => {
      const copy = { ...prev };
      delete copy[id];
      return copy;
    });
    setAnnouncement(`Answered: ${answerText}`);
  };

  const retryItem = (id: string) => {
    const target = items.find(item => item.id === id);
    const chosen = target?.answerText || "Retried";
    setItems(prev =>
      prev.map(item =>
        item.id === id ? { ...item, status: "sending" as const, errorCause: undefined } : item
      )
    );
    setAnnouncement("Sending answer…");
    const timer = window.setTimeout(() => {
      answerItem(id, chosen);
    }, 320);
    retryTimers.current.push(timer);
  };

  const openCount = items.filter(item => item.status !== "answered").length;

  return {
    items,
    openId,
    drafts,
    announcement,
    openCount,
    setOpenId,
    setDraft,
    answerItem,
    retryItem,
  };
}
