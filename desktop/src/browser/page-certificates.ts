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

/** The certificate that stopped the last navigation of one page. It ends with the next navigation. */
export class PageCertificates {
  readonly #emit: Emit;
  #challenge: { id: string; certificate: UntrustedCertificate } | undefined;

  constructor(guest: WebContents, emit: Emit) {
    this.#emit = emit;
    guest.on("did-start-navigation", event => {
      if (event.isMainFrame && !event.isSameDocument) this.#challenge = undefined;
    });
  }

  report(certificate: UntrustedCertificate): void {
    if (Buffer.byteLength(certificate.failure.url) > maxURL) return;
    const id = randomUUID();
    this.#challenge = { id, certificate };
    this.#emit("certificate_error", { request_id: id, ...certificate.failure });
  }

  decide({ request_id, challenge_id, origin, error_code, fingerprint }: CertificateDecision): void {
    if (!request_id) return;
    const challenge = this.#challenge;
    const failure = challenge?.certificate.failure;
    let ok = false;
    if (
      challenge?.id === challenge_id &&
      failure?.origin === origin &&
      failure?.error_code === error_code &&
      failure?.fingerprint === fingerprint
    ) {
      this.#challenge = undefined;
      try {
        ok = challenge?.certificate.trust() === true;
      } catch {
        // The partition file did not change, so there is no exception.
      }
    }
    this.#emit("certificate_trust_res", { request_id, ok });
  }
}
