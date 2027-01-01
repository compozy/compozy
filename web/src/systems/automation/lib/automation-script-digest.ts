import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";

/** The `sha256:` digest of a whole text file, equal to the one that the daemon compares. */
export async function scriptDigest(file: {
  text?: string | null;
  truncated: boolean;
}): Promise<string> {
  // A page without HTTPS has no digest, and part of a file has another digest than the file.
  const subtle = globalThis.crypto?.subtle;
  if (!subtle || file.truncated || typeof file.text !== "string") {
    throw new Error(m.automation_check_script_unread({}, { locale: getLocale() }));
  }
  const digest = await subtle.digest("SHA-256", new TextEncoder().encode(file.text));
  const hex = Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, "0"));
  return `sha256:${hex.join("")}`;
}
