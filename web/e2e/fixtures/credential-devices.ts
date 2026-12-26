import type { Page } from "@playwright/test";

import type { BrowserRuntime } from "./runtime";

/** Keys exist for localhost, not for the loopback address that the fixtures open. */
export function localhostURL(runtime: BrowserRuntime, pathname: string): string {
  const address = new URL(runtime.url(pathname));
  address.hostname = "localhost";
  return address.href;
}

/** A platform authenticator that confirms the person at once, as Touch ID does after a touch. */
export async function addSystemCheck(page: Page): Promise<void> {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("WebAuthn.enable");
  await cdp.send("WebAuthn.addVirtualAuthenticator", {
    options: {
      protocol: "ctap2",
      transport: "internal",
      hasResidentKey: true,
      hasUserVerification: true,
      isUserVerified: true,
      automaticPresenceSimulation: true,
    },
  });
}
