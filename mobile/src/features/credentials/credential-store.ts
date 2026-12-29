import { AppState, type NativeEventSubscription } from "react-native";

import { decodeBase64Url } from "compozy-bridge/src/approval-key";

import { toComputerApiError } from "@/data/api-error";
import { parseRequestSubject, type RequestSubject } from "@/data/credential-subject";
import type {
  CredentialComputer,
  CredentialRequest,
  CredentialsApi,
  PhoneApproval,
  SystemCheckText,
} from "@/data/credentials";

import { afterSend, needsSetup, signProblem, type ApprovalProblem } from "./approval-outcome";

/** How long one approval lasts. */
export type ApprovalScope = { kind: "once" } | { kind: "session"; seconds: number };

export type RequestPhase =
  | { kind: "ready"; problem: ApprovalProblem | null }
  /** The system check shows. */
  | { kind: "confirming" }
  | { kind: "sending"; action: "approve" | "deny" }
  /** The decision was sent and no answer came. Only a read of the request ends this phase. */
  | { kind: "checking" }
  /** `request.status` says how the request ended. `here`: this phone decided. */
  | { kind: "settled"; here: boolean };

export interface PasswordRequest {
  key: string;
  computerId: string;
  computerName: string;
  online: boolean;
  request: CredentialRequest;
  /** The decoded subject. The card shows these bytes, and the approval signs these bytes. */
  bytes: Uint8Array;
  /** Null when this version of the app cannot show every part. */
  subject: RequestSubject | null;
  phase: RequestPhase;
}

export interface CredentialSnapshot {
  /** Oldest first. An ended request stays until its screen closes. */
  requests: readonly PasswordRequest[];
  /** Requests that wait for a person. */
  count: number;
  computers: readonly CredentialComputer[];
  /** What each computer says about this phone. A computer that did not answer has no entry. */
  phones: ReadonlyMap<string, PhoneApproval>;
}

/** Runs the system check without the privacy cover of the app lock. */
export type WhileChecking = <T>(work: () => Promise<T>) => Promise<T>;

const PENDING = "pending";
const READY: RequestPhase = { kind: "ready", problem: null };
const HTTP_NOT_FOUND = 404;
/** A failed read changes nothing on the computer, so no change can wake the next one. */
const REREAD_MS = 3_000;

export const requestKey = (computerId: string, requestId: string) => `${computerId}/${requestId}`;

export function isWaiting({ phase }: PasswordRequest): boolean {
  return phase.kind !== "settled";
}

/** True for a request of the session or of one of its subagents. */
export function belongsTo({ request }: PasswordRequest, sessionId: string): boolean {
  return request.session_id === sessionId || request.parent_session_id === sessionId;
}

/**
 * The 1Password requests of every computer and what this phone does with them. The queue, the row
 * above the composer, and the request screen share it, so a decision shows in all of them. The
 * change stream only wakes it: the computer owns every status.
 */
export class CredentialStore {
  private readonly listeners = new Set<() => void>();
  private readonly entries = new Map<string, PasswordRequest>();
  private phones = new Map<string, PhoneApproval>();
  private snapshot: CredentialSnapshot = {
    requests: [],
    count: 0,
    computers: [],
    phones: this.phones,
  };
  /** The read that runs for each computer, and if a change came after its start. */
  private readonly loads = new Map<string, { again: boolean }>();
  private unwatch: (() => void) | null = null;
  private appState: NativeEventSubscription | null = null;
  /** The phone shows one system check at a time. */
  private confirming = false;

  /** The next read of each computer that did not answer, and of each decision without a result. */
  private readonly rereads = new Map<string, ReturnType<typeof setTimeout>>();

  /** Computers that did not answer. Their return can bring another state of this phone. */
  private readonly away = new Set<string>();

  constructor(
    private readonly api: CredentialsApi,
    private readonly selfDeviceId: string | null
  ) {}

  subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) this.start();
    return () => {
      if (this.listeners.delete(listener) && this.listeners.size === 0) this.stop();
    };
  };

  getSnapshot = (): CredentialSnapshot => this.snapshot;

  /** Reads all requests again, and what each computer says about this phone. */
  refresh = async (): Promise<void> => {
    this.publish();
    await Promise.all(
      this.readable().map(({ id }) => Promise.all([this.load(id), this.refreshPhone(id)]))
    );
  };

  /** Null when the computer did not answer. The last answer then stays in the snapshot. */
  refreshPhone = async (computerId: string): Promise<PhoneApproval | null> => {
    try {
      const phone = await this.api.phone(computerId);
      if (!isEqual(this.phones.get(computerId), phone)) {
        this.phones = new Map(this.phones).set(computerId, phone);
        this.publish();
      }
      if (phone.key === "active") this.clearSetupProblems(computerId);
      return phone;
    } catch {
      return null;
    }
  };

  /** One request by its ID, for a notification. Rejects when the computer does not answer. */
  open = async (computerId: string, requestId: string): Promise<PasswordRequest | null> => {
    const key = requestKey(computerId, requestId);
    const known = this.entries.get(key);
    if (known) return known;
    try {
      this.put(computerId, await this.api.request(computerId, requestId));
      void this.refreshPhone(computerId);
      return this.entries.get(key) ?? null;
    } catch (cause) {
      if (toComputerApiError(cause).status === HTTP_NOT_FOUND) return null;
      throw cause;
    }
  };

  /**
   * Tells whether a request needs no decision now. False when the computer does not say. It does not
   * add the request to the queue.
   */
  hasEnded = async (computerId: string, requestId: string): Promise<boolean> => {
    const known = this.entries.get(requestKey(computerId, requestId));
    if (known) return !isWaiting(known);
    if (!this.isReadable(computerId)) return false;
    try {
      return (await this.api.request(computerId, requestId)).status !== PENDING;
    } catch (cause) {
      return toComputerApiError(cause).status === HTTP_NOT_FOUND;
    }
  };

  /** Drops the ended requests. The screens call it when they open and close. */
  dismissSettled = (): void => {
    for (const [key, entry] of this.entries) if (!isWaiting(entry)) this.entries.delete(key);
    this.publish();
  };

  approve = async (
    key: string,
    scope: ApprovalScope,
    text: SystemCheckText,
    whileChecking: WhileChecking
  ): Promise<void> => {
    const entry = this.entries.get(key);
    if (entry?.phase.kind !== "ready" || !entry.subject || this.confirming) return;
    const { computerId, request, bytes } = entry;
    this.confirming = true;
    this.setPhase(key, { kind: "confirming" });
    let proof: string;
    try {
      proof = await whileChecking(() =>
        this.api.sign(
          computerId,
          {
            purpose: "request",
            subjectId: request.request_id,
            subject: bytes,
            scope: scope.kind,
            seconds: scope.kind === "session" ? scope.seconds : 0,
          },
          text
        )
      );
    } catch (cause) {
      void this.refreshPhone(computerId);
      if (!this.isConfirming(key)) return;
      this.setPhase(key, { kind: "ready", problem: signProblem(cause) });
      // Another device can have decided, and the change can have come before the check closed.
      void this.check(key);
      return;
    } finally {
      this.confirming = false;
    }
    // The request ended or left while the system check was open. The proof must not leave the phone.
    if (!this.isConfirming(key)) return;
    await this.send(key, "approve", () => this.api.approve(computerId, request.request_id, proof));
  };

  deny = async (key: string): Promise<void> => {
    const entry = this.entries.get(key);
    if (entry?.phase.kind !== "ready") return;
    const { computerId, request } = entry;
    await this.send(key, "deny", () => this.api.deny(computerId, request.request_id));
  };

  /** Ends the access of an approved request. Rejects when the computer did not do it. */
  revoke = async (key: string): Promise<void> => {
    const entry = this.entries.get(key);
    const grant = entry?.request.grant;
    if (!entry || !grant) return;
    await this.api.revoke(entry.computerId, grant.grant_id);
    // The access can have ended before the revoke, for example with its one use.
    const ended = await this.api
      .request(entry.computerId, entry.request.request_id)
      .catch(() => ({ ...entry.request, grant: { ...grant, state: "revoked" } }));
    this.update(key, { request: ended });
  };

  private isConfirming(key: string): boolean {
    return this.entries.get(key)?.phase.kind === "confirming";
  }

  private isChecking(key: string): boolean {
    return this.entries.get(key)?.phase.kind === "checking";
  }

  private async send(
    key: string,
    action: "approve" | "deny",
    call: () => Promise<CredentialRequest>
  ): Promise<void> {
    this.setPhase(key, { kind: "sending", action });
    try {
      const request = await call();
      this.update(key, { request, phase: this.settled(request) });
    } catch (cause) {
      const next = afterSend(cause);
      if (next.kind === "problem") {
        this.setPhase(key, { kind: "ready", problem: next.problem });
        const { computerId } = this.entries.get(key) ?? {};
        if (computerId && next.problem === "not_set_up") void this.refreshPhone(computerId);
        return;
      }
      this.setPhase(key, { kind: "checking" });
      await this.check(key);
    }
  }

  /** Reads one request that this phone showed. The computer says how it ended. */
  private async check(key: string): Promise<void> {
    const entry = this.entries.get(key);
    if (!entry) return;
    try {
      const request = await this.api.request(entry.computerId, entry.request.request_id);
      const phase = this.entries.get(key)?.phase;
      if (!phase || phase.kind === "sending" || phase.kind === "settled") return;
      if (request.status !== PENDING) this.update(key, { request, phase: this.settled(request) });
      // A read from before the decision was sent cannot say that the decision did not arrive.
      else if (phase.kind === "checking" && phase === entry.phase) this.setPhase(key, READY);
    } catch (cause) {
      if (toComputerApiError(cause).status !== HTTP_NOT_FOUND) {
        return this.rereadLater(
          key,
          () => this.isChecking(key),
          () => this.check(key)
        );
      }
      this.entries.delete(key);
      this.publish();
    }
  }

  /** Repeats a failed read while it is needed. In the background, the return to the app reads. */
  private rereadLater(key: string, needed: () => boolean, read: () => Promise<void>): void {
    if (!this.unwatch || this.rereads.has(key) || !needed()) return;
    const timer = setTimeout(() => {
      this.rereads.delete(key);
      if (needed()) void read();
    }, REREAD_MS);
    this.rereads.set(key, timer);
  }

  /** One read at a time for each computer. A change during a read starts one more. */
  private async load(computerId: string): Promise<void> {
    const running = this.loads.get(computerId);
    if (running) {
      running.again = true;
      return;
    }
    const load = { again: true };
    this.loads.set(computerId, load);
    try {
      while (load.again) {
        load.again = false;
        await this.read(computerId);
      }
    } catch {
      // The last known requests stay. A new one must not wait for the next change.
      this.rereadLater(
        computerId,
        () => this.isReadable(computerId),
        () => this.load(computerId)
      );
    } finally {
      this.loads.delete(computerId);
    }
  }

  private async read(computerId: string): Promise<void> {
    // A request that appears during the read is not missing from the answer.
    const shown = [...this.entries.values()].filter(
      entry => entry.computerId === computerId && isWaiting(entry)
    );
    const { requests, recent } = await this.api.requests(computerId);
    const listed = new Map([...recent, ...requests].map(item => [item.request_id, item]));
    for (const request of requests) this.put(computerId, request);
    await Promise.all(
      shown.map(async ({ key, request }) => {
        const { kind } = this.entries.get(key)?.phase ?? {};
        const now = listed.get(request.request_id);
        if (kind === "checking" || !now) return this.check(key);
        if ((kind === "ready" || kind === "confirming") && now.status !== PENDING) {
          this.update(key, { request: now, phase: this.settled(now) });
        }
      })
    );
    if (requests.length > 0 && !this.phones.has(computerId)) await this.refreshPhone(computerId);
  }

  /**
   * Adds a request. One that is here keeps its bytes and its phase: a subject never changes. The
   * times that the computer offers can change.
   */
  private put(computerId: string, request: CredentialRequest): void {
    const key = requestKey(computerId, request.request_id);
    const known = this.entries.get(key);
    if (known) {
      if (isWaiting(known) && !isEqual(known.request, request)) this.update(key, { request });
      return;
    }
    const bytes = subjectBytes(request.subject);
    const subject = parseRequestSubject(bytes);
    this.entries.set(key, {
      key,
      computerId,
      computerName: "",
      online: true,
      request,
      bytes,
      // The signature names the request ID, so the card must show the subject of that request.
      subject: subject?.requestId === request.request_id ? subject : null,
      phase: request.status === PENDING ? READY : this.settled(request),
    });
    this.publish();
  }

  /** The setup is complete, so its message leaves the cards. */
  private clearSetupProblems(computerId: string): void {
    for (const { key, phase, ...entry } of this.entries.values()) {
      if (entry.computerId === computerId && phase.kind === "ready" && needsSetup(phase.problem)) {
        this.setPhase(key, READY);
      }
    }
  }

  private settled({ decided_by }: CredentialRequest): RequestPhase {
    const here = decided_by !== null && decided_by.device_id === this.selfDeviceId;
    return { kind: "settled", here };
  }

  private setPhase(key: string, phase: RequestPhase): void {
    this.update(key, { phase });
  }

  private update(key: string, patch: Partial<PasswordRequest>): void {
    const entry = this.entries.get(key);
    if (!entry) return;
    this.entries.set(key, { ...entry, ...patch });
    this.publish();
  }

  private readable(): CredentialComputer[] {
    return this.api.computers().filter(({ online, supported }) => online && supported);
  }

  private isReadable(computerId: string): boolean {
    return this.readable().some(({ id }) => id === computerId);
  }

  private publish(): void {
    const computers = this.api.computers();
    const byId = new Map(computers.map(computer => [computer.id, computer]));
    for (const [key, entry] of this.entries) {
      const computer = byId.get(entry.computerId);
      // The computer is back with a version that has no requests. This also drops a late answer.
      if (computer?.online && !computer.supported) {
        this.entries.delete(key);
        continue;
      }
      const online = computer?.online === true;
      const computerName = computer?.name ?? entry.computerName;
      if (entry.online === online && entry.computerName === computerName) continue;
      this.entries.set(key, { ...entry, online, computerName });
    }
    const requests = [...this.entries.values()].sort(
      (a, b) =>
        Date.parse(a.request.created_at) - Date.parse(b.request.created_at) ||
        a.key.localeCompare(b.key)
    );
    const last = this.snapshot;
    // A poll without a change must not draw the screens again.
    if (
      last.phones === this.phones &&
      last.requests.length === requests.length &&
      last.requests.every((entry, index) => entry === requests[index]) &&
      isEqual(last.computers, computers)
    ) {
      return;
    }
    this.snapshot = {
      requests,
      count: requests.filter(isWaiting).length,
      computers,
      phones: this.phones,
    };
    for (const listener of this.listeners) listener();
  }

  private start(): void {
    this.resume();
    this.appState = AppState.addEventListener("change", next => {
      if (next === "active") this.resume();
      else if (next === "background") this.pause();
    });
  }

  private stop(): void {
    this.pause();
    this.appState?.remove();
    this.appState = null;
  }

  private resume(): void {
    this.unwatch ??= this.api.watch(computerId => {
      this.publish();
      if (!this.isReadable(computerId)) {
        this.away.add(computerId);
        return;
      }
      void this.load(computerId);
      if (this.away.delete(computerId) || !this.phones.has(computerId)) {
        void this.refreshPhone(computerId);
      }
    });
    void this.refresh();
  }

  private pause(): void {
    this.unwatch?.();
    this.unwatch = null;
    for (const timer of this.rereads.values()) clearTimeout(timer);
    this.rereads.clear();
  }
}

function isEqual(a: unknown, b: unknown): boolean {
  return JSON.stringify(a) === JSON.stringify(b);
}

function subjectBytes(subject: string | undefined): Uint8Array {
  try {
    return decodeBase64Url(subject ?? "");
  } catch {
    return new Uint8Array();
  }
}
