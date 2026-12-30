import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_messages";
import { useLocale } from "@compozy/i18n/react";
import { useOverlayContainer, type ResizableDrawerProps } from "@compozy/ui";
import { useSelector } from "@xstate/store-react";
import {
  type RefObject,
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import { useAgentMessageIndex } from "@/components/assistant-ui/hooks/use-agent-message-index";
import {
  findSessionFocusTarget,
  formatMessageTimestamp,
  useSessionTranscriptThreadState,
  type SubagentNavigation,
} from "@/systems/session";
import { sessionRightRegionStore } from "@/systems/session-panels/right-region";
import type { AgentMessageListReadingPosition } from "@/systems/session/components/agent-messages/hooks/agent-message-list-reading";
import type {
  MessagesDrawerTarget,
  MessagesDrawerTargetRequest,
  MessagesReturnFocus,
  SessionWindowDrawerStore,
} from "@/systems/session/contexts/session-window-drawer-store";
import { agentMessageSourcesById } from "@/systems/session/lib/agent-message-index";
import type {
  AgentMessageIndex,
  AgentMessageItem,
  AgentMessageMark,
  AgentMessageSourceMessage,
  TranscriptRowKey,
} from "@/systems/session/lib/agent-message-types";
import { sessionMessageReplyIndex } from "@/systems/session/lib/session-message-replies";
import { steerProvenanceForMessages } from "@/systems/session/lib/steer-provenance-cache";
import type { TranscriptDisclosures } from "@/systems/session/lib/transcript-disclosures";

export const MESSAGES_DRAWER_MIN_WIDTH = 420;
export const MESSAGES_DRAWER_MAX_WIDTH = 760;
export const MESSAGES_DRAWER_INLINE_BREAKPOINT = 960;
const SESSION_PANEL_DRAWER_BREAKPOINT = 900;

function measureElementWidth(element: HTMLElement | null): number {
  if (!element) return 0;
  const rectWidth = Math.round(element.getBoundingClientRect().width);
  return rectWidth > 0 ? rectWidth : element.clientWidth;
}

/**
 * Whether opening the messages drawer at `drawerWidth` inside a window of `windowWidth`
 * leaves the right-region Questions panel in (or switches it into) overlay mode (< 900 px).
 */
export function questionsOverlayWithMessagesDrawer(
  windowWidth: number,
  drawerWidth: number
): boolean {
  if (!Number.isFinite(windowWidth) || windowWidth <= 0) return false;
  if (windowWidth < SESSION_PANEL_DRAWER_BREAKPOINT) return true;
  if (windowWidth < MESSAGES_DRAWER_INLINE_BREAKPOINT) return false;
  const clampedWidth = Math.max(
    MESSAGES_DRAWER_MIN_WIDTH,
    Math.min(MESSAGES_DRAWER_MAX_WIDTH, drawerWidth)
  );
  const inlineDrawerWidth = Math.min(clampedWidth, windowWidth * 0.7);
  return windowWidth - inlineDrawerWidth < SESSION_PANEL_DRAWER_BREAKPOINT;
}

const stableSourcesByIndex = new WeakMap<
  AgentMessageIndex,
  ReadonlyMap<string, AgentMessageSourceMessage>
>();

/** Keeps the `sourcesById` map identity stable across unrelated streaming deltas for the same index. */
function stableAgentMessageSources(
  messages: readonly AgentMessageSourceMessage[],
  index: AgentMessageIndex
): ReadonlyMap<string, AgentMessageSourceMessage> {
  const previous = stableSourcesByIndex.get(index);
  const next = agentMessageSourcesById(messages, index, previous);
  if (next !== previous) stableSourcesByIndex.set(index, next);
  return next;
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
export function scrollTranscriptToMark(
  host: HTMLElement | null,
  mark: AgentMessageMark,
  store: SessionWindowDrawerStore
): void {
  const markElement = findMarkElement(host, mark.anchor);
  if (markElement && isElementVisibleInViewport(markElement, host)) return;
  if (markElement && !host?.querySelector("[data-thread-root]")) {
    markElement.scrollIntoView?.({ block: "center" });
  }
  store.trigger.messagesTranscriptRevealed({ row: mark.anchor });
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

/** Active item driving header range and mark navigation (visible item when loaded, else target). */
export function resolveActiveItemKey(
  index: AgentMessageIndex,
  target: MessagesDrawerTarget | string | null,
  visibleKey: string | null
): string | null {
  if (visibleKey && index.itemByKey.has(visibleKey)) return visibleKey;
  const targetKey = typeof target === "string" ? target : (target?.itemKey ?? null);
  if (targetKey && index.itemByKey.has(targetKey)) return targetKey;
  return null;
}

/** Previous and next marks relative to `activeItemKey`, including items outside a mark (R4/R5). */
export function resolveMarkNavigation(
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
export function sectionTimeRange(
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

function createDrawerDisclosures(): TranscriptDisclosures {
  return {
    choices: new Map(),
    messages: new Map(),
    inboundGroups: new Set(),
  };
}

function resetDrawerDisclosures(disclosures: TranscriptDisclosures): void {
  disclosures.choices.clear();
  disclosures.messages.clear();
}

export interface UseSessionMessagesDrawerShellOptions {
  sessionId: string;
  readOnly: boolean;
  store: SessionWindowDrawerStore;
  hostRef: RefObject<HTMLDivElement | null>;
}

/**
 * Closed-safe drawer shell state: subscribes only to the drawer store (never to transcript
 * messages), clears open targets on session switch or read-only transitions, preserves the
 * opening control for Escape focus return, and keeps focus in Find while inline.
 */
export function useSessionMessagesDrawerShell({
  sessionId,
  readOnly,
  store,
  hostRef,
}: UseSessionMessagesDrawerShellOptions) {
  const overlayContainer = useOverlayContainer();
  const hasTarget = useSelector(store, snapshot => snapshot.context.messages.target !== null);
  const width = useSelector(store, snapshot => snapshot.context.messages.width);
  const keepFocus = useSelector(store, snapshot => snapshot.context.messages.keepFocus);
  const storeReturnFocus = useSelector(store, snapshot => snapshot.context.messages.returnFocus);

  const open = !readOnly && hasTarget;
  const lastFocusRef = useRef<MessagesReturnFocus | null>(null);
  const previousSessionIdRef = useRef(sessionId);
  const readingPositionRef = useRef<AgentMessageListReadingPosition | null>(null);
  const [disclosures] = useState<TranscriptDisclosures>(createDrawerDisclosures);

  // Clear host-owned reading position and disclosure choices whenever the drawer closes or the
  // session changes so a future open starts fresh while breakpoint body remounts keep both.
  useLayoutEffect(() => {
    if (!open || previousSessionIdRef.current !== sessionId) {
      readingPositionRef.current = null;
      resetDrawerDisclosures(disclosures);
    }
  }, [disclosures, open, sessionId]);

  // Switching sessions in place without remounting starts with no messages drawer (US-005.EC-3).
  useEffect(() => {
    if (previousSessionIdRef.current !== sessionId) {
      previousSessionIdRef.current = sessionId;
      lastFocusRef.current = null;
      readingPositionRef.current = null;
      resetDrawerDisclosures(disclosures);
      store.trigger.messagesHidden();
    }
  }, [disclosures, sessionId, store]);

  // Read-only windows render cards and have no messages drawer; clear any open target in place.
  useEffect(() => {
    if (!readOnly) return;
    lastFocusRef.current = null;
    readingPositionRef.current = null;
    resetDrawerDisclosures(disclosures);
    store.trigger.messagesHidden();
  }, [disclosures, readOnly, store]);

  // `finalFocus` runs after `messagesHidden()` clears the store, so keep the opening control.
  useEffect(() => {
    if (storeReturnFocus) lastFocusRef.current = storeReturnFocus;
  }, [storeReturnFocus]);

  // Close the right-region Questions panel when "See the talk" opens the messages drawer and
  // Questions is, or becomes, an overlay; keep both open when both fit inline.
  useEffect(() => {
    if (readOnly) return;
    const subscription = store.on("messagesOpened", ({ from, width: drawerWidth }) => {
      if (from !== "questions") return;
      if (
        sessionRightRegionStore.getSnapshot().context.bySession[sessionId]?.kind !== "questions"
      ) {
        return;
      }
      const container = hostRef.current?.parentElement?.parentElement ?? null;
      if (questionsOverlayWithMessagesDrawer(measureElementWidth(container), drawerWidth)) {
        sessionRightRegionStore.trigger.closed({ sessionId, kind: "questions" });
      }
    });
    return () => subscription.unsubscribe();
  }, [hostRef, readOnly, sessionId, store]);

  const onOpenChange: ResizableDrawerProps["onOpenChange"] = nextOpen => {
    if (nextOpen) return;
    lastFocusRef.current = store.getSnapshot().context.messages.returnFocus ?? lastFocusRef.current;
    store.trigger.messagesHidden();
  };

  const returnFocus = (): HTMLElement | null => {
    const host = hostRef.current;
    const record = lastFocusRef.current;
    if (record) {
      if (record.element?.isConnected) return record.element;
      const preferred = record.preferFace ? "agent-message-face" : "agent-message-count";
      const direct = findItemButton(host, record.itemKey, preferred);
      if (direct) return direct;
    }
    return findSessionFocusTarget(host, "composer");
  };

  // When Find opens the drawer inline (>= 960 px), keep focus in Find; narrow overlay takes focus.
  const initialFocus: ResizableDrawerProps["initialFocus"] = keepFocus
    ? () => {
        const container = hostRef.current?.parentElement?.parentElement ?? null;
        if (container?.querySelector('[data-slot="resizable-drawer"][data-mode="inline"]')) {
          return false;
        }
        const overlayRoot = overlayContainer ?? document;
        return (
          overlayRoot
            .querySelector<HTMLElement>('[data-testid="session-messages-drawer"]')
            ?.closest<HTMLElement>('[data-slot="resizable-drawer"][data-mode="overlay"]') ??
          overlayRoot.querySelector<HTMLElement>(
            '[data-slot="resizable-drawer"][data-mode="overlay"]'
          ) ??
          true
        );
      }
    : undefined;

  return {
    open,
    width,
    onOpenChange,
    onWidthChange: (nextWidth: number) => store.trigger.messagesResized({ width: nextWidth }),
    initialFocus,
    returnFocus,
    readingPositionRef,
    disclosures,
  };
}

export interface UseSessionMessagesDrawerBodyOptions {
  store: SessionWindowDrawerStore;
  openSession: SubagentNavigation["openSession"];
}

/**
 * Open-only drawer state: reads the shared index and complete-thread reply/steer indexes, retains
 * only the current target's last timestamp for nearest-in-time recovery (released on unmount),
 * and keeps every list prop referentially stable across unrelated streaming deltas.
 */
export function useSessionMessagesDrawerBody({
  store,
  openSession,
}: UseSessionMessagesDrawerBodyOptions) {
  const locale = useLocale();
  const index = useAgentMessageIndex();
  const { messages, status, hasOlder, isFetchingOlder, error, loadOlder } =
    useSessionTranscriptThreadState();
  const target = useSelector(store, snapshot => snapshot.context.messages.target);
  const targetTimestampRef = useRef<{ itemKey: string; timestampMs: number | null } | null>(null);

  useEffect(() => {
    if (!target) {
      targetTimestampRef.current = null;
      return;
    }
    const item = index.itemByKey.get(target.itemKey);
    if (item) {
      targetTimestampRef.current = { itemKey: target.itemKey, timestampMs: item.timestampMs };
    }
  }, [index, target]);

  // When the target item leaves the index, move to the nearest item in time; close if none remain.
  useEffect(() => {
    if (!target || status === "pending") return;
    const currentTarget = store.getSnapshot().context.messages.target;
    if (!currentTarget || index.itemByKey.has(currentTarget.itemKey)) return;
    const referenceMs =
      targetTimestampRef.current?.itemKey === currentTarget.itemKey
        ? targetTimestampRef.current.timestampMs
        : null;
    const nearest = nearestAgentMessageItem(index, referenceMs);
    if (nearest) {
      store.trigger.messagesShown({ itemKey: nearest.key, ring: false });
    } else {
      store.trigger.messagesHidden();
    }
  }, [index, status, store, target]);

  const resolvedTarget = target && index.itemByKey.has(target.itemKey) ? target : null;
  const sourcesById = stableAgentMessageSources(messages, index);
  // Complete-thread cached indexes keep split-send arguments and earlier steer provenance intact
  // while preserving object identity across unrelated prose deltas (AM-24, AM-15).
  const replyIndex = sessionMessageReplyIndex(messages);
  const steerProvenance = steerProvenanceForMessages(messages, locale);

  const older = useMemo(
    () => ({
      available: hasOlder,
      loading: isFetchingOlder,
      error,
      onLoad: loadOlder,
    }),
    [error, hasOlder, isFetchingOlder, loadOlder]
  );
  const onTarget = useCallback(
    (nextTarget: MessagesDrawerTargetRequest) => store.trigger.messagesShown(nextTarget),
    [store]
  );
  const onView = useCallback(
    (itemKey: string) => store.trigger.messagesViewed({ itemKey }),
    [store]
  );
  const navigation = useMemo<SubagentNavigation>(() => ({ openSession }), [openSession]);

  return {
    index,
    sourcesById,
    replyIndex,
    steerProvenance,
    target: resolvedTarget,
    older,
    onTarget,
    onView,
    navigation,
  };
}
