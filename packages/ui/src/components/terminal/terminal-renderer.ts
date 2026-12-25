/**
 * Accelerated rendering with a fallback that is scoped to one terminal.
 *
 * The fallback deliberately keeps no module-level state. A machine that fails
 * to give one terminal a GPU context very often gives the next one a context
 * just fine — a process-global latch turns one recoverable failure into a
 * permanently degraded session for every pane on screen.
 */

import type { Terminal } from "@xterm/xterm";

import type { TerminalEngine, TerminalRendererAddon } from "./terminal-engine";

export type TerminalRendererKind = "webgl" | "dom";

export interface TerminalRendererBinding {
  readonly kind: TerminalRendererKind;
  setVisible(visible: boolean): void;
  dispose(): void;
}

const HIDDEN_RELEASE_MS = 15_000;
const CONTEXT_RETRY_MS = 1_000;

/** Own the accelerated context separately from the scrollback and parser.
 * A single retry lets a graphics reset recover without creating a loss loop.
 */
export function createTerminalRenderer(
  engine: TerminalEngine,
  terminal: Terminal,
  onChange: (kind: TerminalRendererKind) => void
): TerminalRendererBinding {
  let addon: TerminalRendererAddon | null = null;
  let subscription: { dispose(): void } | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let visible = false;
  let disposed = false;
  let failures = 0;

  function release() {
    subscription?.dispose();
    subscription = undefined;
    const current = addon;
    addon = null;
    disposeQuietly(current);
  }

  function lost() {
    if (disposed || !addon) return;
    release();
    failures++;
    onChange("dom");
    if (visible && failures === 1) timer = setTimeout(activate, CONTEXT_RETRY_MS);
  }

  function activate() {
    if (disposed || addon || !visible || failures > 1) return;
    try {
      addon = engine.createRendererAddon();
      terminal.loadAddon(addon);
      subscription = addon.onContextLoss(lost);
    } catch {
      release();
      failures = 2;
      return;
    }
    onChange("webgl");
  }

  return {
    get kind() {
      return addon ? "webgl" : "dom";
    },
    setVisible(next) {
      if (disposed || next === visible) return;
      visible = next;
      clearTimeout(timer);
      if (visible) {
        activate();
      } else if (addon) {
        timer = setTimeout(() => {
          if (disposed || visible) return;
          release();
          onChange("dom");
        }, HIDDEN_RELEASE_MS);
      }
    },
    dispose() {
      disposed = true;
      clearTimeout(timer);
      release();
    },
  };
}

function disposeQuietly(addon: TerminalRendererAddon | null): void {
  if (!addon) return;
  try {
    addon.dispose();
  } catch {
    // A renderer that cannot even dispose is already gone; the DOM renderer
    // takes over either way and the terminal must not die with the addon.
  }
}
