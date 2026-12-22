import type {
  AccountComputer,
  AccountSession,
  ComputerConnection,
  ComputerSnapshot,
} from "./types";

/**
 * Fixture data for the gallery, tests, and the app in Expo Go. Times are relative to `FIXTURE_NOW` so stories render the same text
 * every day.
 */
export const FIXTURE_NOW = new Date("2026-12-21T15:00:00Z");

export function minutesAgo(minutes: number): string {
  return new Date(FIXTURE_NOW.getTime() - minutes * 60_000).toISOString();
}

export const fixtureSession: AccountSession = {
  accountId: "acc_01JF8Q2M4N6P",
  email: "maya@studio.dev",
  provider: "github",
  plan: "pro",
  deviceId: "dev_01JFA3M9K7TR",
};

export const fixtureFreeSession: AccountSession = { ...fixtureSession, plan: "free" };

const baseComputer: AccountComputer = {
  id: "cmp_studio",
  name: "Studio MacBook Pro",
  platform: "darwin",
  version: "0.9.0",
  online: true,
  lastSeenAt: minutesAgo(0),
  remoteEnabled: true,
  planLimited: false,
  phoneAllowed: true,
  hostedRoute: "ready",
};

function snapshot(
  computer: Partial<AccountComputer> & Pick<AccountComputer, "id" | "name">,
  connection: ComputerConnection = { state: "connected" }
): ComputerSnapshot {
  return { computer: { ...baseComputer, ...computer }, connection };
}

/** One computer per status of M10 and US-009, plus the edge states. */
export const fixtureComputersByStatus = {
  online: snapshot({ id: "cmp_studio", name: "Studio MacBook Pro" }),
  connecting: snapshot({ id: "cmp_wake", name: "Bedroom Mac" }, { state: "connecting" }),
  offline: snapshot(
    { id: "cmp_home", name: "Home iMac", online: false, lastSeenAt: minutesAgo(42) },
    { state: "idle" }
  ),
  phoneAccessOff: snapshot(
    {
      id: "cmp_build",
      name: "build-01",
      platform: "linux",
      remoteEnabled: false,
      hostedRoute: "off",
    },
    { state: "idle" }
  ),
  notAllowed: snapshot(
    { id: "cmp_lab", name: "Lab workstation", platform: "windows", phoneAllowed: false },
    { state: "idle" }
  ),
  needsPro: snapshot({ id: "cmp_old", name: "Old laptop", planLimited: true }, { state: "idle" }),
  waitingForApproval: snapshot(
    { id: "cmp_office", name: "Office Mac mini" },
    { state: "approval", approval: "pending" }
  ),
  needsUpdate: snapshot(
    { id: "cmp_ci", name: "ci-runner", platform: "linux", version: "0.6.2" },
    { state: "grant_error", code: "computer_update_required" }
  ),
  cannotVerify: snapshot({ id: "cmp_cafe", name: "Travel MacBook Air" }, { state: "pin_failed" }),
  accessUnconfirmed: snapshot(
    { id: "cmp_nas", name: "Home server", platform: "linux" },
    { state: "access_unconfirmed" }
  ),
  approvalDenied: snapshot(
    { id: "cmp_shared", name: "Shared Mac Studio" },
    { state: "approval", approval: "denied" }
  ),
  approvalExpired: snapshot(
    { id: "cmp_desk", name: "Desk PC", platform: "windows" },
    { state: "approval", approval: "expired" }
  ),
  routeStarting: snapshot(
    { id: "cmp_new", name: "New MacBook Pro", hostedRoute: "starting" },
    { state: "idle" }
  ),
  routeFailed: snapshot(
    {
      id: "cmp_edge",
      name: "Edge server",
      platform: "linux",
      hostedRoute: "failed",
      hostedRouteError: "The secure route did not start. Check the internet connection.",
    },
    { state: "idle" }
  ),
  cannotConnect: snapshot(
    { id: "cmp_garage", name: "Garage PC", platform: "unknown" },
    { state: "grant_error", code: "rate_limited" }
  ),
} satisfies Record<string, ComputerSnapshot>;

/** A realistic account: two working computers and one of each attention state. */
export const fixtureComputers: ComputerSnapshot[] = [
  fixtureComputersByStatus.online,
  fixtureComputersByStatus.waitingForApproval,
  fixtureComputersByStatus.offline,
  fixtureComputersByStatus.needsUpdate,
  fixtureComputersByStatus.phoneAccessOff,
];

/** The computers of the setup guide, one list for each step until phone access is on (M11). */
export const fixtureSetupSequence: ComputerSnapshot[][] = [
  [],
  [fixtureComputersByStatus.phoneAccessOff],
  [
    snapshot(
      { id: "cmp_build", name: "build-01", platform: "linux", hostedRoute: "starting" },
      { state: "idle" }
    ),
  ],
  [snapshot({ id: "cmp_build", name: "build-01", platform: "linux" })],
];
