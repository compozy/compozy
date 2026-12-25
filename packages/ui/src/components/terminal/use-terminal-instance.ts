"use client";

import { useEffect, useEffectEvent, useRef, useState } from "react";

import type { TerminalDimensions, TerminalEngine, TerminalEngineLoader } from "./terminal-engine";
import { createTerminalNavigation } from "./terminal-navigation";
import { loadTerminalFonts } from "./terminal-fonts";
import { readTerminalMetrics } from "./terminal-metrics";
import {
  applyResolvedStyle,
  applyTerminalContrast,
  type TerminalCursorStyle,
} from "./terminal-appearance";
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
import { observeTerminalScrollbar } from "./terminal-scrollbar";
import { observeTerminalViewport } from "./terminal-viewport";
import { createTerminalRenderer, type TerminalRendererKind } from "./terminal-renderer";
import { observeTerminalTheme, readTerminalTheme } from "./terminal-theme";

export interface UseTerminalInstanceOptions extends TerminalViewOptions {
  instanceKey: string;
  visible: boolean;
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
  cursorStyle: TerminalCursorStyle;
  cursorBlink: boolean;
  minimumContrastRatio: number;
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
  const viewportRef = useRef<ReturnType<typeof observeTerminalViewport> | null>(null);
  const isVisible = useEffectEvent(() => options.visible);
  const cursorBlinks = useEffectEvent(() => !options.readOnly && options.cursorBlink);
  const [navigation] = useState(createTerminalNavigation);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const instanceRef = useRef<TerminalInstance | null>(null);
  const {
    instanceKey,
    engineLoader,
    readOnly,
    screenReaderMode,
    scrollbackLines,
    cursorBlink,
    cursorStyle,
    minimumContrastRatio,
  } = options;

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
    cursorStyle: options.cursorStyle,
    cursorBlink: options.cursorBlink,
    minimumContrastRatio: options.minimumContrastRatio,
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
        getTerminalInstance(instanceKey) ?? createInstance(engine, instanceKey, container);
      attachTerminalInstance(instance, container);
      const viewport = observeTerminalViewport({
        container,
        instance,
        visible: isVisible,
        blink: cursorBlinks,
        propose: emitProposedDimensions,
      });
      viewportRef.current = viewport;
      const releaseScrollbar = observeTerminalScrollbar(container, instance.terminal);
      const unsubscribe = addTerminalInstanceListener(instance, {
        onData: emitData,
        onBell: emitBell,
        clearSearch: navigation.handle.clearSearch,
        onSelectionChange: emitSelectionChange,
        isHostShortcut: readHostShortcut,
        onRendererChange: emitRendererChange,
        // A new face changes the cell size under an unchanged container, so
        // the resize observer stays silent; the daemon still needs the new fit.
        onMetricsChange: () => viewport.refresh(true),
      });
      const releaseLinks = hasLinks ? bindTerminalLinks(instance, provideLinks) : undefined;
      const releaseNavigation = navigation.attach(instance);
      release = () => {
        unsubscribe();
        viewport.dispose();
        releaseScrollbar();
        viewportRef.current = null;
        releaseLinks?.();
        releaseNavigation();
        detachTerminalInstance(instance);
        if (instanceRef.current === instance) instanceRef.current = null;
      };
      applyResolvedStyle(instance);
      applyViewOptions(instance, readViewOptions());
      instanceRef.current = instance;
      viewport.refresh();
      emitAttached(instance);
      emitRendererChange(instance.renderer.kind);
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
    applyViewOptions(instance, {
      readOnly,
      screenReaderMode,
      scrollbackLines,
      cursorBlink,
      cursorStyle,
      minimumContrastRatio,
    });
    viewportRef.current?.refresh();
  }, [
    readOnly,
    screenReaderMode,
    scrollbackLines,
    cursorBlink,
    cursorStyle,
    minimumContrastRatio,
    options.visible,
  ]);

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
  instance.minimumContrastRatio = view.minimumContrastRatio;
  applyTerminalContrast(instance);
  Object.assign(
    instance.terminal.options,
    readOnlyOptions(view.readOnly, view.cursorStyle, view.cursorBlink),
    {
      screenReaderMode: view.screenReaderMode,
      scrollback: view.scrollbackLines,
    }
  );
  handOverFocus(instance, view.readOnly);
}

/**
 * Moves the keyboard between the emulator and its container as input opens and
 * closes.
 *
 * The emulator has no hollow *active* cursor, so a watcher keeps the emulator
 * unfocused and the outline style is the only cursor it can paint. The person
 * did not leave, though: the container holds their place, so an ended shell
 * still answers the keyboard and a reconnect returns the cursor to the grid.
 */
function handOverFocus(instance: TerminalInstance, readOnly: boolean): void {
  const { host, terminal } = instance;
  const container = host.parentElement;
  const focused = host.ownerDocument.activeElement;
  // A read-only grid must not be a second tab stop behind its own container.
  if (terminal.textarea) terminal.textarea.tabIndex = readOnly ? -1 : 0;
  if (!readOnly) {
    if (container && focused === container) terminal.focus();
    return;
  }
  const held = host.contains(focused);
  terminal.blur();
  if (held) container?.focus({ preventScroll: true });
}

function createInstance(
  engine: TerminalEngine,
  instanceKey: string,
  container: HTMLElement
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

  const renderer = createTerminalRenderer(engine, terminal, kind => {
    notifyTerminalInstance(instance, listener => listener.onRendererChange(kind));
  });
  const instance = registerTerminalInstance({
    key: instanceKey,
    terminal,
    fit,
    search,
    host,
    hoveredLink: null,
    renderer,
    mountCount: 0,
    metricsEpoch: 0,
    zoomOffset: 0,
    minimumContrastRatio: 0,
    listeners: new Set(),
    teardown: [],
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
 * Watching reads as a hollow, still cursor. The emulator has no hollow *active*
 * cursor, so a read-only view also declines focus — the outline style is then
 * the only cursor it can paint. A writable pane that merely lost focus keeps the
 * solid block, so an idle shell still shows where input will land.
 */
function readOnlyOptions(
  readOnly: boolean,
  style: TerminalCursorStyle = "block",
  blink = true
): {
  cursorBlink: boolean;
  cursorInactiveStyle: "outline" | "block";
  cursorStyle: TerminalCursorStyle;
  disableStdin: boolean;
} {
  return {
    cursorBlink: !readOnly && blink,
    cursorInactiveStyle: readOnly ? "outline" : "block",
    cursorStyle: readOnly ? "block" : style,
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
