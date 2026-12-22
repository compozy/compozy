// Provider sign-in and re-authentication (US-001, US-002, Business Rule 5, ADR-005).
// iOS: the native Apple sheet, and ASWebAuthenticationSession for Google and GitHub.
// Android: a Custom Tab for every provider (Apple uses its web flow) and the App Link callback.
// Every flow is ephemeral. The PKCE verifier and every token stay in native code.
import type {
  AuthPurpose,
  AuthorizeResult,
  CompozyBridgeNative,
  DeviceInfo,
  MobileAccount,
  SignInProvider,
} from "compozy-bridge";
import { toBridgeError } from "compozy-bridge";

import type { RedirectWaiter } from "./redirect";

export type ProviderNative = Pick<
  CompozyBridgeNative,
  | "beginAuthorize"
  | "openAuthSession"
  | "completeAuthorize"
  | "cancelAuthorize"
  | "signInWithApple"
  | "submitReauthEmailCode"
>;

export interface ProviderSignInDeps {
  native: ProviderNative;
  platform: "ios" | "android";
  device: () => DeviceInfo;
  /** Android only: waits for the App Link callback or a return without one. */
  waitForRedirect: RedirectWaiter;
}

export type EnrollOutcome =
  | { type: "cancel" }
  | { type: "enrolled"; deviceId: string; account: MobileAccount };

export type ReauthOutcome =
  | { type: "cancel" }
  | { type: "fresh" }
  | { type: "email_code"; sentTo: string };

export interface ProviderHooks {
  /** The provider returned; the app is redeeming the code ("Signing in…"). */
  onFinishing?: () => void;
}

const CANCEL_CODES = new Set(["auth_cancelled", "access_denied", "user_cancelled"]);

export class ProviderSignIn {
  constructor(private readonly deps: ProviderSignInDeps) {}

  /** Signs in and enrolls this phone as a new `mobile` device. Throws BridgeError on failure. */
  async signIn(provider: SignInProvider, hooks: ProviderHooks = {}): Promise<EnrollOutcome> {
    const result = await this.run(provider, "enroll", hooks);
    if (result === null) return { type: "cancel" };
    if (result.kind !== "enrolled")
      throw toBridgeError(new Error("invalid_response: Sign-in did not enroll."));
    return { type: "enrolled", deviceId: result.deviceId, account: result.account };
  }

  /** Proves a fresh login for this phone's account. GitHub adds an email code step (D7). */
  async reauthenticate(
    provider: SignInProvider,
    hooks: ProviderHooks = {}
  ): Promise<ReauthOutcome> {
    const result = await this.run(provider, "reauth", hooks);
    if (result === null) return { type: "cancel" };
    if (result.kind === "fresh") return { type: "fresh" };
    if (result.kind === "email_code") return { type: "email_code", sentTo: result.sentTo };
    throw toBridgeError(new Error("invalid_response: Re-authentication enrolled a device."));
  }

  async submitEmailCode(code: string): Promise<void> {
    try {
      await this.deps.native.submitReauthEmailCode(code.trim());
    } catch (cause) {
      throw toBridgeError(cause);
    }
  }

  /** Returns null when the user cancelled. */
  private async run(
    provider: SignInProvider,
    purpose: AuthPurpose,
    hooks: ProviderHooks
  ): Promise<AuthorizeResult | null> {
    const { native } = this.deps;
    try {
      if (provider === "apple" && this.deps.platform === "ios") {
        return await native.signInWithApple(purpose, this.deps.device());
      }
      const { url } = await native.beginAuthorize(provider, purpose);
      const callback = await this.openBrowser(url);
      if (callback === null) {
        await native.cancelAuthorize();
        return null;
      }
      hooks.onFinishing?.();
      return await native.completeAuthorize(callback, this.deps.device());
    } catch (cause) {
      const error = toBridgeError(cause);
      if (CANCEL_CODES.has(error.code)) return null;
      throw error;
    }
  }

  private async openBrowser(url: string): Promise<string | null> {
    const { native } = this.deps;
    if (this.deps.platform === "ios") {
      const result = await native.openAuthSession(url, true);
      return result.type === "success" ? result.url : null;
    }
    // Start listening before the tab opens so a fast redirect is not missed.
    const pending = this.deps.waitForRedirect();
    try {
      await native.openAuthSession(url, true);
    } catch (cause) {
      pending.cancel();
      throw cause;
    }
    return pending.result;
  }
}
