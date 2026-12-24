import { randomUUID } from "node:crypto";
import type { WebContents } from "electron";

/** The exception that the operator can permit, and the facts for that decision. */
export interface CertificateFailure {
  url: string;
  origin: string;
  error_code: string;
  fingerprint: string;
  subject: string;
  issuer: string;
  expires_at: string;
}

export interface UntrustedCertificate {
  failure: CertificateFailure;
  /** Saves the exception. Returns false when the page no longer exists. */
  trust: () => boolean;
}

export interface CertificateDecision {
  request_id?: string;
  challenge_id?: string;
  origin?: string;
  error_code?: string;
  fingerprint?: string;
}

type Emit = (type: string, data: Record<string, unknown>) => void;

// The daemon refuses a longer address.
const maxURL = 8192;

function sameFailure(a: CertificateFailure | undefined, b: CertificateDecision): boolean {
  return (
    a !== undefined &&
    a.origin === b.origin &&
    a.error_code === b.error_code &&
    a.fingerprint === b.fingerprint
  );
}

/**
 * The certificate that stopped the last navigation of one page. It ends with the next navigation.
 * The server can replace it before the decision, so the page saves an exception only when the
 * navigation after the decision fails on the same certificate.
 */
export class PageCertificates {
  readonly #emit: Emit;
  #challenge: { id: string; failure: CertificateFailure } | undefined;
  /** The decision of the operator, which waits for the next navigation. */
  #accepted: CertificateFailure | undefined;
  /** The decision that the current navigation can use. */
  #retry: CertificateFailure | undefined;

  constructor(guest: WebContents, emit: Emit) {
    this.#emit = emit;
    guest.on("did-start-navigation", event => {
      if (!event.isMainFrame || event.isSameDocument) return;
      this.#challenge = undefined;
      this.#retry = this.#accepted;
      this.#accepted = undefined;
    });
  }

  /** Returns true when the operator accepted this certificate. If not, the page asks. */
  report({ failure, trust }: UntrustedCertificate): boolean {
    const accepted = sameFailure(this.#retry, failure);
    this.#retry = undefined;
    if (accepted) {
      try {
        if (trust()) return true;
      } catch {
        // The partition file did not change, so there is no exception.
      }
    }
    if (Buffer.byteLength(failure.url) > maxURL) return false;
    const id = randomUUID();
    this.#challenge = { id, failure };
    this.#emit("certificate_error", { request_id: id, ...failure });
    return false;
  }

  decide(decision: CertificateDecision): void {
    const { request_id, challenge_id } = decision;
    if (!request_id) return;
    const challenge = this.#challenge;
    const ok = challenge?.id === challenge_id && sameFailure(challenge?.failure, decision);
    if (ok) {
      this.#accepted = challenge?.failure;
      this.#challenge = undefined;
    }
    this.#emit("certificate_trust_res", { request_id, ok });
  }
}
