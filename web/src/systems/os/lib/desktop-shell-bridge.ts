import type { Locale, LocalePreference } from "@compozy/i18n";
import { z } from "zod";

import type { ThemePreference } from "@/systems/theme";

import {
  globalShortcutRegistrationSchema,
  type GlobalShortcutRegistrationStatus,
} from "./window-manager-global-shortcut-schema";

export type { GlobalShortcutRegistrationStatus };

export interface GlobalShortcutBindingWire {
  command_id: string;
  chord: string;
}

export interface GlobalShortcutRegistrationWire {
  command_id: string;
  intended_chord: string;
  active_chord?: string;
  status: GlobalShortcutRegistrationStatus;
  reason?: string;
  settings_url?: string;
}

/** Parameters of `files.openInEditor`: an absolute or `~/` path and the session's inside roots. */
export interface OpenInEditorParams {
  path: string;
  line?: number;
  column?: number;
  roots: string[];
}

export type OpenInEditorErrorCode =
  | "target_unknown"
  | "target_unavailable"
  | "not_found"
  | "not_a_file"
  | "unsafe_file"
  | "editor_invalid"
  | "editor_unavailable"
  | "editor_not_configured"
  | "editor_failed";

export type OpenInEditorResult =
  | { status: "opened" }
  | { status: "cancelled" }
  | { status: "error"; code: OpenInEditorErrorCode; message: string };

export interface DesktopShellEventMap {
  "shell:summon": { command_id: string };
}

/** A key that the web shell uses while a page of the desktop app has the keyboard. */
export interface DesktopBrowserChord {
  /** A saved override retains its original physical position. */
  physical?: boolean;
  /** The canonical key of a shell command. */
  code?: string;
  /** The character of a Browser key. */
  key?: string;
  alt: boolean;
  control: boolean;
  meta: boolean;
  shift: boolean;
  /** The page gets the key first. */
  page: boolean;
}

interface DesktopBrowserBridge {
  authorize(tabId: string): Promise<{ src: string; partition: string }>;
  setDisplay(tabId: string, fill: boolean, zoom: number): Promise<void>;
  /** Absent on older desktop apps, which take a fixed set of keys. */
  setKeymap?(keymap: DesktopBrowserChord[]): Promise<void>;
  showDownload(id: string): Promise<void>;
  /** Absent on older desktop apps, which keep no file for the operator. */
  saveDownload?(id: string): Promise<void>;
  pick(tabId: string, annotationId: string | null): Promise<void>;
  on(
    event:
      | "open_tab"
      | "release"
      | "disconnected"
      | "popup"
      | "crash"
      | "shortcut"
      | "download"
      | "turn"
      | "pointer"
      | "pick"
      | "pick_cancelled"
      | "devtools"
      | "context_menu",
    listener: (data: Record<string, unknown>) => void
  ): () => void;
  toggleDevTools(tabId: string): Promise<void>;
}

/** A system permission with a settings page that the desktop shell can open. */
export type NativeAppPermission = "accessibility" | "screen_recording" | "input_monitoring";

export interface CompozyShellBridge {
  readonly browser?: DesktopBrowserBridge;
  readonly locale?: {
    get(): Promise<LocalePreference | null>;
    set(preference: LocalePreference, locale: Locale): Promise<void>;
  };
  readonly platform: string;
  on<Event extends keyof DesktopShellEventMap>(
    event: Event,
    listener: (payload: DesktopShellEventMap[Event]) => void
  ): () => void;
  readonly globalShortcuts: {
    sync(bindings: GlobalShortcutBindingWire[]): Promise<GlobalShortcutRegistrationWire[]>;
    status(): Promise<GlobalShortcutRegistrationWire[]>;
  };
  /**
   * Product paths that the app asks the page to open. While a listener exists, the app does not
   * reload the page for them. Absent on desktop shells that predate it.
   */
  readonly routes?: {
    onOpen(listener: (path: string) => void): () => void;
  };
  /**
   * Reports the theme preference so native chrome and window backgrounds follow
   * it. Absent on desktop shells that predate theming.
   */
  readonly theme?: {
    set(preference: ThemePreference): Promise<void>;
  };
  /**
   * Shows the open attention count on the app icon (macOS Dock, Linux launchers,
   * Windows taskbar); `0` hides it. Absent on desktop shells that predate it.
   */
  readonly attention?: {
    readonly tray?: boolean;
    setBadgeCount(count: number, working?: boolean, closeBehavior?: string): Promise<void>;
    /** Restores and raises the app window. Absent on desktop shells that predate it. */
    reveal?(): Promise<void>;
  };
  /**
   * Opens the system settings page of one permission for desktop apps. The shell owns the
   * address of each page. Absent on desktop shells that predate it.
   */
  readonly nativeApps?: {
    openPermission(permission: NativeAppPermission): Promise<void>;
  };
  /**
   * Native OS dialogs. `pickDirectory` resolves the chosen absolute folder, or
   * `null` on cancel. Absent on desktop shells that predate it.
   */
  readonly dialogs?: {
    pickDirectory(options?: { default_path?: string }): Promise<string | null>;
  };
  /**
   * Opens a local file in the operator's editor. The shell confirms targets outside `roots`
   * natively and reads the editor command itself. Absent on desktop shells that predate it.
   */
  readonly files?: {
    getDroppedFilePath?(file: File): string;
    listOpenTargets?(): Promise<OpenTarget[]>;
    openWith?(params: OpenInEditorParams & { target: string }): Promise<OpenInEditorResult>;
    openInEditor(params: OpenInEditorParams): Promise<OpenInEditorResult>;
  };
}

declare global {
  interface Window {
    compozyShell?: CompozyShellBridge;
    compozyDesktop?: { browser?: DesktopBrowserBridge };
  }
}

export function parseGlobalShortcutRegistrations(value: unknown): GlobalShortcutRegistrationWire[] {
  return z.array(globalShortcutRegistrationSchema).parse(value);
}

export function desktopShellBridge(): CompozyShellBridge | null {
  if (typeof window === "undefined") return null;
  return window.compozyShell ?? null;
}

export function desktopBrowserBridge(): DesktopBrowserBridge | undefined {
  if (typeof window === "undefined") return undefined;
  return window.compozyDesktop?.browser ?? window.compozyShell?.browser;
}

export function isDesktopShell(): boolean {
  return desktopShellBridge() !== null;
}

/**
 * Reports the open attention count to the desktop app icon. A plain browser
 * (or an older shell) has no `attention` bridge: nothing to do.
 */
export function reportDesktopAttentionBadge(
  count: number,
  working = false,
  closeBehavior = "quit"
): void {
  const attention = desktopShellBridge()?.attention;
  if (!attention) return;
  const update = attention.tray
    ? attention.setBadgeCount(count, working, closeBehavior)
    : attention.setBadgeCount(count);
  update.catch((error: unknown) => {
    console.warn("Failed to report the attention count to the desktop shell", error);
  });
}

/**
 * Brings the desktop app window forward. The page cannot do this: its own `window.focus()` leaves a
 * minimized or covered native window where it is. A plain browser has no window to raise here.
 */
export function revealDesktopWindow(): void {
  desktopShellBridge()
    ?.attention?.reveal?.()
    .catch((error: unknown) => {
      console.warn("Failed to bring the desktop window forward", error);
    });
}

/**
 * One app the desktop shell can hand a path to. `default` takes files only; `terminal` opens a
 * folder, or the folder of a file. A desktop shell that predates them lists neither.
 */
export interface OpenTarget {
  id: string;
  label: string;
  kind: "editor" | "default" | "terminal" | "reveal";
  supportsLine: boolean;
}
