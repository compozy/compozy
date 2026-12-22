import { browserDesktopBridge } from "./browser-desktop";

let own: string | undefined;

/** One id for this document, so a stream that reconnects stays the same client. */
function documentClientId() {
  // `randomUUID` needs a secure origin, and a daemon on the local network has none.
  own ??= Array.from(crypto.getRandomValues(new Uint8Array(16)), byte =>
    byte.toString(16).padStart(2, "0")
  ).join("");
  return own;
}

/** Who this client is on a tab stream. The desktop app has one id for its relay and its pages. */
export async function browserClientId(): Promise<string> {
  const id = await browserDesktopBridge()
    ?.clientId?.()
    .catch(() => "");
  return id || documentClientId();
}
