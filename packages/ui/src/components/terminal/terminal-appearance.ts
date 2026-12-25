import { loadTerminalFonts } from "./terminal-fonts";
import {
  readTerminalMetrics,
  terminalMetricsEqual,
  type TerminalTypeMetrics,
} from "./terminal-metrics";
import {
  getTerminalInstance,
  notifyTerminalInstance,
  type TerminalInstance,
} from "./terminal-registry";
import { readTerminalTheme, terminalThemesEqual } from "./terminal-theme";

export type TerminalCursorStyle = "block" | "bar" | "underline";

export function applyTerminalContrast(instance: TerminalInstance) {
  const light = instance.host.closest("[data-theme]")?.getAttribute("data-theme") === "light";
  const ratio = instance.minimumContrastRatio || (light ? 4.5 : 1);
  if (instance.terminal.options.minimumContrastRatio !== ratio) {
    instance.terminal.options.minimumContrastRatio = ratio;
  }
}

// Keep a per-emulator offset so a reattachment or theme change retains zoom.
export function zoomTerminal(instance: TerminalInstance, delta: -1 | 0 | 1) {
  const base = readTerminalMetrics(instance.host).fontSize;
  const next =
    delta === 0 ? 0 : Math.min(40, Math.max(8, base + instance.zoomOffset + delta)) - base;
  if (instance.zoomOffset === next) return;
  instance.zoomOffset = next;
  applyResolvedStyle(instance);
}

function readZoomedMetrics(instance: TerminalInstance): TerminalTypeMetrics {
  const metrics = readTerminalMetrics(instance.host);
  if (instance.zoomOffset === 0) return metrics;
  return {
    ...metrics,
    fontSize: Math.min(40, Math.max(8, metrics.fontSize + instance.zoomOffset)),
  };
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
export function applyResolvedStyle(instance: TerminalInstance): void {
  // A host out of the document resolves no styles at all; reading it would
  // write fallback metrics and an empty palette. The next attach re-resolves.
  if (!instance.host.isConnected) return;
  applyTerminalContrast(instance);
  const nextTheme = readTerminalTheme(instance.host);
  const currentTheme = instance.terminal.options.theme ?? {};
  if (!terminalThemesEqual(currentTheme, nextTheme)) {
    instance.terminal.options.theme = nextTheme;
  }
  const nextMetrics = readZoomedMetrics(instance);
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
    const settledMetrics = readZoomedMetrics(instance);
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
