import { toBridgeError } from "compozy-bridge";

import type { ComputersApi } from "@/data/data-source";
import {
  UPDATE_REQUIRED_CODE,
  toComputerPlatform,
  type ComputerConnection,
  type ComputerSnapshot,
} from "@/data/types";

/** The fields of a `GET /v1/computers` record that the app reads. */
export interface CloudComputer {
  id: string;
  name: string;
  platform: string;
  version?: string;
  online: boolean;
  remote_enabled: boolean;
  plan_limited: boolean;
  tls_root_sha256: string;
  hosted_hostname?: string;
  last_seen_at?: string | null;
  /** What the computer reported on its last control link. Empty: it cannot take phones yet. */
  capabilities?: string[] | null;
  /** Whether the device rules of the computer admit this phone. */
  phone_access_allowed?: boolean | null;
}

export interface ComputersDeps {
  cloudFetch(path: string, init?: RequestInit): Promise<Response>;
  connectComputer(computerId: string, origin: string, rootPin: string): Promise<void>;
}

const MOBILE_GATE_CAPABILITY = "mobile_gate.v1";

const UPDATE_CODES = new Set([UPDATE_REQUIRED_CODE, "computer_incompatible"]);
/** Rules that only the computer knows. The cloud sends its own rules in `phone_access_allowed`. */
const PHONE_REFUSED_CODES = new Set([
  "remote_scope_denied",
  "scope_not_allowed_for_device_kind",
  "operation_not_allowed_for_device_kind",
]);
const PIN_CODES = new Set([
  "tls_pin_mismatch",
  "hosted_route_tls_failed",
  "route_identity_mismatch",
]);

/** A new attempt gives the same answer until the computer, the plan, or the user changes something. */
const FINAL_CODES = new Set([
  ...UPDATE_CODES,
  ...PHONE_REFUSED_CODES,
  ...PIN_CODES,
  "plan_required",
  "device_not_approved",
  "device_approval_expired",
]);

/**
 * The app itself ended the call: it moved to the background, signed out, or dropped its tunnels.
 * These codes say nothing about the computer, so its status does not change.
 */
const LOCAL_CODES = new Set(["suspended", "forgotten", "not_connected", "signed_out"]);

interface Connection {
  /** The address, pin, version, and cloud rules of the attempt. A result for another target is old. */
  target: string;
  /** Error code of a failed attempt. Null when the phone is connected. */
  code: string | null;
}

function connectTarget(computer: CloudComputer): string {
  return [
    computer.hosted_hostname,
    computer.tls_root_sha256,
    computer.version,
    computer.plan_limited,
    computer.phone_access_allowed,
  ].join("|");
}

/**
 * True when the record says that the computer cannot take phones yet (Business Rule 20). Without
 * the field, the grant decides (`computer_update_required`).
 */
function lacksMobileGate(computer: CloudComputer): boolean {
  if (!Array.isArray(computer.capabilities)) return false;
  return !computer.capabilities.includes(MOBILE_GATE_CAPABILITY);
}

function hasHostedRoute(computer: CloudComputer): boolean {
  return computer.remote_enabled && Boolean(computer.hosted_hostname);
}

/** The record lets this phone connect. */
function accepts(computer: CloudComputer): boolean {
  return (
    computer.online &&
    !computer.plan_limited &&
    computer.phone_access_allowed !== false &&
    hasHostedRoute(computer) &&
    !lacksMobileGate(computer)
  );
}

function failedConnection(code: string): ComputerConnection {
  if (UPDATE_CODES.has(code)) return { state: "grant_error", code: UPDATE_REQUIRED_CODE };
  if (PIN_CODES.has(code)) return { state: "pin_failed" };
  switch (code) {
    case "device_pending_approval":
      return { state: "approval", approval: "pending" };
    case "device_not_approved":
      return { state: "approval", approval: "denied" };
    case "device_approval_expired":
      return { state: "approval", approval: "expired" };
    case "access_unconfirmed":
      return { state: "access_unconfirmed" };
    default:
      return { state: "grant_error", code };
  }
}

function connectionState(
  computer: CloudComputer,
  connection: Connection | undefined
): ComputerConnection {
  if (lacksMobileGate(computer)) return { state: "grant_error", code: UPDATE_REQUIRED_CODE };
  if (!accepts(computer)) return { state: "idle" };
  if (!connection) return { state: "connecting" };
  return connection.code === null ? { state: "connected" } : failedConnection(connection.code);
}

/**
 * Joins the cloud record with the last attempt. The attempt is newer than the record, so a refusal
 * of the plan, of the device rules, or of remote access corrects the record.
 */
export function toComputerSnapshot(
  computer: CloudComputer,
  connection?: Connection
): ComputerSnapshot {
  const code = connection?.code ?? "";
  return {
    computer: {
      id: computer.id,
      name: computer.name,
      platform: toComputerPlatform(computer.platform),
      version: computer.version ?? "",
      online: computer.online && code !== "computer_offline",
      lastSeenAt: computer.last_seen_at ?? null,
      remoteEnabled: hasHostedRoute(computer) && code !== "remote_access_disabled",
      planLimited: computer.plan_limited || code === "plan_required",
      phoneAllowed: computer.phone_access_allowed !== false && !PHONE_REFUSED_CODES.has(code),
      hostedRoute: hasHostedRoute(computer) ? "ready" : "off",
    },
    connection: connectionState(computer, connection),
  };
}

/**
 * The computers of the account over the cloud and the bridge (US-009). It holds one pinned tunnel
 * for each computer that accepts this phone. `features/computers` polls it.
 */
export class ComputersService implements ComputersApi {
  private computers: CloudComputer[] = [];
  private readonly connections = new Map<string, Connection>();
  private readonly attempts = new Set<string>();
  private readonly listeners = new Set<(snapshots: ComputerSnapshot[]) => void>();
  /** Advances on sign-out. Work of an older account must not write into the new list. */
  private generation = 0;
  // The Computers and Needs You screens can finish their requests in either order.
  private nextList = 0;
  private acceptedList = 0;
  private outdated = false;
  appUpdateRequired = () => this.outdated;

  private requireUpdate(required: boolean) {
    if (this.outdated === required) return;
    this.outdated = required;
    if (required) {
      this.computers = [];
      this.connections.clear();
    }
    for (const listener of this.listeners) listener(this.snapshots());
  }

  constructor(private readonly deps: ComputersDeps) {}

  onChange = (listener: (snapshots: ComputerSnapshot[]) => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  async list({ reconnect = false } = {}): Promise<ComputerSnapshot[]> {
    const started = this.generation;
    const request = ++this.nextList;
    const response = await this.deps.cloudFetch("/v1/computers");
    if (!response.ok) {
      if (response.status === 426) {
        const problem = await response.json().catch(() => null);
        if (started === this.generation && problem?.code === "app_update_required") {
          if (request < this.acceptedList) return this.snapshots();
          this.acceptedList = request;
          this.requireUpdate(true);
        }
      }
      throw new Error(`GET /v1/computers returned ${response.status}.`);
    }
    const body = (await response.json()) as { computers?: CloudComputer[] | null };
    if (started !== this.generation) return [];
    if (request < this.acceptedList) return this.snapshots();
    this.acceptedList = request;
    this.computers = body.computers ?? [];
    this.requireUpdate(false);
    this.dropOldConnections();
    for (const computer of this.computers) {
      const last = this.connections.get(computer.id);
      const due = !last || (last.code !== null && (reconnect || !FINAL_CODES.has(last.code)));
      if (due) void this.connect(computer);
    }
    return this.snapshots();
  }

  async retry(computerId: string): Promise<void> {
    const computer = this.find(computerId);
    if (computer) await this.connect(computer);
  }

  canAnswerSet = (id: string): boolean =>
    this.find(id)?.capabilities?.includes("mobile_answers.v1") === true;

  /** Older catalog streams count phones as readers of desktop notices. */
  canWatchAllProfiles = (id: string): boolean =>
    this.find(id)?.capabilities?.includes("mobile_catalog.v1") === true;

  /** An older computer has no route that a phone can use to approve a 1Password item. */
  canApproveCredentials = (id: string): boolean =>
    this.find(id)?.capabilities?.includes("mobile_credentials.v1") === true;

  /** The last known computers. It does not call the cloud. */
  current = (): ComputerSnapshot[] => this.snapshots();

  /** Records a failure of a later call through the tunnel, for example `access_unconfirmed`. */
  reportFailure = (computerId: string, code: string): void => {
    // A refusal of one operation, a missing session or a provider error says nothing about access.
    if (code === "operation_not_allowed_for_device_kind") return;
    if (
      !FINAL_CODES.has(code) &&
      ![
        "access_unconfirmed",
        "computer_offline",
        "remote_access_disabled",
        "device_pending_approval",
      ].includes(code)
    )
      return;
    // The native tunnel can outlive this service. A refusal can precede its first connection result.
    const computer = this.find(computerId);
    if (!computer || !accepts(computer)) return;
    const connection = this.connections.get(computerId);
    if (connection && connection.code !== null) return;
    this.record(computerId, { target: connection?.target ?? connectTarget(computer), code });
  };

  /** Forgets every computer and connection result (sign-out). The bridge drops its own tunnels. */
  reset(): void {
    this.generation++;
    this.computers = [];
    this.connections.clear();
    this.attempts.clear();
    this.requireUpdate(false);
  }

  private find(computerId: string): CloudComputer | undefined {
    return this.computers.find(computer => computer.id === computerId);
  }

  private snapshots(): ComputerSnapshot[] {
    return this.computers.map(computer =>
      toComputerSnapshot(computer, this.connections.get(computer.id))
    );
  }

  /** A computer that left, went offline, or changed its address needs a new attempt. */
  private dropOldConnections(): void {
    for (const [id, connection] of this.connections) {
      const computer = this.find(id);
      if (!computer?.online || connectTarget(computer) !== connection.target) {
        this.connections.delete(id);
      }
    }
  }

  /** Runs one attempt at a time for each computer. The row keeps its last result meanwhile. */
  private async connect(computer: CloudComputer): Promise<void> {
    const { id } = computer;
    if (!accepts(computer) || this.attempts.has(id)) return;
    const started = this.generation;
    const target = connectTarget(computer);
    this.attempts.add(id);
    let code: string | null = null;
    try {
      await this.deps.connectComputer(
        id,
        `https://${computer.hosted_hostname}`,
        computer.tls_root_sha256
      );
    } catch (cause) {
      code = toBridgeError(cause).code;
    }
    if (started !== this.generation) return;
    this.attempts.delete(id);
    // The next poll tries again.
    if (code !== null && LOCAL_CODES.has(code)) return;
    // The computer changed or went offline while the call ran. The next poll decides again.
    const latest = this.find(id);
    if (!latest?.online || connectTarget(latest) !== target) return;
    this.record(id, { target, code });
  }

  private record(id: string, connection: Connection): void {
    this.connections.set(id, connection);
    const snapshots = this.snapshots();
    for (const listener of this.listeners) listener(snapshots);
  }
}
