import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_boot";
import type { IpcMainInvokeEvent, WebContents } from "electron";

import { isMainFrameOf } from "../window/main-frame";
import { isForwardedBootMethod, type ForwardedBootMethod } from "./boot-contract";

const RELEASES_URL = "https://github.com/compozy/compozy/releases/tag/v";
/** Hardcoded issue tracker target; the renderer never supplies a URL. */
const ISSUES_URL = "https://github.com/compozy/compozy/issues";
/** A plain release version, so a snapshot can never steer the opened URL elsewhere. */
const RELEASE_VERSION = /^\d+\.\d+\.\d+(?:-[0-9A-Za-z.]+)?$/u;

export interface BootControlDependencies {
  /** The page of the boot window while that window is open. */
  readonly bootPage: () => WebContents | null;
  readonly openLogs: () => Promise<string>;
  /** Opens the global config file; resolves to a failure message, or "" once it opened. */
  readonly openConfig: () => Promise<string>;
  readonly openExternal: (url: string) => Promise<void>;
  /** The version the current boot moves to, if the shell state names one. */
  readonly targetVersion: () => string | undefined;
  readonly quit: () => void;
  readonly forward: (method: ForwardedBootMethod, params: unknown) => Promise<unknown>;
}

/** The release notes page of one runtime version, or null when the version is not a release. */
export function releaseNotesURL(version: string | undefined): string | null {
  const normalized = version?.trim().replace(/^v/u, "");
  return normalized && RELEASE_VERSION.test(normalized) ? `${RELEASES_URL}${normalized}` : null;
}

/**
 * Answers the boot page's `boot:control` calls. Shell-local actions (logs, config, release notes,
 * quit) run here; diagnostics and retry go to the app control handler the CLI uses too. Only the
 * top document of the boot window can call them.
 */
export function createBootControl(dependencies: BootControlDependencies) {
  return async (
    event: Pick<IpcMainInvokeEvent, "sender" | "senderFrame">,
    method: unknown,
    params: unknown
  ): Promise<unknown> => {
    const page = dependencies.bootPage();
    if (!page || !isMainFrameOf(event, page)) {
      throw new Error("The boot action is not allowed from this frame.");
    }
    if (method === "open_logs") {
      const failure = await dependencies.openLogs();
      if (failure) throw new Error(failure);
      return { opened: true };
    }
    if (method === "open_config") {
      const failure = await dependencies.openConfig();
      if (failure) throw new Error(failure);
      return { opened: true };
    }
    if (method === "open_release_notes") {
      const url = releaseNotesURL(dependencies.targetVersion());
      if (!url) throw new Error(m.desktop_boot_no_notes({}, { locale: getLocale() }));
      await dependencies.openExternal(url);
      return { opened: true };
    }
    if (method === "open_issues") {
      await dependencies.openExternal(ISSUES_URL);
      return { opened: true };
    }
    if (method === "quit") {
      dependencies.quit();
      return { quitting: true };
    }
    if (typeof method !== "string") throw new Error("The boot action is invalid.");
    if (isForwardedBootMethod(method)) return await dependencies.forward(method, params);
    throw new Error("The boot action is not supported.");
  };
}
