import type { components } from "@compozy/client";
import type { ApprovalKeyStatus } from "compozy-bridge";

type Schemas = components["schemas"];

export type CredentialRequest = Schemas["CredentialRequest"];
export type CredentialGrant = Schemas["CredentialGrant"];

/** A computer that this phone can reach now, or that already supports approvals on a phone. */
export interface CredentialComputer {
  id: string;
  name: string;
  /** False when the computer is offline or refuses this phone. */
  online: boolean;
  /** False when its version of CompozyOS cannot take an approval from a phone. */
  supported: boolean;
}

/** The first page also holds the requests that ended in the last minute. */
export interface CredentialRequestList {
  /** All pending requests, oldest first. */
  requests: CredentialRequest[];
  recent: CredentialRequest[];
}

/** Another device that asks to approve on this computer. */
export interface PendingDevice {
  keyId: string;
  name: string;
  /** This phone computes the code from the bytes of the subject, and signs the same bytes. */
  code: string;
  subject: Uint8Array;
  expiresAt: number;
}

/** What one computer says about this phone, joined with the keys on the phone. */
export interface PhoneApproval {
  /** `never`: the computer has no 1Password yet. `open`: it can admit its first device. */
  admission: "never" | "open" | "done";
  activeApprovers: number;
  key: ApprovalKeyStatus;
  /** The setup that waits for its confirmation. The phone computes the code itself. */
  waiting: { code: string; expiresAt: number } | null;
}

export interface ApprovalInput {
  purpose: "request" | "device";
  subjectId: string;
  /** The exact bytes that the screen shows. The signature covers their hash. */
  subject: Uint8Array;
  scope: "once" | "session" | "";
  seconds: number;
}

/** The words of the system check. */
export interface SystemCheckText {
  reason: string;
  cancel: string;
}

/**
 * Approval of 1Password items on one or more computers. A call rejects with `ComputerApiError`. A
 * failure of the approval key has the status 0 and a code that starts with `approval_`.
 */
export interface CredentialsApi {
  /** The last known computers. It reads nothing. */
  computers(): CredentialComputer[];
  /**
   * Reports a computer whose sessions or connection changed. The caller then reads its requests: the
   * change stream says only that something changed.
   */
  watch(onChange: (computerId: string) => void): () => void;

  requests(computerId: string): Promise<CredentialRequestList>;
  request(computerId: string, requestId: string): Promise<CredentialRequest>;
  /** Shows the system check and signs. Nothing leaves the phone. */
  sign(computerId: string, input: ApprovalInput, text: SystemCheckText): Promise<string>;
  approve(computerId: string, requestId: string, proof: string): Promise<CredentialRequest>;
  deny(computerId: string, requestId: string): Promise<CredentialRequest>;

  /** Access that can still be used. */
  grants(computerId: string): Promise<CredentialGrant[]>;
  /** Also resolves for an access that ended before. */
  revoke(computerId: string, grantId: string): Promise<void>;

  /** The other devices that wait for a confirmation. This phone is not one of them. */
  pendingDevices(computerId: string): Promise<PendingDevice[]>;
  /** Shows the system check, signs, and sends the confirmation. */
  confirmDevice(computerId: string, device: PendingDevice, text: SystemCheckText): Promise<void>;
  refuseDevice(computerId: string, keyId: string): Promise<void>;

  phone(computerId: string): Promise<PhoneApproval>;
  /** Creates a new key and registers it. The key waits for a confirmation. */
  setUp(computerId: string, text: SystemCheckText): Promise<void>;
  /** Removes this phone from the approval devices of the computer, and deletes its keys. */
  turnOff(computerId: string): Promise<void>;
}
