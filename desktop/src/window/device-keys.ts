import { readFile } from "node:fs/promises";
import { join } from "node:path";

import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_dialog";
import type { App } from "electron";

import type { DesktopLogger } from "../logging/desktop-logger";
import { KEYCHAIN_GROUP_METADATA } from "../release/mac-keychain";

async function keychainGroup(appPath: string): Promise<string | null> {
  const metadata: unknown = JSON.parse(await readFile(join(appPath, "package.json"), "utf8"));
  if (!metadata || typeof metadata !== "object") return null;
  const group: unknown = Reflect.get(metadata, KEYCHAIN_GROUP_METADATA);
  return typeof group === "string" && group ? group : null;
}

/**
 * Lets the pages keep a key in the Secure Enclave of this Mac. Only a release that is signed with
 * the keychain group names it. In each other build the system reports no key, and the page offers no
 * setup. Windows Hello needs no configuration. Call the result again when the language changes.
 */
export async function deviceKeySetup(
  app: Pick<App, "configureWebAuthn" | "getAppPath">,
  logger: Pick<DesktopLogger, "error">
): Promise<() => void> {
  let group: string | null = null;
  try {
    group = await keychainGroup(app.getAppPath());
  } catch (error) {
    logger.error("read the device key settings", error);
  }
  return () => {
    if (!group) return;
    app.configureWebAuthn({
      touchID: {
        keychainAccessGroup: group,
        promptReason: m.desktop_dialog_system_check({}, { locale: getLocale() }),
      },
      // A synced passkey does not say which device approved.
      platformPasskeys: false,
    });
  };
}
