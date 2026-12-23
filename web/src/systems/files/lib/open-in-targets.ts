import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/files";
import { desktopShellBridge, type OpenTarget } from "@/systems/os";

export interface OpenInRequest {
  /** Root-relative path; empty for the root itself. */
  path: string;
  /** `path` leaves the root: it is the absolute or `~/` path of a link, as written. */
  external?: boolean;
  line?: number;
  directory?: boolean;
}

/** One root's desktop Open in targets and verbs (`useOpenIn`). */
export interface OpenIn {
  targets: OpenTarget[];
  /** The first detection has not answered yet: an empty `targets` means nothing is known. */
  loading: boolean;
  /** The split button's primary: the last-used target, else the first editor, else reveal. */
  primary: OpenTarget | undefined;
  busy: boolean;
  open(target: OpenTarget, request: OpenInRequest): Promise<void>;
  /** Re-detects the targets ("Refresh list"). */
  refresh(): void;
  openSettings(): void;
}

/** Whether this client can list Open in targets: the desktop app with the target bridge only. */
export function canListOpenTargets(): boolean {
  const files = desktopShellBridge()?.files as { listOpenTargets?: unknown } | undefined;
  return typeof files?.listOpenTargets === "function";
}

/** Whether this client can list and open Open in targets: a desktop shell with both bridges. */
export function canOpenInTargets(): boolean {
  const files = desktopShellBridge()?.files;
  return Boolean(files?.listOpenTargets && files.openWith);
}

/** A target's name in the Open in list; the default app is named in the page's language. */
export function openTargetLabel(target: OpenTarget, locale = getLocale()): string {
  return target.kind === "default" ? m.files_default_app({}, { locale }) : target.label;
}

/** The split button's primary label: "Open in Cursor", "Reveal in Finder", "Show in folder". */
export function openTargetActionLabel(target: OpenTarget, locale = getLocale()): string {
  switch (target.kind) {
    case "editor":
    case "terminal":
      return m.files_open_in_label({ label: target.label }, { locale });
    case "default":
      return m.files_open_in_default_app({}, { locale });
    default:
      return target.label === "Finder" ? m.files_reveal_in_finder({}, { locale }) : target.label;
  }
}
