import { MACOS_ACCESSIBILITY_SETTINGS_URL } from "../shortcuts/accessibility";

/** The operator allows the Chrome folder to the app here. The web app has the same link. */
const MACOS_FILES_SETTINGS_URL =
  "x-apple.systempreferences:com.apple.preference.security?Privacy_FilesAndFolders";

export type NavigationDecision = "allow" | "external" | "deny";

/** Parses navigation input without throwing on malformed URLs. */
function parsed(raw: string): URL | null {
  try {
    return new URL(raw);
  } catch {
    return null;
  }
}

/** Returns only URLs supported by the operating-system external opener. */
export function safeExternalURL(raw: string): string | null {
  const target = parsed(raw);
  return target && isExternalURL(target) ? target.toString() : null;
}

/** Limits external opens to web URLs and the exact links to two macOS settings pages. */
function isExternalURL(target: URL): boolean {
  return (
    target.protocol === "http:" ||
    target.protocol === "https:" ||
    target.toString() === MACOS_ACCESSIBILITY_SETTINGS_URL ||
    target.toString() === MACOS_FILES_SETTINGS_URL
  );
}

/** Checks decoded server paths so encoded API URLs cannot bypass the document guard. */
function isAPIDocument(target: URL): boolean {
  try {
    const pathname = decodeURIComponent(target.pathname);
    return pathname === "/api" || pathname.startsWith("/api/");
  } catch {
    return true;
  }
}

/** A base for product paths. A valid path never leaves it. */
const PATH_ORIGIN = "http://127.0.0.1";

/**
 * Applies the document rule to a path from a link or from the CLI. The shell loads that path
 * itself, and Electron reports no navigation for such a load.
 */
export function isProductPath(path: string): boolean {
  return (
    URL.canParse(path, PATH_ORIGIN) &&
    classifyNavigation(new URL(path, PATH_ORIGIN).toString(), PATH_ORIGIN) === "allow"
  );
}

/** Allows SPA navigation while blocking same-origin API documents from replacing the app. */
export function classifyNavigation(raw: string, daemonOrigin: string): NavigationDecision {
  const target = parsed(raw);
  const daemon = parsed(daemonOrigin);
  if (!target || !daemon) return "deny";
  if (target.origin === daemon.origin) {
    if (isAPIDocument(target)) return "deny";
    return "allow";
  }
  return isExternalURL(target) ? "external" : "deny";
}
