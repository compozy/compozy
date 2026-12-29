import type { ApprovalDeviceKind, CredentialSigningContext, CredentialSigningKey } from "../types";

/** The page that wants to approve: how it runs and where it was opened. */
export interface ApprovalPage {
  kind: ApprovalDeviceKind;
  origin: string;
  /** Where a key of this page belongs, or the same page at an address that can hold a key. */
  address: { rpId: string } | { rpId: null; localhostUrl: string };
}

/** Keys exist for `localhost` and for the hosted address of a computer. */
export function approvalPage(
  location: Pick<Location, "origin" | "hostname" | "protocol" | "href">,
  { desktop, hosted }: { desktop: boolean; hosted: boolean }
): ApprovalPage {
  const base = { kind: desktop ? "desktop" : "browser", origin: location.origin } as const;
  if (location.hostname === "localhost" || (hosted && location.protocol === "https:"))
    return { ...base, address: { rpId: location.hostname } };
  // react-doctor-disable-next-line react-doctor/no-unguarded-throwing-parse-call -- The only caller passes window.location, whose href the browser already parsed as an absolute URL.
  const localhost = new URL(location.href);
  localhost.hostname = "localhost";
  return { ...base, address: { rpId: null, localhostUrl: localhost.href } };
}

/** The keys that this exact page made. The desktop app and a browser never use each other's key. */
export function pageKeys(
  context: Pick<CredentialSigningContext, "this_device">,
  page: ApprovalPage,
  state: "pending" | "active"
): CredentialSigningKey[] {
  return context.this_device.filter(
    key => key.kind === page.kind && key.origin === page.origin && key.state === state
  );
}

/** The address of a key that this app or browser made before its address changed. */
export function oldAddress(
  context: Pick<CredentialSigningContext, "this_device">,
  page: ApprovalPage,
  keyId: string
): string | null {
  if (page.address.rpId === null) return null;
  const key = context.this_device.find(entry => entry.key_id === keyId);
  return key && key.kind === page.kind && key.origin !== page.origin ? key.origin : null;
}

export type SetupOffer =
  /** Nothing is connected, so no device can be set up. */
  | { kind: "connect-first"; ownComputer: boolean }
  | { kind: "wrong-address"; url: string }
  /** This browser, or this build of the app, can't keep a key. */
  | { kind: "no-device-key"; app: boolean }
  /** `first`: activates itself. `computer`, `device`: where a person confirms the code. */
  | { kind: "set-up"; confirm: "first" | "computer" | "device" }
  /** Setup is done and no device can approve. Only the 1Password token opens it again. */
  | { kind: "start-again"; ownComputer: boolean };

/**
 * What the page offers when it can't approve yet. The admission state and the number of active
 * devices decide. A missing row in the device list alone decides nothing.
 */
export function setupOffer(
  context: CredentialSigningContext,
  page: ApprovalPage,
  hasDeviceKey: boolean
): SetupOffer {
  const ownComputer = context.device_id === "local";
  if (context.admission === "never") return { kind: "connect-first", ownComputer };
  if (context.admission === "done" && context.active_approvers === 0)
    return { kind: "start-again", ownComputer };
  if (page.address.rpId === null) return { kind: "wrong-address", url: page.address.localhostUrl };
  if (ownComputer && onlyOldAddress(context, page)) return { kind: "start-again", ownComputer };
  if (!hasDeviceKey) return { kind: "no-device-key", app: page.kind === "desktop" };
  if (context.admission === "open")
    return { kind: "set-up", confirm: ownComputer ? "first" : "computer" };
  return { kind: "set-up", confirm: "device" };
}

/** Every device that approves is this one at an address that it no longer has. */
function onlyOldAddress(context: CredentialSigningContext, page: ApprovalPage): boolean {
  const active = context.this_device.filter(key => key.state === "active");
  return (
    active.length > 0 &&
    active.length === context.active_approvers &&
    active.every(key => key.kind === page.kind && key.origin !== page.origin)
  );
}

/** Which system check this device shows, for the words around it. */
export type SystemCheckName = "mac" | "windows" | "other";

export function systemCheckName(platform: string): SystemCheckName {
  if (/^mac/i.test(platform)) return "mac";
  if (/^win/i.test(platform)) return "windows";
  return "other";
}
