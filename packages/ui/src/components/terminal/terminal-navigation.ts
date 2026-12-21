import type { ISearchOptions } from "@xterm/addon-search";
import type { Terminal } from "@xterm/xterm";

import { clearTerminalScrollback, type TerminalInstance } from "./terminal-registry";

export interface TerminalSearchOptions {
  caseSensitive?: boolean;
  wholeWord?: boolean;
  regex?: boolean;
  incremental?: boolean;
}

export interface TerminalSearchResult {
  /** A one-based position. Null when the addon cannot index the active match. */
  current: number | null;
  total: number;
  limited: boolean;
  invalidRegex?: boolean;
}

export interface TerminalScrollPosition {
  viewportY: number;
  baseY: number;
  atBottom: boolean;
  /** Parsed output since the last frame, even if the scrollback ring is full. */
  output: boolean;
}

export interface TerminalNavigationHandle {
  findNext(term: string, options?: TerminalSearchOptions): boolean;
  findPrevious(term: string, options?: TerminalSearchOptions): boolean;
  clearSearch(): void;
  onSearchResults(listener: (result: TerminalSearchResult) => void): () => void;
  onScrollPosition(listener: (position: TerminalScrollPosition) => void): () => void;
  scrollToBottom(): void;
  scrollToTop(): void;
  scrollLines(lines: number): void;
  scrollPages(pages: number): void;
  selectAll(): void;
  clear(): void;
  isMouseTracking(): boolean;
}

export const TERMINAL_HIGHLIGHT_LIMIT = 1000;

function searchColors(host: HTMLElement): NonNullable<ISearchOptions["decorations"]> {
  const style = host.ownerDocument.defaultView?.getComputedStyle(host);
  const color = (key: string) => style?.getPropertyValue(key).trim() ?? "";
  const match = color("--terminal-search-match");
  const active = color("--terminal-search-active");
  return {
    matchBackground: match,
    matchOverviewRuler: match,
    activeMatchBackground: active,
    activeMatchBorder: color("--terminal-search-border"),
    activeMatchColorOverviewRuler: active,
  };
}

function observePosition(
  terminal: Terminal,
  view: Window,
  emit: (position: TerminalScrollPosition) => void
) {
  let frame: number | undefined;
  let output = false;
  const schedule = () => {
    if (frame !== undefined) return;
    frame = view.requestAnimationFrame(() => {
      frame = undefined;
      const { viewportY, baseY } = terminal.buffer.active;
      emit({ viewportY, baseY, atBottom: viewportY >= baseY, output });
      output = false;
    });
  };
  const subscriptions = [
    terminal.onScroll(schedule),
    terminal.onResize(schedule),
    terminal.buffer.onBufferChange(schedule),
    terminal.onWriteParsed(() => {
      output = true;
      schedule();
    }),
  ];
  schedule();
  return () => {
    if (frame !== undefined) view.cancelAnimationFrame(frame);
    for (const subscription of subscriptions) subscription.dispose();
  };
}

/** A view can subscribe before the lazy engine arrives. Only its mounted buffer may publish. */
export function createTerminalNavigation() {
  let instance: TerminalInstance | undefined;
  let stopObserving: (() => void) | undefined;
  const results = new Set<(result: TerminalSearchResult) => void>();
  const scroll = new Set<(position: TerminalScrollPosition) => void>();
  let query: { term: string; options: TerminalSearchOptions; invalid?: boolean } | undefined;

  function observeScroll() {
    const view = instance?.host.ownerDocument.defaultView;
    if (!instance || !view || stopObserving || !scroll.size) return;
    stopObserving = observePosition(instance.terminal, view, position => {
      for (const listener of scroll) listener(position);
    });
  }

  function clearSearch() {
    if (!query) return;
    query = undefined;
    instance?.search.clearDecorations();
    instance?.terminal.clearSelection();
    for (const listener of results) listener({ current: null, total: 0, limited: false });
  }

  function find(
    direction: "findNext" | "findPrevious",
    term: string,
    options: TerminalSearchOptions = {}
  ) {
    if (query?.invalid) clearSearch();
    if (!term) {
      clearSearch();
      return false;
    }
    if (
      query &&
      (query.options.regex !== options.regex ||
        query.options.caseSensitive !== options.caseSensitive ||
        query.options.wholeWord !== options.wholeWord)
    ) {
      instance?.search.clearDecorations();
    }
    query = { term, options };
    if (!instance) return false;
    try {
      return instance.search[direction](term, {
        ...options,
        decorations: searchColors(instance.host),
      });
    } catch (error) {
      if (!options.regex || !(error instanceof SyntaxError)) throw error;
      query.invalid = true;
      // The addon owns regex parsing. Drop its cached term before the next output frame.
      instance.search.clearDecorations();
      instance.terminal.clearSelection();
      for (const listener of results) {
        listener({ current: null, total: 0, limited: false, invalidRegex: true });
      }
      return false;
    }
  }

  const handle: TerminalNavigationHandle = {
    findNext: (term, options) => find("findNext", term, options),
    findPrevious: (term, options) => find("findPrevious", term, options),
    clearSearch,
    onSearchResults(listener) {
      results.add(listener);
      return () => {
        results.delete(listener);
      };
    },
    onScrollPosition(listener) {
      scroll.add(listener);
      observeScroll();
      return () => {
        scroll.delete(listener);
        if (scroll.size === 0) {
          stopObserving?.();
          stopObserving = undefined;
        }
      };
    },
    scrollToBottom: () => instance?.terminal.scrollToBottom(),
    scrollToTop: () => instance?.terminal.scrollToTop(),
    scrollLines: lines => instance?.terminal.scrollLines(lines),
    scrollPages: pages => instance?.terminal.scrollPages(pages),
    selectAll: () => instance?.terminal.selectAll(),
    clear() {
      if (instance) clearTerminalScrollback(instance);
      else clearSearch();
    },
    isMouseTracking: () => !!instance && instance.terminal.modes.mouseTrackingMode !== "none",
  };

  return {
    handle,
    attach(next: TerminalInstance) {
      instance = next;
      const subscription = next.search.onDidChangeResults(({ resultIndex, resultCount }) => {
        if (query?.invalid) return;
        for (const listener of results) {
          listener({
            current: resultIndex < 0 ? null : resultIndex + 1,
            total: resultCount,
            limited: resultCount >= TERMINAL_HIGHLIGHT_LIMIT,
          });
        }
      });
      observeScroll();
      if (query) find("findNext", query.term, query.options);
      return () => {
        subscription.dispose();
        stopObserving?.();
        stopObserving = undefined;
        clearSearch();
        instance = undefined;
      };
    },
  };
}
