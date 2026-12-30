import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import type { ResizableDrawerProps } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";
import { type RefObject, useEffect, useRef } from "react";

import { useAgentMessageIndex } from "@/components/assistant-ui/hooks/use-agent-message-index";
import {
  findSessionFocusTarget,
  formatMessageTimestamp,
  useSessionTranscriptThreadState,
  type SubagentNavigation,
} from "@/systems/session";
import type {
  MessagesDrawerTarget,
  SessionWindowDrawerStore,
} from "@/systems/session/contexts/session-window-drawer-store";
import type {
  AgentMessageIndex,
  AgentMessageItem,
  AgentMessageMark,
  TranscriptRowKey,
} from "@/systems/session/lib/agent-message-types";

interface ReturnFocusRecord {
  itemKey: string;
  preferFace: boolean;
  markFirstKey: string | null;
}

/** Extracts the thread message ID from a serialized `TranscriptRowKey`. */
function threadMessageIdOfRow(row: TranscriptRowKey): string | null {
  try {
    const parsed: unknown = JSON.parse(row);
    return Array.isArray(parsed) && typeof parsed[0] === "string" ? parsed[0] : null;
  } catch {
    return null;
  }
}

/** Finds a transcript button carrying `data-item-key`, preferring face or count when both match. */
function findItemButton(
  root: ParentNode | null,
  itemKey: string,
  preferredTestId: "agent-message-face" | "agent-message-count"
): HTMLElement | null {
  if (!root) return null;
  let fallback: HTMLElement | null = null;
  for (const button of root.querySelectorAll<HTMLElement>("button[data-item-key]")) {
    if (button.dataset.itemKey !== itemKey) continue;
    if (button.dataset.testid === preferredTestId) return button;
    fallback ??= button;
  }
  return fallback;
}

/** Finds the mounted mark element matching `anchor` inside the host pane. */
function findMarkElement(root: ParentNode | null, anchor: TranscriptRowKey): HTMLElement | null {
  if (!root) return null;
  for (const element of root.querySelectorAll<HTMLElement>('[data-testid="agent-message-mark"]')) {
    if (element.dataset.anchor === anchor) return element;
  }
  return null;
}

/** Whether `element` sits fully within the transcript scroller's measured vertical band. */
function isElementVisibleInViewport(element: HTMLElement, root: ParentNode | null): boolean {
  const viewport = root?.querySelector<HTMLElement>("[data-session-transcript]") ?? null;
  if (!viewport) return false;
  const viewportRect = viewport.getBoundingClientRect();
  const elementRect = element.getBoundingClientRect();
  if (viewportRect.height <= 0 || elementRect.height <= 0) return false;
  return elementRect.top >= viewportRect.top && elementRect.bottom <= viewportRect.bottom;
}

/** Scrolls the transcript to `mark` when it is outside view or unmounted in the virtual list. */
function scrollTranscriptToMark(
  host: HTMLElement | null,
  mark: AgentMessageMark,
  store: SessionWindowDrawerStore
): void {
  const markElement = findMarkElement(host, mark.anchor);
  if (markElement && isElementVisibleInViewport(markElement, host)) return;
  if (markElement) markElement.scrollIntoView?.({ block: "center" });
  const messageId = threadMessageIdOfRow(mark.anchor);
  if (messageId) store.trigger.messagesTranscriptRevealed({ messageId });
}

/** Finds the item in `index` closest in time to `referenceTimestampMs`, or the first loaded item. */
export function nearestAgentMessageItem(
  index: AgentMessageIndex,
  referenceTimestampMs: number | null
): AgentMessageItem | null {
  let firstItem: AgentMessageItem | null = null;
  let bestItem: AgentMessageItem | null = null;
  let bestDistance = Number.POSITIVE_INFINITY;
  for (const section of index.sections) {
    for (const item of section.items) {
      if (firstItem === null) firstItem = item;
      if (
        referenceTimestampMs !== null &&
        item.timestampMs !== null &&
        Number.isFinite(item.timestampMs)
      ) {
        const distance = Math.abs(item.timestampMs - referenceTimestampMs);
        if (distance < bestDistance) {
          bestDistance = distance;
          bestItem = item;
        }
      }
    }
  }
  return bestItem ?? firstItem;
}

/** Previous and next marks relative to `activeItemKey`, including items outside a mark (R4/R5). */
function resolveMarkNavigation(
  index: AgentMessageIndex,
  activeItemKey: string | null
): { previousMark: AgentMessageMark | null; nextMark: AgentMessageMark | null } {
  if (!activeItemKey || index.marks.length === 0) {
    return { previousMark: null, nextMark: null };
  }
  const activeMark = index.markOfItem.get(activeItemKey) ?? null;
  if (activeMark) {
    const markIndex = index.marks.findIndex(mark => mark.anchor === activeMark.anchor);
    return {
      previousMark: markIndex > 0 ? (index.marks[markIndex - 1] ?? null) : null,
      nextMark:
        markIndex >= 0 && markIndex < index.marks.length - 1
          ? (index.marks[markIndex + 1] ?? null)
          : null,
    };
  }
  let seenActive = false;
  let previousMark: AgentMessageMark | null = null;
  let nextMark: AgentMessageMark | null = null;
  for (const section of index.sections) {
    for (const item of section.items) {
      if (item.key === activeItemKey) {
        seenActive = true;
        continue;
      }
      const mark = index.markOfItem.get(item.key) ?? null;
      if (!mark) continue;
      if (!seenActive) {
        previousMark = mark;
      } else {
        nextMark = mark;
        return { previousMark, nextMark };
      }
    }
  }
  return { previousMark, nextMark };
}

/** Formats the time span of the section holding `activeItemKey`. */
function sectionTimeRange(
  index: AgentMessageIndex,
  activeItemKey: string | null,
  locale: Locale
): string | null {
  if (!activeItemKey) return null;
  const section = index.sections.find(candidate =>
    candidate.items.some(item => item.key === activeItemKey)
  );
  if (!section) return null;
  let firstMs: number | null = null;
  let lastMs: number | null = null;
  for (const item of section.items) {
    if (item.timestampMs === null || !Number.isFinite(item.timestampMs) || item.timestampMs <= 0) {
      continue;
    }
    if (firstMs === null) firstMs = item.timestampMs;
    lastMs = item.timestampMs;
  }
  if (firstMs === null) return null;
  const from = formatMessageTimestamp(firstMs, locale);
  if (from === "") return null;
  const to = lastMs !== null ? formatMessageTimestamp(lastMs, locale) : "";
  if (to === "" || to === from) return from;
  return m.transcript_messages_agent_time_range({ from, to }, { locale });
}

export interface UseSessionMessagesDrawerOptions {
  agentName: string;
  sessionId: string;
  store: SessionWindowDrawerStore;
  openSession: SubagentNavigation["openSession"];
  hostRef: RefObject<HTMLDivElement | null>;
}

/**
 * Behavior of the session window's agent messages drawer (`_uiux.md` S2, US-005, US-008):
 * reads the shared index and transcript pagination, reconciles missing targets to the nearest
 * item in time (closing when none remain), tracks previous/next marks with transcript reveal,
 * and returns focus to the triggering item button or the composer on close.
 */
export function useSessionMessagesDrawer({
  agentName,
  sessionId,
  store,
  openSession,
  hostRef,
}: UseSessionMessagesDrawerOptions) {
  const locale = useLocale();
  const index = useAgentMessageIndex();
  const transcript = useSessionTranscriptThreadState();
  const target = useSelector(store, snapshot => snapshot.context.messages.target);
  const visibleKey = useSelector(store, snapshot => snapshot.context.messages.visibleKey);
  const width = useSelector(store, snapshot => snapshot.context.messages.width);

  const knownTimestampsRef = useRef(new Map<string, number | null>());
  const lastFocusRef = useRef<ReturnFocusRecord | null>(null);

  // Switching sessions in place without remounting starts with no messages drawer (US-005.EC-3).
  const previousSessionIdRef = useRef(sessionId);
  useEffect(() => {
    if (previousSessionIdRef.current !== sessionId) {
      previousSessionIdRef.current = sessionId;
      knownTimestampsRef.current.clear();
      lastFocusRef.current = null;
      store.trigger.messagesHidden();
    }
  }, [sessionId, store]);

  useEffect(() => {
    for (const [key, item] of index.itemByKey) {
      knownTimestampsRef.current.set(key, item.timestampMs);
    }
  }, [index]);

  // When the target item leaves the index, move to the nearest item in time; close if none remain.
  useEffect(() => {
    if (!target || transcript.status === "pending") return;
    const currentTarget = store.getSnapshot().context.messages.target;
    if (!currentTarget || index.itemByKey.has(currentTarget.itemKey)) return;
    const referenceMs = knownTimestampsRef.current.get(currentTarget.itemKey) ?? null;
    const nearest = nearestAgentMessageItem(index, referenceMs);
    if (nearest) {
      store.trigger.messagesShown({ itemKey: nearest.key, ring: false });
    } else {
      store.trigger.messagesHidden();
    }
  }, [index, store, target, transcript.status]);

  const resolvedTarget = target && index.itemByKey.has(target.itemKey) ? target : null;
  const activeItemKey =
    visibleKey && index.itemByKey.has(visibleKey) ? visibleKey : (resolvedTarget?.itemKey ?? null);
  const open = target !== null && (resolvedTarget !== null || index.itemByKey.size > 0);

  // `finalFocus` runs after `messagesHidden()` clears the store, so keep the last open focus item.
  useEffect(() => {
    if (!activeItemKey || !target) return;
    const currentTarget = store.getSnapshot().context.messages.target;
    if (!currentTarget) return;
    const mark = index.markOfItem.get(activeItemKey) ?? null;
    lastFocusRef.current = {
      itemKey: activeItemKey,
      preferFace: currentTarget.ring && activeItemKey === currentTarget.itemKey,
      markFirstKey: mark?.itemKeys[0] ?? null,
    };
  }, [activeItemKey, index, store, target]);

  const onOpenChange: ResizableDrawerProps["onOpenChange"] = nextOpen => {
    if (nextOpen) return;
    if (activeItemKey && target) {
      const mark = index.markOfItem.get(activeItemKey) ?? null;
      lastFocusRef.current = {
        itemKey: activeItemKey,
        preferFace: target.ring && activeItemKey === target.itemKey,
        markFirstKey: mark?.itemKeys[0] ?? null,
      };
    }
    store.trigger.messagesHidden();
  };

  const returnFocus = (): HTMLElement | null => {
    const host = hostRef.current;
    const record = lastFocusRef.current;
    if (record) {
      const preferred = record.preferFace ? "agent-message-face" : "agent-message-count";
      const direct = findItemButton(host, record.itemKey, preferred);
      if (direct) return direct;
      if (record.markFirstKey && record.markFirstKey !== record.itemKey) {
        const markButton = findItemButton(host, record.markFirstKey, "agent-message-count");
        if (markButton) return markButton;
      }
    }
    return findSessionFocusTarget(host, "composer");
  };

  const { previousMark, nextMark } = resolveMarkNavigation(index, activeItemKey);
  const goToMark = (mark: AgentMessageMark | null) => {
    const itemKey = mark?.itemKeys[0];
    if (!mark || !itemKey) return;
    store.trigger.messagesShown({ itemKey, ring: false });
    scrollTranscriptToMark(hostRef.current, mark, store);
  };

  const titleText = m.transcript_messages_agent_drawer_title({ agent: agentName }, { locale });
  const timeRange = sectionTimeRange(index, activeItemKey, locale);

  return {
    index,
    messages: transcript.messages,
    open,
    width,
    target: resolvedTarget,
    titleText,
    timeRange,
    canGoPrevious: previousMark !== null,
    canGoNext: nextMark !== null,
    onPreviousMark: () => goToMark(previousMark),
    onNextMark: () => goToMark(nextMark),
    onOpenChange,
    onWidthChange: (nextWidth: number) => store.trigger.messagesResized({ width: nextWidth }),
    returnFocus,
    older: {
      available: transcript.hasOlder,
      loading: transcript.isFetchingOlder,
      error: transcript.error,
      onLoad: transcript.loadOlder,
    },
    onTarget: (nextTarget: MessagesDrawerTarget) => store.trigger.messagesShown(nextTarget),
    onView: (itemKey: string) => store.trigger.messagesViewed({ itemKey }),
    navigation: { openSession } satisfies SubagentNavigation,
  };
}
