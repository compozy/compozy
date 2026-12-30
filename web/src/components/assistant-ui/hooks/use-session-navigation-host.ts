import { flattenTranscriptEntries, nextTranscriptPageParam } from "@compozy/client-core";
import { useLocale } from "@compozy/i18n/react";
import { useSessionRuntimeRenderContext } from "@/systems/session/hooks/use-session-runtime-render-context";
import { loadMatchedTool } from "@/systems/session/lib/session-tool-details";
import { useProfileSwitchEpoch } from "@/systems/profiles";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import {
  type RefObject,
  use,
  useEffect,
  useEffectEvent,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";

import {
  type SessionFindModel,
  useSessionFind,
} from "@/systems/session/hooks/use-session-navigation";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import { sessionTranscriptOptions } from "@/systems/session/lib/query-options";
import {
  findMatchSegments,
  findNeedles,
  findShortcutSeed,
  isFindShortcut,
  isSequenceLoaded,
  navigationRefreshKey,
  type SessionFindSnippetSegment,
  type SessionSequenceRange,
} from "@/systems/session/lib/session-navigation";
import type { SessionFindJumpHandlers } from "@/systems/session/lib/session-navigation-find-store";
import {
  findMatchesInsideFolds,
  findMatchSource,
  indexTranscriptSequences,
  type SessionSequenceIndex,
  visibleSequenceWindow,
} from "@/systems/session/lib/session-navigation-transcript";
import { type SessionTranscriptData } from "@/systems/session/lib/session-transcript-query";
import type {
  SessionTranscriptSearchMatch,
  SessionTranscriptSearchMode,
} from "@/systems/session/types";
import {
  jumpToTrailSequence,
  landNavigationSequence,
  loadNavigationHistory,
  NAVIGATION_LANDING_OFFSET_PX,
  type NavigationLiveState,
} from "../session-navigation-jump";
import { useDrawerFindSync } from "./use-drawer-find-sync";
import { useSessionFindRequest } from "./use-session-find-request";
import { useSubagentNavigationReveal } from "./use-subagent-navigation-reveal";
import type {
  SessionNavigationReveal,
  SessionNavigationTarget,
} from "./session-navigation-target-context";

/** While a turn streams, the navigation reads refetch on this cadence — never per token. */
export const NAVIGATION_STREAM_REFRESH_MS = 5_000;
/** The trail rail needs room beside the transcript column (find-trail artboard). */
export const TRAIL_MIN_PANE_WIDTH_PX = 864;
const OS_WINDOW_SELECTOR = '[data-slot="os-window-surface"]';
const COMPOSER_INPUT_SELECTOR = '[data-testid="composer-input"]';
const COMPOSER_EDITABLE_SELECTOR = `${COMPOSER_INPUT_SELECTOR} [contenteditable="true"]`;
const THREAD_ROOT_SELECTOR = "[data-thread-root]";
const EMPTY_COUNTS: ReadonlyMap<string, number> = new Map();
const EMPTY_NEEDLES: readonly string[] = [];
const EMPTY_RELEASED: ReadonlySet<string> = new Set();

interface VisibleRows {
  first: string | null;
  last: string | null;
}

export interface SessionNavigationHostOptions {
  workspaceId: string;
  sessionId: string;
  viewportRef: RefObject<HTMLDivElement | null>;
  messageCount: number;
  isSessionRunning: boolean;
  readVisibleMessageIds: () => VisibleRows;
  scrollToMessage: (
    messageId: string,
    offsetTop: number,
    locate?: (row: HTMLElement) => Range | null
  ) => Promise<boolean>;
}

export interface SessionNavigationHost {
  find: SessionFindModel;
  findOpen: boolean;
  findFocusKey: number;
  closeFind: () => void;
  isSequenceFolded: (sequence: number) => boolean;
  resolveMatchTime: (match: SessionTranscriptSearchMatch) => number | null;
  resolveMatchSegments: (match: SessionTranscriptSearchMatch) => SessionFindSnippetSegment[];
  /** A jump is loading or landing: far pages must not be released under it. */
  jumpActive: boolean;
  refreshKey: string;
  /** Scrolls to one loaded message. The function is stable, so a stream delta wakes no reader. */
  jumpToMessage: (messageId: string) => void;
  /** Every mounted row reads this value: its identity changes only when one of its fields does. */
  target: SessionNavigationTarget;
  trail: {
    enabled: boolean;
    paneHeightPx: number;
    viewportTopSequence: number | null;
    visibleRange: SessionSequenceRange | null;
    onJumpToSequence: (sequence: number) => void;
  };
}

/** ⌘F belongs to the focused session window; outside the OS shell the viewport is the only one. */
function findShortcutScoped(viewport: HTMLElement): boolean {
  const frame = viewport.closest(OS_WINDOW_SELECTOR);
  return frame === null || frame.hasAttribute("data-focused");
}

function seedFromSelection(viewport: HTMLElement): string {
  const selection = window.getSelection();
  if (!selection || selection.isCollapsed) return "";
  const root = viewport.closest(THREAD_ROOT_SELECTOR) ?? viewport;
  const anchor = selection.anchorNode;
  if (!anchor || !root.contains(anchor)) return "";
  return findShortcutSeed(selection.toString());
}

interface FindState {
  seed: string;
  focusKey: number;
  mode: SessionTranscriptSearchMode;
}

/**
 * The rows of the loaded transcript. The index has its own hook, because the React Compiler does not
 * memoize a value that a function reads after another hook, nor the values derived from it. Then each
 * token gives every mounted row a new navigation target.
 */
function useSequenceIndex(data: SessionTranscriptData | undefined): SessionSequenceIndex {
  return useMemo(() => indexTranscriptSequences(flattenTranscriptEntries(data)), [data]);
}

function useStreamTick(active: boolean): number {
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (!active) return undefined;
    const timer = window.setInterval(() => {
      if (typeof document !== "undefined" && document.visibilityState === "hidden") return;
      setTick(previous => previous + 1);
    }, NAVIGATION_STREAM_REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [active]);
  return tick;
}

function transcriptRefreshKey(
  data: SessionTranscriptData | undefined,
  index: SessionSequenceIndex,
  streamTick: number,
  streaming: boolean
): string {
  const head = data?.pages[0];
  return navigationRefreshKey({
    epoch: head?.epoch ?? null,
    generation: head?.generation ?? null,
    newestSequence: index.range?.to ?? null,
    streamTick,
    streaming,
  });
}

function findOptions(state: FindState | null) {
  return { initialQuery: state?.seed ?? "", mode: state?.mode, open: state !== null };
}

/** The index is new on each delta. The numbers are not, so the trail keeps its range. */
function useStableRange(range: SessionSequenceRange | null): SessionSequenceRange | null {
  const from = range?.from ?? null;
  const to = range?.to ?? null;
  return useMemo(() => (from === null || to === null ? null : { from, to }), [from, to]);
}

/**
 * The viewport's navigation host (task_08): find and the trail over the
 * daemon's full-history reads, landed through the one scroll owner. Jumps to
 * unloaded history pull older pages through the transcript query's own
 * continuation until the cursor is loaded (page release pauses meanwhile), open
 * the settled fold a hit sits behind, and land the row in free mode. Refreshes
 * are keyed on the durable fences and the streaming edge settling, with a slow
 * tick while a turn streams, so token deltas never launch a search.
 */
export function useSessionNavigationHost({
  workspaceId,
  sessionId,
  viewportRef,
  messageCount,
  isSessionRunning,
  readVisibleMessageIds,
  scrollToMessage,
}: SessionNavigationHostOptions): SessionNavigationHost {
  const locale = useLocale();
  const drawerStore = use(AgentMessagesDrawerContext);
  const agentMessages = use(AgentMessageIndexContext);

  const computerId = useCurrentComputerId();
  const queryClient = useQueryClient();
  const profile = useSessionRuntimeRenderContext()?.sessionProfileName ?? "";
  const profileSwitch = useProfileSwitchEpoch();
  const landing = useRef(0);
  const transcriptKey = sessionKeys.forComputer(computerId).transcript(workspaceId, sessionId);
  // A second observer on the canonical transcript query: same cache, no reread
  // of its own — only the continuation (`fetchNextPage`) for jump loading.
  const { data: transcriptData, fetchNextPage } = useInfiniteQuery({
    ...sessionTranscriptOptions(workspaceId, sessionId, computerId, locale),
    notifyOnChangeProps: ["data"],
    refetchOnMount: false,
    refetchOnReconnect: false,
    refetchOnWindowFocus: false,
  });
  const index = useSequenceIndex(transcriptData);
  const streamTick = useStreamTick(isSessionRunning);
  const refreshKey = transcriptRefreshKey(transcriptData, index, streamTick, isSessionRunning);

  const [findState, setFindState] = useState<FindState | null>(null);
  const [jumpActive, setJumpActive] = useState(false);
  const [reveal, setReveal] = useState<SessionNavigationReveal | null>(null);
  const [released, setReleased] = useState<ReadonlySet<string>>(EMPTY_RELEASED);
  const [visible, setVisible] = useState<VisibleRows>({ first: null, last: null });
  const [pane, setPane] = useState({ height: 0, width: 0 });
  const epoch = transcriptData?.pages[0]?.epoch;
  const generation = transcriptData?.pages[0]?.generation;
  useLayoutEffect(() => {
    return () => {
      landing.current += 1;
      setJumpActive(false);
    };
  }, [computerId, profile, profileSwitch, workspaceId, sessionId, epoch, generation]);

  // Jumps outlive the render that started them (pages land in between), so the
  // async handlers read the current scroll owner and matches through one ref.
  const latest = useRef<NavigationLiveState>({
    agentMessages,
    drawerStore,
    matches: [],
    needles: [],
    readVisibleMessageIds,
    scrollToMessage,
  });
  const readIndex = (): SessionSequenceIndex =>
    indexTranscriptSequences(
      flattenTranscriptEntries(queryClient.getQueryData<SessionTranscriptData>(transcriptKey))
    );

  const loadOlderUntil = (sequence: number) =>
    loadNavigationHistory(sequence, {
      readIndex,
      readData: () => queryClient.getQueryData<SessionTranscriptData>(transcriptKey),
      fetchNextPage: () => fetchNextPage(),
      setJumpActive,
    });

  const nativeNavigation = useSubagentNavigationReveal({
    workspaceId,
    sessionId,
    ready: transcriptData !== undefined,
    readIndex,
    scrollToMessage: (...args) => latest.current.scrollToMessage(...args),
    loadOlder: async () => {
      const before = readIndex().range?.from;
      const data = queryClient.getQueryData<SessionTranscriptData>(transcriptKey);
      const last = data?.pages.at(-1);
      if (!last || nextTranscriptPageParam(last) === undefined) return false;
      const result = await fetchNextPage();
      if (result.isError) throw result.error;
      return readIndex().range?.from !== before;
    },
  });
  // Declared after the hook it reads. A closure over a later hook result cannot be memoized.
  const activeDrawerItemRef = useRef<((itemKey: string | null) => void) | null>(null);
  const jumpToSequence = (sequence: number) => {
    nativeNavigation.clear();
    const request = ++landing.current;
    return landNavigationSequence(sequence, {
      isCurrent: () => request === landing.current,
      loadDetails: (cursor, index, callId) =>
        loadMatchedTool(
          queryClient,
          { computerId, workspaceId, sessionId, profile, profileSwitch, callId },
          cursor,
          index
        ),
      onAgentMessageLanded: itemKey => activeDrawerItemRef.current?.(itemKey),
      readIndex,
      latest,
      setJumpActive,
      setReveal,
      setReleased,
    });
  };

  const handlers: SessionFindJumpHandlers = {
    isSequenceLoaded: sequence => isSequenceLoaded(index.range, sequence),
    jumpToSequence,
    loadOlderUntil,
  };

  const find = useSessionFind({
    handlers,
    ...findOptions(findState),
    refreshKey,
    sessionId,
    workspaceId,
  });

  const needles = findState
    ? findNeedles(find.matches, find.committedQuery, find.mode)
    : EMPTY_NEEDLES;

  const drawerFind = useDrawerFindSync(latest, findState !== null, needles);

  useLayoutEffect(() => {
    activeDrawerItemRef.current = drawerFind.setActiveItemKey;
    latest.current = {
      agentMessages,
      drawerStore,
      matches: find.matches,
      needles,
      readVisibleMessageIds,
      scrollToMessage,
    };
  });

  const findRequest = useSessionFindRequest({
    workspaceId,
    find,
    findOpen: findState !== null,
    openFind: text => {
      find.restart(text);
      setFindState(previous => ({
        focusKey: (previous?.focusKey ?? 0) + 1,
        mode: "words",
        seed: text,
      }));
    },
    ready: transcriptData !== undefined,
    sessionId,
  });
  const cancelFindRequest = useEffectEvent(findRequest.cancel);

  // ⌘F / Ctrl+F for the focused session window: opens (or refocuses) the bar,
  // seeded from a selection inside the thread. The browser's own find never runs.
  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (!isFindShortcut(event) || event.defaultPrevented) return;
      const viewport = viewportRef.current;
      if (!viewport || !findShortcutScoped(viewport)) return;
      event.preventDefault();
      const selected = seedFromSelection(viewport);
      cancelFindRequest();
      // The words of a search stay in the field. From here they are found as typed.
      setFindState(previous => ({
        focusKey: (previous?.focusKey ?? 0) + 1,
        mode: "literal",
        seed: selected === "" && previous?.mode === "words" ? previous.seed : selected,
      }));
    };
    document.addEventListener("keydown", handleKeyDown);
    return () => document.removeEventListener("keydown", handleKeyDown);
  }, [viewportRef]);

  // Keep one persistent ResizeObserver and scroll listener per viewport so growing
  // `messageCount` does not tear down and recreate observers on every new message.
  // The first width is read before paint: a transcript from the cache opens with its trail.
  useLayoutEffect(() => {
    const viewport = viewportRef.current;
    if (!viewport) return undefined;
    let frame = 0;
    const sample = () => {
      frame = 0;
      const next = latest.current.readVisibleMessageIds();
      setVisible(previous =>
        previous.first === next.first && previous.last === next.last ? previous : next
      );
    };
    const schedule = () => {
      if (frame === 0) frame = requestAnimationFrame(sample);
    };
    const measure = () => {
      setPane(previous =>
        previous.height === viewport.clientHeight && previous.width === viewport.clientWidth
          ? previous
          : { height: viewport.clientHeight, width: viewport.clientWidth }
      );
    };
    measure();
    const observer = new ResizeObserver(() => {
      measure();
      schedule();
    });
    observer.observe(viewport);
    viewport.addEventListener("scroll", schedule, { passive: true });
    schedule();
    return () => {
      observer.disconnect();
      viewport.removeEventListener("scroll", schedule);
      if (frame !== 0) cancelAnimationFrame(frame);
    };
  }, [viewportRef]);

  useEffect(() => {
    if (!viewportRef.current) return undefined;
    const frame = requestAnimationFrame(() => {
      const next = latest.current.readVisibleMessageIds();
      setVisible(previous =>
        previous.first === next.first && previous.last === next.last ? previous : next
      );
    });
    return () => cancelAnimationFrame(frame);
  }, [messageCount, viewportRef]);

  const closeFind = () => {
    findRequest.cancel();
    landing.current += 1;
    setJumpActive(false);
    setFindState(null);
    drawerFind.clear();
    const root = viewportRef.current?.closest(THREAD_ROOT_SELECTOR);
    const editable =
      root?.querySelector<HTMLElement>(COMPOSER_EDITABLE_SELECTOR) ??
      root?.querySelector<HTMLElement>(COMPOSER_INPUT_SELECTOR);
    editable?.focus();
  };

  // "Behind a fold" as the daemon located it: reasoning or transient tool work
  // of a settled agent entry. The live turn never folds, and a fold a jump is
  // holding open is not behind anything right now.
  const liveEntryId = isSessionRunning ? (index.entries.at(-1)?.messageId ?? null) : null;
  const activeReveal = nativeNavigation.reveal ?? reveal;
  const activeReleased = nativeNavigation.reveal ? nativeNavigation.released : released;
  const matchBehindFold = (sequence: number): boolean => {
    const entry = index.bySequence.get(sequence);
    const match = find.matches.find(candidate => candidate.sequence === sequence);
    const source = match ? findMatchSource(match, entry) : null;
    if (!entry || !match || !source?.insideFold || entry.messageId === liveEntryId) return false;
    const heldOpen =
      activeReveal !== null &&
      activeReveal.turnId === match.turn_id &&
      !activeReleased.has(`turn-fold:${match.turn_id}`);
    return !heldOpen;
  };

  const activeEntry =
    find.activeSequence === null ? undefined : index.bySequence.get(find.activeSequence);
  const { range, top } = visibleSequenceWindow(index, visible.first, visible.last);
  const trailRange = useStableRange(range);

  return {
    closeFind,
    find,
    findFocusKey: findState?.focusKey ?? 0,
    findOpen: findState !== null,
    isSequenceFolded: matchBehindFold,
    jumpActive: jumpActive || nativeNavigation.jumpActive,
    jumpToMessage: messageId => {
      void latest.current.scrollToMessage(messageId, NAVIGATION_LANDING_OFFSET_PX);
    },
    refreshKey,
    resolveMatchSegments: match => findMatchSegments(match, find.committedQuery, find.mode),
    resolveMatchTime: match => index.bySequence.get(match.sequence)?.at ?? null,
    target: {
      activeMessageId: activeEntry?.messageId ?? null,
      foldMatchCounts: findState ? findMatchesInsideFolds(find.matches, index) : EMPTY_COUNTS,
      needles,
      releaseDisclosure: id => {
        if (nativeNavigation.reveal) nativeNavigation.releaseDisclosure(id);
        else setReleased(previous => (previous.has(id) ? previous : new Set([...previous, id])));
      },
      released: activeReleased,
      reveal: activeReveal,
    },
    trail: {
      enabled: pane.width >= TRAIL_MIN_PANE_WIDTH_PX,
      onJumpToSequence: sequence =>
        void jumpToTrailSequence(sequence, { jumpToSequence, loadOlderUntil, readIndex }),
      paneHeightPx: pane.height,
      viewportTopSequence: top,
      visibleRange: trailRange,
    },
  };
}
