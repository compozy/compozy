"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";

import type { TerminalDimensions, TerminalEngine, TerminalEngineLoader } from "./terminal-engine";
import { createTerminalNavigation } from "./terminal-navigation";
import { loadTerminalFonts } from "./terminal-fonts";
import {
  readTerminalMetrics,
  terminalMetricsEqual,
  type TerminalTypeMetrics,
} from "./terminal-metrics";
import { bindTerminalKeyboard } from "./terminal-input";
import { bindTerminalLinks, type TerminalLinkProvider } from "./terminal-links";
import {
  addTerminalInstanceListener,
  attachTerminalInstance,
  detachTerminalInstance,
  getTerminalInstance,
  notifyTerminalInstance,
  registerTerminalInstance,
  type TerminalInstance,
} from "./terminal-registry";
import { attachTerminalRenderer, type TerminalRendererKind } from "./terminal-renderer";
import { observeTerminalTheme, readTerminalTheme, terminalThemesEqual } from "./terminal-theme";

export interface UseTerminalInstanceOptions {
  instanceKey: string;
  readOnly: boolean;
  screenReaderMode: boolean;
  scrollbackLines: number;
  engineLoader: TerminalEngineLoader;
  linkProvider?: TerminalLinkProvider;
  onData: (data: string) => void;
  onBell?: () => void;
  onSelectionChange: (selection: string) => void;
  isHostShortcut: (event: KeyboardEvent) => boolean;
  onProposeDimensions: (dimensions: TerminalDimensions) => void;
  onRendererChange: (renderer: TerminalRendererKind) => void;
  onAttached: (instance: TerminalInstance) => void;
  onLoadError: (cause: unknown) => void;
}

/** The emulator settings one view wants written onto the buffer it adopts. */
interface TerminalViewOptions {
  readOnly: boolean;
  screenReaderMode: boolean;
  scrollbackLines: number;
}

/**
 * Owns one emulator instance across mounts.
 *
 * Callbacks reach the emulator as effect events, so a re-render never tears the
 * emulator down and a subscription always calls the current props: the effect
 * keys on identity alone, which is what lets a tab switch reattach the same
 * buffer instead of building a new one. Each mount registers its own listener on
 * attach and drops it on detach, so a reattached buffer always talks to the view
 * that is on screen now.
 */
export function useTerminalInstance(options: UseTerminalInstanceOptions): {
  navigation: ReturnType<typeof createTerminalNavigation>["handle"];
  containerRef: React.RefObject<HTMLDivElement | null>;
  instanceRef: React.RefObject<TerminalInstance | null>;
} {
  const [navigation] = useState(createTerminalNavigation);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const instanceRef = useRef<TerminalInstance | null>(null);
  const { instanceKey, engineLoader, readOnly, screenReaderMode, scrollbackLines } = options;

  const hasLinks = !!options.linkProvider;
  const provideLinks = useEffectEvent((line: string) => options.linkProvider?.(line) ?? []);
  const emitData = useEffectEvent((data: string) => {
    // Read-only is a client courtesy, and this is where it is paid: the
    // daemon's lease is the authority, but a watcher's keystrokes never even
    // leave the browser.
    if (options.readOnly) return;
    options.onData(data);
  });
  const emitBell = useEffectEvent(() => options.onBell?.());
  const emitSelectionChange = useEffectEvent((selection: string) => {
    options.onSelectionChange(selection);
  });
  const readHostShortcut = useEffectEvent((event: KeyboardEvent) => options.isHostShortcut(event));
  const emitRendererChange = useEffectEvent((renderer: TerminalRendererKind) => {
    options.onRendererChange(renderer);
  });
  const emitProposedDimensions = useEffectEvent((dimensions: TerminalDimensions) => {
    options.onProposeDimensions(dimensions);
  });
  const emitAttached = useEffectEvent((instance: TerminalInstance) => {
    options.onAttached(instance);
  });
  const emitLoadError = useEffectEvent((cause: unknown) => {
    options.onLoadError(cause);
  });
  const readViewOptions = useEffectEvent((): TerminalViewOptions => ({
    readOnly: options.readOnly,
    screenReaderMode: options.screenReaderMode,
    scrollbackLines: options.scrollbackLines,
  }));

  useEffect(() => {
    const container = containerRef.current;
    if (!container) return undefined;
    let cancelled = false;
    let release: (() => void) | null = null;

    void (async () => {
      let engine: TerminalEngine;
      try {
        engine = await engineLoader();
      } catch (cause: unknown) {
        if (!cancelled) emitLoadError(cause);
        return;
      }
      if (cancelled) return;
      // The atlas rasterizes whatever faces are resident when the emulator
      // opens, so the stack gets a bounded head start; a face slower than the
      // budget still lands through the refresh scheduled below.
      const fonts = loadTerminalFonts(container);
      await fonts.firstPaint;
      if (cancelled) return;
      const instance =
        getTerminalInstance(instanceKey) ??
        createInstance(engine, instanceKey, container, emitRendererChange);
      attachTerminalInstance(instance, container);
      const unsubscribe = addTerminalInstanceListener(instance, {
        onData: emitData,
        onBell: emitBell,
        clearSearch: navigation.handle.clearSearch,
        onSelectionChange: emitSelectionChange,
        isHostShortcut: readHostShortcut,
        onRendererChange: emitRendererChange,
        // A new face changes the cell size under an unchanged container, so
        // the resize observer stays silent; the daemon still needs the new fit.
        onMetricsChange: () =>
          reportProposedDimensions(instance, container, emitProposedDimensions),
      });
      const releaseLinks = hasLinks ? bindTerminalLinks(instance, provideLinks) : undefined;
      const releaseNavigation = navigation.attach(instance);
      release = () => {
        unsubscribe();
        releaseLinks?.();
        releaseNavigation();
        detachTerminalInstance(instance);
        if (instanceRef.current === instance) instanceRef.current = null;
      };
      refreshTerminalPaint(instance);
      applyResolvedStyle(instance);
      applyViewOptions(instance, readViewOptions());
      instanceRef.current = instance;
      emitAttached(instance);
      emitRendererChange(instance.renderer.kind);
      // The first proposal has to come from the attach itself. A container that
      // never resizes again would otherwise leave the daemon with no size at
      // all, and the resize observer only speaks when geometry changes.
      reportProposedDimensions(instance, container, emitProposedDimensions);
      scheduleGlyphRefresh(instance, fonts.settled);
    })();

    return () => {
      cancelled = true;
      release?.();
      release = null;
    };
  }, [engineLoader, instanceKey, navigation, hasLinks]);

  useEffect(() => {
    const instance = instanceRef.current;
    if (!instance) return;
    applyViewOptions(instance, { readOnly, screenReaderMode, scrollbackLines });
  }, [readOnly, screenReaderMode, scrollbackLines]);

  useEffect(() => {
    const container = containerRef.current;
    const view = container?.ownerDocument?.defaultView;
    if (!container || !view || typeof view.ResizeObserver !== "function") return undefined;
    const observer = new view.ResizeObserver(() => {
      const instance = instanceRef.current;
      if (instance) reportProposedDimensions(instance, container, emitProposedDimensions);
    });
    observer.observe(container);
    return () => observer.disconnect();
  }, []);

  return { containerRef, instanceRef, navigation: navigation.handle };
}

/**
 * Writes the mounting view's options onto the emulator.
 *
 * Called on every attach, because a reattached instance was last configured by
 * whichever view showed it before — a watch-only pane must not inherit a
 * writable pane's settings just because the buffer survived.
 */
function applyViewOptions(instance: TerminalInstance, view: TerminalViewOptions): void {
  Object.assign(instance.terminal.options, readOnlyOptions(view.readOnly), {
    screenReaderMode: view.screenReaderMode,
    scrollback: view.scrollbackLines,
  });
  // The emulator has no hollow *active* cursor. A watcher stays unfocused so
  // the outline inactive style is the only cursor it can paint.
  if (view.readOnly) instance.terminal.blur();
}

/**
 * Publishes a size the container could host. A degenerate fit says nothing,
 * and neither does a view without a rendered box: under a hidden ancestor the
 * fit addon reads the host's percentage sizes as pixel counts and proposes a
 * few cells, which the daemon would apply to every attachment of the PTY.
 * A hidden view keeps whatever it last proposed while it was shown.
 */
function reportProposedDimensions(
  instance: TerminalInstance,
  container: HTMLElement,
  report: (dimensions: TerminalDimensions) => void
): void {
  if (!hasRenderedBox(container)) return;
  const proposed = instance.fit.proposeDimensions();
  if (proposed && proposed.cols > 0 && proposed.rows > 0) {
    report(proposed);
  }
}

/** A box the layout actually produced, and not one a hidden ancestor collapsed. */
function hasRenderedBox(element: HTMLElement): boolean {
  if (element.getClientRects().length === 0) return false;
  return typeof element.checkVisibility === "function" ? element.checkVisibility() : true;
}

function createInstance(
  engine: TerminalEngine,
  instanceKey: string,
  container: HTMLElement,
  onRendererFallback: (renderer: TerminalRendererKind) => void
): TerminalInstance {
  const host = container.ownerDocument.createElement("div");
  host.dataset.slot = "terminal-view-host";
  host.style.width = "100%";
  host.style.height = "100%";
  container.appendChild(host);

  // Style is resolved through the host, never through the mounting container:
  // the host travels with the emulator, so a reattached buffer keeps reading
  // live tokens instead of the first container it ever saw.
  const metrics = readTerminalMetrics(host);
  const terminal = engine.createTerminal({
    ...readOnlyOptions(false),
    // The pinned search addon uses decorations. Proposed APIs stay inside this adapter.
    allowProposedApi: true,
    drawBoldTextInBrightColors: true,
    fontFamily: metrics.fontFamily,
    fontSize: metrics.fontSize,
    letterSpacing: metrics.letterSpacing,
    lineHeight: metrics.lineHeight,
    theme: readTerminalTheme(host),
  });
  const fit = engine.createFitAddon();
  terminal.loadAddon(fit);
  terminal.open(host);
  const search = engine.createSearchAddon();
  terminal.loadAddon(search);

  const instance = registerTerminalInstance({
    key: instanceKey,
    terminal,
    fit,
    search,
    host,
    hoveredLink: null,
    renderer: { kind: "dom", dispose: () => undefined },
    mountCount: 0,
    metricsEpoch: 0,
    listeners: new Set(),
    teardown: [],
  });
  instance.renderer = attachTerminalRenderer({
    engine,
    terminal,
    onFallback: kind => {
      instance.renderer = { kind, dispose: () => undefined };
      notifyTerminalInstance(instance, listener => listener.onRendererChange(kind));
      // The very first mount subscribes after the renderer is attached, so a
      // failure during construction has no listener to reach yet.
      if (instance.listeners.size === 0) onRendererFallback(kind);
    },
  });
  bindInstanceEvents(instance);
  return instance;
}

/**
 * Instance-scoped subscriptions, created once and torn down only with the
 * emulator. They fan out to whichever views are mounted, which is what keeps a
 * reattached buffer wired to the pane on screen.
 */
function bindInstanceEvents(instance: TerminalInstance): void {
  bindTerminalKeyboard(instance);
  // Only lexical links may be activated. Also block OSC 8 in retained or imported output.
  const hyperlinks = instance.terminal.parser.registerOscHandler(8, () => true);
  const data = instance.terminal.onData(payload => {
    notifyTerminalInstance(instance, listener => listener.onData(payload));
  });
  const bell = instance.terminal.onBell(() => {
    notifyTerminalInstance(instance, listener => listener.onBell());
  });
  const selection = instance.terminal.onSelectionChange(() => {
    const selected = instance.terminal.getSelection();
    notifyTerminalInstance(instance, listener => listener.onSelectionChange(selected));
  });
  const theme = observeTerminalTheme(instance.host, () => applyResolvedStyle(instance));
  instance.teardown.push(
    () => hyperlinks.dispose(),
    () => data.dispose(),
    () => bell.dispose(),
    () => selection.dispose(),
    theme
  );
}

/**
 * Re-resolves palette and metrics from live CSS, writing only on drift.
 *
 * The palette is written at once. A new face or size is loaded first and
 * written only once loading settled — with no first-paint budget, because the
 * terminal keeps painting with its current face meanwhile: the emulator
 * measures its cell and rasterizes the atlas at the moment of the write, and a
 * write ahead of the face would keep fallback metrics after the face lands.
 */
function applyResolvedStyle(instance: TerminalInstance): void {
  // A host out of the document resolves no styles at all; reading it would
  // write fallback metrics and an empty palette. The next attach re-resolves.
  if (!instance.host.isConnected) return;
  const nextTheme = readTerminalTheme(instance.host);
  const currentTheme = instance.terminal.options.theme ?? {};
  if (!terminalThemesEqual(currentTheme, nextTheme)) {
    instance.terminal.options.theme = nextTheme;
  }
  const nextMetrics = readTerminalMetrics(instance.host);
  const currentMetrics = readAppliedMetrics(instance);
  if (terminalMetricsEqual(currentMetrics, nextMetrics)) return;
  instance.metricsEpoch += 1;
  const epoch = instance.metricsEpoch;
  if (sameFace(currentMetrics, nextMetrics)) {
    writeMetrics(instance, nextMetrics);
    return;
  }
  const fonts = loadTerminalFonts(instance.host);
  void fonts.settled.then(() => {
    if (!isCurrentMetricsChange(instance, epoch)) return;
    const settledMetrics = readTerminalMetrics(instance.host);
    // The face changed again while this one loaded; that stack is the one owed
    // a load, so chase it rather than write a face nobody waited for.
    if (!sameFace(settledMetrics, nextMetrics)) {
      applyResolvedStyle(instance);
      return;
    }
    writeMetrics(instance, settledMetrics);
  });
}

function readAppliedMetrics(instance: TerminalInstance): TerminalTypeMetrics {
  return {
    fontFamily: instance.terminal.options.fontFamily ?? "",
    fontSize: instance.terminal.options.fontSize ?? 0,
    lineHeight: instance.terminal.options.lineHeight ?? 0,
    letterSpacing: instance.terminal.options.letterSpacing ?? 0,
  };
}

/** Same face and size: nothing new to load, only spacing may differ. */
function sameFace(left: TerminalTypeMetrics, right: TerminalTypeMetrics): boolean {
  return left.fontFamily === right.fontFamily && left.fontSize === right.fontSize;
}

/** False once a newer change began, or the instance was destroyed, replaced or detached. */
function isCurrentMetricsChange(instance: TerminalInstance, epoch: number): boolean {
  return (
    instance.metricsEpoch === epoch &&
    getTerminalInstance(instance.key) === instance &&
    instance.host.isConnected
  );
}

/** Writes metrics, which re-measures the cell, then asks every view for a new fit. */
function writeMetrics(instance: TerminalInstance, metrics: TerminalTypeMetrics): void {
  Object.assign(instance.terminal.options, metrics);
  notifyTerminalInstance(instance, listener => listener.onMetricsChange());
}

/**
 * Watching reads as a hollow, still cursor. The emulator has no hollow *active*
 * cursor, so a read-only view also declines focus — the outline style is then
 * the only cursor it can paint. A writable pane that merely lost focus keeps the
 * solid block, so an idle shell still shows where input will land.
 */
function readOnlyOptions(readOnly: boolean): {
  cursorBlink: boolean;
  cursorInactiveStyle: "outline" | "block";
  cursorStyle: "block";
  disableStdin: boolean;
} {
  return {
    cursorBlink: !readOnly,
    cursorInactiveStyle: readOnly ? "outline" : "block",
    cursorStyle: "block",
    disableStdin: readOnly,
  };
}

/**
 * A re-attached host paints nothing until the emulator is told to repaint: the
 * renderer skipped every frame while the node was out of the document.
 */
function refreshTerminalPaint(instance: TerminalInstance): void {
  const rows = instance.terminal.rows;
  if (rows > 0) instance.terminal.refresh(0, rows - 1);
}

/**
 * A face that arrived after the emulator opened leaves stale tofu in the glyph
 * atlas, because cells are only re-rasterized when the cache is cleared. One
 * clear per late arrival, skipped when the instance was destroyed or replaced
 * while the font was still in flight.
 */
function scheduleGlyphRefresh(instance: TerminalInstance, settled: Promise<boolean>): void {
  void settled.then(loaded => {
    if (!loaded) return;
    if (getTerminalInstance(instance.key) !== instance) return;
    instance.terminal.clearTextureAtlas();
    refreshTerminalPaint(instance);
  });
}
