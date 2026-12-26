import { type BrowserWindow, type CommandLine, type Session, shell } from "electron";

import { classifyNavigation, safeExternalURL } from "./navigation-policy";

export function removeDebugSwitches(command: CommandLine) {
  for (const name of ["remote-debugging-port", "remote-debugging-pipe", "inspect", "inspect-brk"]) {
    command.removeSwitch(name);
  }
}

function normalizedOrigin(raw: string | undefined): string | null {
  if (!raw) return null;
  try {
    return new URL(raw).origin;
  } catch {
    return null;
  }
}

// `local-fonts` backs the Appearance font picker's installed-font list
// (`window.queryLocalFonts`); Electron shows no prompt, so the grant is ours.
const PRODUCT_PERMISSIONS = new Set(["clipboard-sanitized-write", "notifications", "local-fonts"]);

// `media` backs composer dictation. Only the microphone is granted: a request that
// names video, or names no media type at all, stays denied.
function isMicrophoneOnly(mediaTypes: readonly string[] | undefined): boolean {
  return Boolean(mediaTypes?.length) && mediaTypes!.every(type => type === "audio");
}

function allowsProductPermission(
  permission: string,
  requestingURL: string,
  isMainFrame: boolean,
  productOrigin: string | undefined,
  mediaTypes?: readonly string[]
): boolean {
  const allowedKind =
    PRODUCT_PERMISSIONS.has(permission) || (permission === "media" && isMicrophoneOnly(mediaTypes));
  return (
    isMainFrame &&
    allowedKind &&
    normalizedOrigin(requestingURL) !== null &&
    normalizedOrigin(requestingURL) === normalizedOrigin(productOrigin)
  );
}

export function applyDefaultDenyPermissions(session: Session, productOrigin?: string): void {
  session.setPermissionCheckHandler((_webContents, permission, requestingOrigin, details) =>
    allowsProductPermission(
      permission,
      requestingOrigin,
      details.isMainFrame,
      productOrigin,
      "mediaType" in details && details.mediaType ? [details.mediaType] : undefined
    )
  );
  session.setPermissionRequestHandler((_webContents, permission, callback, details) =>
    callback(
      allowsProductPermission(
        permission,
        details.requestingUrl,
        details.isMainFrame,
        productOrigin,
        "mediaTypes" in details ? details.mediaTypes : undefined
      )
    )
  );
}

export function guardWindowNavigation(
  window: BrowserWindow,
  allowedOrigin: string,
  onError: (error: Error) => void
): void {
  const openExternal = (raw: string): void => {
    const target = safeExternalURL(raw);
    if (target) void shell.openExternal(target).catch(onError);
  };
  const guard = (event: { readonly url: string; preventDefault: () => void }): void => {
    const decision = classifyNavigation(event.url, allowedOrigin);
    if (decision === "allow") return;
    event.preventDefault();
    if (decision === "external") openExternal(event.url);
  };
  window.webContents.on("will-navigate", guard);
  // An allowed address can answer with a redirect. Electron reports it for each frame, and only
  // the main frame has the product bridge.
  window.webContents.on("will-redirect", event => {
    if (event.isMainFrame) guard(event);
  });
  window.webContents.setWindowOpenHandler(details => {
    openExternal(details.url);
    return { action: "deny" };
  });
}
