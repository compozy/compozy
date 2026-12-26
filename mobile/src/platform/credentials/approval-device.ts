import {
  approvalKeySpki,
  approvalKeyStatus,
  approvalSigningInput,
  comparisonCode,
  decodeBase64Url,
  encodeBase64Url,
  registrationSigningInput,
  toBridgeError,
  type ApprovalKeyState,
  type CompozyBridgeNative,
} from "compozy-bridge";
import type { components } from "@compozy/client";

import { ComputerApiError, toComputerApiError } from "@/data/api-error";
import { jsonPost, type ComputerCalls } from "@/data/computer-calls";
import type {
  ApprovalInput,
  PendingDevice,
  PhoneApproval,
  SystemCheckText,
} from "@/data/credentials";
import { parseDeviceSubject } from "@/data/credential-subject";
import type { KeyValueStore } from "@/data/key-value-store";

type Schemas = components["schemas"];
type CredentialApprover = Schemas["CredentialApprover"];
type SigningContext = Schemas["CredentialSigningContextResponse"];

const STORE_KEY = "credentials.approval_keys";
const NONCE_BYTES = 16;

/** One key of this phone and its registration. The key itself stays in the hardware of the phone. */
interface KeyRecord {
  /** The name of the key on this phone. */
  ref: string;
  keyId: string;
  /** SHA-256 of the public key, to recognize the setup of this phone in a device subject. */
  thumbprint: string;
}

type KeyRecords = Record<string, KeyRecord[] | undefined>;

export interface ApprovalDeviceDeps {
  calls: ComputerCalls;
  bridge: Pick<
    CompozyBridgeNative,
    "createApprovalKey" | "approvalKeyState" | "signWithApprovalKey" | "deleteApprovalKey"
  >;
  /** The encrypted store. A sign-out deletes it together with the keys. */
  store: KeyValueStore;
  sha256(bytes: Uint8Array): Promise<Uint8Array>;
  randomBytes(count: number): Uint8Array;
  deviceName(): string;
}

function readRecords(store: KeyValueStore): KeyRecords {
  try {
    return JSON.parse(store.getString(STORE_KEY) ?? "{}") as KeyRecords;
  } catch {
    return {};
  }
}

const APPROVERS_PATH = "/api/credentials/approvers";

const approverPath = (keyId: string) => `${APPROVERS_PATH}/${encodeURIComponent(keyId)}`;

/** Removes an entry. One that ended or left before has no entry, so nothing stays to remove. */
export async function removeEntry(
  calls: ComputerCalls,
  computerId: string,
  path: string
): Promise<void> {
  try {
    await calls.call(computerId, path, { method: "DELETE" });
  } catch (cause) {
    if (toComputerApiError(cause).code !== "credential_not_found") throw cause;
  }
}

const hex = (bytes: Uint8Array) =>
  Array.from(bytes, byte => byte.toString(16).padStart(2, "0")).join("");

const seconds = () => Math.floor(Date.now() / 1000);

/**
 * This phone as an approval device: one hardware key for each computer, its registration, and its
 * signatures. The hardware key asks for the biometric check itself, so nothing here can skip it.
 */
export class ApprovalDevice {
  constructor(private readonly deps: ApprovalDeviceDeps) {}

  async status(computerId: string): Promise<PhoneApproval> {
    // Only a record that is older than the answer can be compared with it.
    const known = this.records(computerId);
    // Before the context: a confirmation between the two reads then shows as active.
    const approvers = known.length > 0 ? await this.approvers(computerId) : [];
    const context = await this.context(computerId);
    const registered = new Map(context.this_device.map(key => [key.key_id, key.state]));
    await this.forget(
      computerId,
      known.filter(({ keyId }) => !registered.has(keyId))
    );
    let key: PhoneApproval["key"] = "missing";
    let waiting: PhoneApproval["waiting"] = null;
    for (const record of known) {
      const state = registered.get(record.keyId);
      if (state !== "active" && state !== "pending") continue;
      const next = approvalKeyStatus(await this.keyState(record), state);
      // A key that works stays in use while a new setup waits.
      if (next === "active") return { ...summary(context), key: next, waiting: null };
      if (next === "waiting") {
        waiting = await this.waiting(record, approvers);
        if (waiting) key = next;
      } else if (next === "invalid" && key === "missing") key = next;
    }
    return { ...summary(context), key, waiting };
  }

  /** Signs with the active key. It sends nothing. */
  async sign(computerId: string, input: ApprovalInput, text: SystemCheckText): Promise<string> {
    const { sha256, randomBytes } = this.deps;
    const context = await this.context(computerId);
    const active = new Set(
      context.this_device.filter(key => key.state === "active").map(key => key.key_id)
    );
    const record = this.records(computerId).find(({ keyId }) => active.has(keyId));
    if (!record) throw new ComputerApiError({ status: 0, code: "approval_key_missing" });
    return this.jws(
      record.ref,
      approvalSigningInput({
        purpose: input.purpose,
        subjectId: input.subjectId,
        subjectDigest: await sha256(input.subject),
        authorityId: context.authority_id,
        deviceId: context.device_id,
        keyId: record.keyId,
        scope: input.scope,
        seconds: input.seconds,
        issuedAt: seconds(),
        nonce: randomBytes(NONCE_BYTES),
      }),
      text
    );
  }

  async setUp(computerId: string, text: SystemCheckText): Promise<void> {
    const { bridge, calls, sha256, randomBytes, deviceName } = this.deps;
    const ref = hex(randomBytes(NONCE_BYTES));
    const key = await bridge.createApprovalKey(ref).catch(rethrow);
    try {
      const { registration } = await calls.read<Schemas["CredentialChallengeResponse"]>(
        computerId,
        `${APPROVERS_PATH}/challenges`,
        jsonPost({ kind: "mobile" })
      );
      const jws = await this.jws(
        ref,
        registrationSigningInput({
          key,
          digest: await sha256(decodeBase64Url(registration)),
          issuedAt: seconds(),
          nonce: randomBytes(NONCE_BYTES),
        }),
        text
      );
      const { approver } = await calls.read<Schemas["CredentialApproverResponse"]>(
        computerId,
        APPROVERS_PATH,
        jsonPost({ name: deviceName(), registration, jws })
      );
      const thumbprint = encodeBase64Url(await sha256(approvalKeySpki(key)));
      // The new registration replaced the ones that waited. `status` forgets their keys.
      this.save(computerId, [
        ...this.records(computerId),
        { ref, keyId: approver.key_id, thumbprint },
      ]);
    } catch (cause) {
      await bridge.deleteApprovalKey(ref).catch(() => undefined);
      throw cause;
    }
  }

  async turnOff(computerId: string): Promise<void> {
    const { this_device } = await this.context(computerId);
    await Promise.all(this_device.map(({ key_id }) => this.remove(computerId, key_id)));
    await this.forget(computerId, this.records(computerId));
  }

  async pendingDevices(computerId: string): Promise<PendingDevice[]> {
    const approvers = await this.approvers(computerId);
    const waiting = approvers.flatMap(approver => {
      if (approver.state !== "pending" || approver.this_device || !approver.subject) return [];
      const subject = decodeBase64Url(approver.subject);
      const device = parseDeviceSubject(subject);
      return device?.keyId === approver.key_id ? [{ device, subject }] : [];
    });
    return Promise.all(
      waiting.map(async ({ device: { keyId, name, expiresAt }, subject }) => {
        const code = comparisonCode(await this.deps.sha256(subject));
        return { keyId, name, code, subject, expiresAt };
      })
    );
  }

  async confirmDevice(
    computerId: string,
    { keyId, code, subject }: PendingDevice,
    text: SystemCheckText
  ): Promise<void> {
    const input = { purpose: "device", subjectId: keyId, subject, scope: "", seconds: 0 } as const;
    const jws = await this.sign(computerId, input, text);
    await this.deps.calls.call(
      computerId,
      `${approverPath(keyId)}/confirm`,
      jsonPost({ code, proof: { jws } })
    );
  }

  /** Also removes a device that is already active. */
  remove(computerId: string, keyId: string): Promise<void> {
    return removeEntry(this.deps.calls, computerId, approverPath(keyId));
  }

  private async approvers(computerId: string): Promise<CredentialApprover[]> {
    const { approvers } = await this.deps.calls.read<Schemas["CredentialApproversResponse"]>(
      computerId,
      APPROVERS_PATH
    );
    return approvers;
  }

  private context(computerId: string): Promise<SigningContext> {
    return this.deps.calls.read<SigningContext>(computerId, "/api/credentials/signing-context");
  }

  private keyState({ ref }: KeyRecord): Promise<ApprovalKeyState> {
    return this.deps.bridge.approvalKeyState(ref).catch(rethrow);
  }

  private async jws(ref: string, input: string, { reason, cancel }: SystemCheckText) {
    const signature = await this.deps.bridge
      .signWithApprovalKey(ref, input, reason, cancel)
      .catch(rethrow);
    return `${input}.${signature}`;
  }

  /**
   * The code of the setup that waits. The phone computes it from the subject, and only when the
   * subject names the key of this phone. A computer cannot make it show the code of another key.
   */
  private async waiting(
    record: KeyRecord,
    approvers: readonly CredentialApprover[]
  ): Promise<PhoneApproval["waiting"]> {
    const subject = approvers.find(({ key_id }) => key_id === record.keyId)?.subject;
    if (!subject) return null;
    const bytes = decodeBase64Url(subject);
    const device = parseDeviceSubject(bytes);
    if (device?.keyThumbprint !== record.thumbprint) return null;
    const code = comparisonCode(await this.deps.sha256(bytes));
    return { code, expiresAt: device.expiresAt };
  }

  private records(computerId: string): KeyRecord[] {
    return readRecords(this.deps.store)[computerId] ?? [];
  }

  private save(computerId: string, records: KeyRecord[]): void {
    const all = readRecords(this.deps.store);
    if (records.length > 0) all[computerId] = records;
    else delete all[computerId];
    this.deps.store.set(STORE_KEY, JSON.stringify(all));
  }

  private async forget(computerId: string, gone: KeyRecord[]): Promise<void> {
    if (gone.length === 0) return;
    const refs = new Set(gone.map(({ ref }) => ref));
    // A setup can end while a read runs, so the list comes from the store again.
    this.save(
      computerId,
      this.records(computerId).filter(({ ref }) => !refs.has(ref))
    );
    await Promise.all(
      [...refs].map(ref => this.deps.bridge.deleteApprovalKey(ref).catch(() => undefined))
    );
  }
}

function summary(context: SigningContext): Pick<PhoneApproval, "admission" | "activeApprovers"> {
  const { admission } = context;
  return {
    // An unknown value must not offer a setup that the computer can refuse.
    admission: admission === "open" || admission === "done" ? admission : "never",
    activeApprovers: context.active_approvers,
  };
}

/** A failure of the key as the data source reports every failure. */
function rethrow(cause: unknown): never {
  throw toComputerApiError(toBridgeError(cause));
}
