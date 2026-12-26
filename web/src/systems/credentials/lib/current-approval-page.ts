import { describeBrowserDevice, isHostedBrowserMode } from "@/lib/hosted-browser-auth";
import { desktopShellBridge } from "@/systems/os/lib/desktop-shell-bridge";

import { approvalPage, systemCheckName, type ApprovalPage } from "./credential-device";

export function currentApprovalPage(): ApprovalPage {
  return approvalPage(window.location, {
    desktop: desktopShellBridge() !== undefined,
    hosted: isHostedBrowserMode(),
  });
}

export function currentSystemCheck() {
  return systemCheckName(navigator.platform);
}

/** The name that other devices show for this page. */
export function currentDeviceName(kind: ApprovalPage["kind"]): string {
  const name = describeBrowserDevice();
  // The desktop app reports the browser that it is built on.
  return kind === "desktop" ? `${name.replace(/ \(.*\)$/, "")} (CompozyOS)` : name;
}
