// Types shared by the native module and its TypeScript wrappers.
// Native code holds every cloud token and computer credential. Nothing in these
// types carries one: JavaScript sees account metadata, device IDs, and payloads only.

export type SignInProvider = "apple" | "google" | "github";
export type AuthPurpose = "enroll" | "reauth";
export type Platform = "ios" | "android";

export interface AccountSubscription {
  source: string;
  interval: string | null;
  current_period_end: string | null;
  cancel_at_period_end: boolean;
  manage?: "stripe_portal" | "store" | "none";
}

/** `account` in the `/v1/mobile/token` response (the existing `AccountPlan` shape plus id/email). */
export interface MobileAccount {
  id: string;
  email: string;
  plan: string;
  subscription: AccountSubscription | null;
  provider?: SignInProvider;
}

export interface DeviceInfo {
  /** User-facing device name, for example "iPhone 17 Pro". */
  name: string;
  /** Marketing model name, for example "iPhone 17 Pro". */
  model: string;
}

/** Native session state. Never contains a token. */
export interface NativeSessionState {
  signedIn: boolean;
  deviceId: string | null;
  accountId: string | null;
  account: MobileAccount | null;
}

export interface EnrollResult {
  kind: "enrolled";
  deviceId: string;
  account: MobileAccount;
}

export type ReauthResult = { kind: "fresh" } | { kind: "email_code"; sentTo: string };

export type AuthorizeResult = EnrollResult | ReauthResult;

export interface AuthorizeStart {
  url: string;
  /** Opaque `state` value. The PKCE verifier stays in native memory. */
  state: string;
}

export type AuthSessionResult =
  | { type: "success"; url: string }
  | { type: "cancel" }
  | { type: "opened" };

/** Wire request for `cloudFetch`. `body` is UTF-8 text. */
export interface CloudWireRequest {
  method: string;
  path: string;
  headers: Record<string, string>;
  body: string | null;
}

export interface CloudWireResponse {
  status: number;
  headers: Record<string, string>;
  body: string;
}

export interface PushPublicKey {
  kty: "EC";
  crv: "P-256";
  x: string;
  y: string;
  use: "enc";
}

/** The public part of an approval key. */
export interface ApprovalKeyJwk {
  kty: "EC";
  crv: "P-256";
  x: string;
  y: string;
}

/** `invalid`: the enrolled biometrics changed after the creation, so the key can never sign again. */
export type ApprovalKeyState = "ready" | "missing" | "invalid";

export type SessionChangeReason = "signed_in" | "signed_out" | "revoked";

export interface SessionChangeEvent {
  signedIn: boolean;
  reason: SessionChangeReason;
}

export interface StreamEventPayload {
  streamId: number;
  id: string;
  event: string;
  data: string;
}

export interface StreamErrorPayload {
  streamId: number;
  code: string;
  message: string;
}

export interface StreamClosePayload {
  streamId: number;
}

export interface PushTokenEvent {
  token: string;
}

export type CompozyBridgeEvents = {
  sessionChange: (event: SessionChangeEvent) => void;
  streamEvent: (event: StreamEventPayload) => void;
  streamError: (event: StreamErrorPayload) => void;
  streamClose: (event: StreamClosePayload) => void;
  /** Android: Firebase gave this install a new token. On iOS, `expo-notifications` reports it. */
  pushToken: (event: PushTokenEvent) => void;
};

export interface SignOutResult {
  /** False when `DELETE /v1/devices/{self}` failed. Local cleanup ran anyway. */
  revoked: boolean;
}

/** The native module surface, implemented in Swift (`ios/`) and Kotlin (`android/`). */
export interface CompozyBridgeNative {
  /**
   * Rejects with `credentials_locked` before the first unlock after a restart (iOS). The session is
   * then unknown, not signed out.
   *
   * After a sign-out that stopped halfway, it answers signed out at once. Native code then finishes
   * that sign-out in the background.
   */
  getSession(): Promise<NativeSessionState>;
  beginAuthorize(provider: SignInProvider, purpose: AuthPurpose): Promise<AuthorizeStart>;
  openAuthSession(url: string, ephemeral: boolean): Promise<AuthSessionResult>;
  completeAuthorize(callbackUrl: string, device: DeviceInfo): Promise<AuthorizeResult>;
  /** Resolves after the attempt ended, so a new attempt cannot be cancelled by an old call. */
  cancelAuthorize(): Promise<void>;
  signInWithApple(purpose: AuthPurpose, device: DeviceInfo): Promise<AuthorizeResult>;
  submitReauthEmailCode(code: string): Promise<void>;
  cloudFetch(request: CloudWireRequest): Promise<CloudWireResponse>;
  connectComputer(computerId: string, origin: string, rootPin: string): Promise<void>;
  bridgeRequest(computerId: string, requestJson: string): Promise<string>;
  /** `streamId` is allocated by JavaScript so listeners exist before the first event. */
  openStream(
    streamId: number,
    computerId: string,
    path: string,
    lastEventId: string | null
  ): Promise<void>;
  closeStream(streamId: number): void;
  suspend(): void;
  resume(): void;
  generatePushKey(): Promise<PushPublicKey>;
  pushPublicKey(): Promise<PushPublicKey | null>;
  signPushAttestation(): Promise<string>;
  deletePushKey(): Promise<void>;
  /**
   * Creates the key that approves the use of a 1Password item. `ref` names the key on this phone.
   * Each signature needs a new biometric check, and the passcode is not sufficient. Rejects with
   * `approval_biometrics_missing` or `approval_biometrics_locked` when the phone cannot check now.
   */
  createApprovalKey(ref: string): Promise<ApprovalKeyJwk>;
  /** Shows no system check. */
  approvalKeyState(ref: string): Promise<ApprovalKeyState>;
  /**
   * Shows the system check with `reason`, and signs the signing input of a compact JWS. Resolves
   * with `base64url(r || s)`. `cancelLabel` is the button of the Android check.
   *
   * Rejects with `approval_cancelled` when the check did not finish, `approval_biometrics_locked`
   * after too many tries, `approval_biometrics_missing` without enrolled biometrics,
   * `approval_key_invalid` after a change of the biometrics, and `approval_key_missing`.
   */
  signWithApprovalKey(
    ref: string,
    signingInput: string,
    reason: string,
    cancelLabel: string
  ): Promise<string>;
  /** Sign-out, a new sign-in and a remote revocation also delete every approval key. */
  deleteApprovalKey(ref: string): Promise<void>;
  /**
   * Names the session on the screen. While the app is open, the Android service shows no
   * notification of that session. Null for both IDs: no session is on the screen.
   */
  setVisibleSession(computerId: string | null, sessionId: string | null): void;
  /**
   * Android only: the routing fields of the notifications that show now, with the wire names of the
   * cloud. On iOS, `expo-notifications` reads the same fields.
   */
  deliveredNotifications(): Promise<Record<string, string>[]>;
  /** Android only: removes the notifications of these events. */
  dismissNotifications(eventIds: string[]): Promise<void>;
  /**
   * Stores the language of the app (`en` or `pt-BR`, never "system") for the native code that draws
   * notifications without JavaScript.
   */
  setLocale(locale: string): void;
  /** The revoke gets 10 seconds in total. Keys and tokens then go whatever its result is. */
  signOut(): Promise<SignOutResult>;
  storageKey(): Promise<string>;
  setSecureRecents(enabled: boolean): void;
}
